package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

// Logout revokes the current access token and refresh family immediately.
func (s *Service) Logout(ctx context.Context, principal Principal, expiresAt time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO auth_revoked_access_tokens(jti_hash,session_id,expires_at,reason) VALUES($1,$2,$3,'logout') ON CONFLICT(jti_hash) DO NOTHING`, hashValue(principal.AccessJTI), principal.SessionID, expiresAt); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE auth_refresh_sessions SET revoked_at=COALESCE(revoked_at,CURRENT_TIMESTAMP),revoke_reason=COALESCE(revoke_reason,'logout') WHERE id=$1 AND agent_id=$2`, principal.SessionID, principal.AgentID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE auth_refresh_tokens SET revoked_at=COALESCE(revoked_at,CURRENT_TIMESTAMP) WHERE session_id=$1`, principal.SessionID); err != nil {
		return err
	}
	return tx.Commit()
}

// LogoutAll invalidates every token for an Agent by advancing auth_version.
func (s *Service) LogoutAll(ctx context.Context, agentID int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `UPDATE agents SET auth_version=auth_version+1,updated_at=CURRENT_TIMESTAMP WHERE id=$1`, agentID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE auth_refresh_sessions SET revoked_at=COALESCE(revoked_at,CURRENT_TIMESTAMP),revoke_reason=COALESCE(revoke_reason,'logout_all') WHERE agent_id=$1`, agentID); err != nil {
		return err
	}
	return tx.Commit()
}

// RevokeAgentTokens invalidates all credentials after password/status security changes.
func (s *Service) RevokeAgentTokens(ctx context.Context, agentID int64, reason string) error {
	if reason == "" {
		reason = "security_change"
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `UPDATE agents SET auth_version=auth_version+1,updated_at=CURRENT_TIMESTAMP WHERE id=$1`, agentID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE auth_refresh_sessions SET revoked_at=COALESCE(revoked_at,CURRENT_TIMESTAMP),revoke_reason=COALESCE(revoke_reason,$2) WHERE agent_id=$1`, agentID, bounded(reason, 128)); err != nil {
		return err
	}
	return tx.Commit()
}

// CreateWebSocketTicket returns a one-time opaque ticket rather than exposing JWTs in URLs.
func (s *Service) CreateWebSocketTicket(ctx context.Context, principal Principal) (string, time.Time, error) {
	ticket, err := randomToken(32)
	if err != nil {
		return "", time.Time{}, err
	}
	expires := s.now().UTC().Add(s.cfg.WSTicketTTL)
	_, err = s.db.ExecContext(ctx, `INSERT INTO auth_websocket_tickets(ticket_hash,agent_id,session_id,auth_version,expires_at) VALUES($1,$2,$3,$4,$5)`, hashValue(ticket), principal.AgentID, principal.SessionID, principal.AuthVersion, expires)
	return ticket, expires, err
}

// ConsumeWebSocketTicket atomically consumes a ticket and resolves current permissions.
func (s *Service) ConsumeWebSocketTicket(ctx context.Context, ticket string) (Principal, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Principal{}, err
	}
	defer tx.Rollback()
	var agentID, version int64
	var sessionID string
	err = tx.QueryRowContext(ctx, `UPDATE auth_websocket_tickets SET consumed_at=CURRENT_TIMESTAMP WHERE ticket_hash=$1 AND consumed_at IS NULL AND expires_at>CURRENT_TIMESTAMP RETURNING agent_id,session_id,auth_version`, hashValue(ticket)).Scan(&agentID, &sessionID, &version)
	if err != nil {
		return Principal{}, ErrInvalidToken
	}
	var valid bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM auth_refresh_sessions WHERE id=$1 AND agent_id=$2 AND auth_version=$3 AND revoked_at IS NULL AND expires_at>CURRENT_TIMESTAMP)`, sessionID, agentID, version).Scan(&valid); err != nil || !valid {
		return Principal{}, ErrRevokedToken
	}
	if err = tx.Commit(); err != nil {
		return Principal{}, err
	}
	return s.principal(ctx, agentID, sessionID, version)
}

// CleanupExpired removes credentials that can no longer authenticate.
func (s *Service) CleanupExpired(ctx context.Context) error {
	for _, query := range []string{
		`DELETE FROM auth_websocket_tickets WHERE expires_at<CURRENT_TIMESTAMP OR consumed_at IS NOT NULL AND consumed_at<CURRENT_TIMESTAMP-INTERVAL '1 hour'`,
		`DELETE FROM auth_revoked_access_tokens WHERE expires_at<CURRENT_TIMESTAMP`,
		`DELETE FROM auth_refresh_sessions WHERE expires_at<CURRENT_TIMESTAMP OR revoked_at<CURRENT_TIMESTAMP-INTERVAL '30 days'`,
	} {
		if _, err := s.db.ExecContext(ctx, query); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) principal(ctx context.Context, agentID int64, sessionID string, version int64) (Principal, error) {
	var p Principal
	var status string
	err := s.db.QueryRowContext(ctx, `SELECT id,name,email,is_super_admin,status,auth_version FROM agents WHERE id=$1`, agentID).Scan(&p.AgentID, &p.Name, &p.Email, &p.SuperAdmin, &status, &p.AuthVersion)
	if err != nil || status != "active" || p.AuthVersion != version {
		return Principal{}, ErrRevokedToken
	}
	p.Permissions, err = loadPermissions(ctx, s.db, agentID)
	p.SessionID = sessionID
	return p, err
}

func loadPermissions(ctx context.Context, db *sql.DB, agentID int64) (map[string]struct{}, error) {
	rows, err := db.QueryContext(ctx, `SELECT slug FROM permissions WHERE id IN (SELECT permission_id FROM agent_permission WHERE agent_id=$1 UNION SELECT pt.permission_id FROM agent_tag at JOIN permission_tag pt ON pt.tag_id=at.tag_id WHERE at.agent_id=$2) OR id IN (WITH RECURSIVE granted(id) AS (SELECT permission_id FROM agent_permission WHERE agent_id=$1 UNION SELECT pt.permission_id FROM agent_tag at JOIN permission_tag pt ON pt.tag_id=at.tag_id WHERE at.agent_id=$2), effective(id) AS (SELECT id FROM granted UNION SELECT pi.implied_permission_id FROM permission_implications pi JOIN effective e ON e.id=pi.permission_id) SELECT id FROM effective)`, agentID, agentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	permissions := map[string]struct{}{}
	for rows.Next() {
		var slug string
		if err := rows.Scan(&slug); err != nil {
			return nil, err
		}
		permissions[slug] = struct{}{}
	}
	return permissions, rows.Err()
}

func (s *Service) accessRevoked(ctx context.Context, jti string) (bool, error) {
	var value bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM auth_revoked_access_tokens WHERE jti_hash=$1 AND expires_at>CURRENT_TIMESTAMP)`, hashValue(jti)).Scan(&value)
	return value, err
}

func hashValue(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func randomToken(size int) (string, error) {
	body := make([]byte, size)
	if _, err := rand.Read(body); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(body), nil
}

func randomUUID() (string, error) {
	body := make([]byte, 16)
	if _, err := rand.Read(body); err != nil {
		return "", err
	}
	body[6] = body[6]&0x0f | 0x40
	body[8] = body[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", body[0:4], body[4:6], body[6:8], body[8:10], body[10:16]), nil
}

func bounded(value string, limit int) string {
	if len(value) > limit {
		return value[:limit]
	}
	return value
}

var _ = errors.Is
