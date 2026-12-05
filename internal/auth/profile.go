package auth

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

var (
	ErrEmailConflict = errors.New("email is already in use")
	ErrSamePassword  = errors.New("new password must differ from current password")
)

// UpdateProfile changes non-sensitive profile information without altering authentication state.
func (s *Service) UpdateProfile(ctx context.Context, agentID int64, name string) (Principal, error) {
	name = strings.TrimSpace(name)
	if agentID < 1 || name == "" || len(name) > 255 {
		return Principal{}, errors.New("valid profile name is required")
	}
	result, err := s.db.ExecContext(ctx, `UPDATE agents SET name=$2,updated_at=CURRENT_TIMESTAMP WHERE id=$1 AND status='active'`, agentID, name)
	if err != nil {
		return Principal{}, err
	}
	if affected, err := result.RowsAffected(); err == nil && affected == 0 {
		return Principal{}, sql.ErrNoRows
	}
	var p Principal
	var status string
	err = s.db.QueryRowContext(ctx, `SELECT id,name,email,is_super_admin,status,auth_version FROM agents WHERE id=$1`, agentID).Scan(&p.AgentID, &p.Name, &p.Email, &p.SuperAdmin, &status, &p.AuthVersion)
	if err != nil || status != "active" {
		return Principal{}, sql.ErrNoRows
	}
	p.Permissions, err = loadPermissions(ctx, s.db, agentID)
	return p, err
}

// ChangeEmail re-authenticates the Agent before changing the login identifier.
func (s *Service) ChangeEmail(ctx context.Context, agentID int64, currentPassword, email string) (Principal, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if agentID < 1 || !strings.Contains(email, "@") || len(email) > 320 {
		return Principal{}, errors.New("valid email is required")
	}
	if err := s.verifyPassword(ctx, agentID, currentPassword); err != nil {
		return Principal{}, err
	}
	result, err := s.db.ExecContext(ctx, `UPDATE agents SET email=$2,updated_at=CURRENT_TIMESTAMP WHERE id=$1 AND status='active'`, agentID, email)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") || strings.Contains(strings.ToLower(err.Error()), "duplicate") {
			return Principal{}, ErrEmailConflict
		}
		return Principal{}, err
	}
	if affected, err := result.RowsAffected(); err == nil && affected == 0 {
		return Principal{}, sql.ErrNoRows
	}
	var p Principal
	var status string
	err = s.db.QueryRowContext(ctx, `SELECT id,name,email,is_super_admin,status,auth_version FROM agents WHERE id=$1`, agentID).Scan(&p.AgentID, &p.Name, &p.Email, &p.SuperAdmin, &status, &p.AuthVersion)
	if err != nil || status != "active" {
		return Principal{}, sql.ErrNoRows
	}
	p.Permissions, err = loadPermissions(ctx, s.db, agentID)
	return p, err
}

// ChangePassword atomically changes the password and revokes every active session.
func (s *Service) ChangePassword(ctx context.Context, agentID int64, currentPassword, newPassword string) error {
	if agentID < 1 || len(newPassword) < 12 {
		return errors.New("new password must be at least 12 characters")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var currentHash, status string
	if err = tx.QueryRowContext(ctx, `SELECT password,status FROM agents WHERE id=$1 FOR UPDATE`, agentID).Scan(&currentHash, &status); err != nil || status != "active" {
		return ErrInvalidCredentials
	}
	if bcrypt.CompareHashAndPassword([]byte(currentHash), []byte(currentPassword)) != nil {
		return ErrInvalidCredentials
	}
	if bcrypt.CompareHashAndPassword([]byte(currentHash), []byte(newPassword)) == nil {
		return ErrSamePassword
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return errors.New("hash new password")
	}
	if _, err = tx.ExecContext(ctx, `UPDATE agents SET password=$2,auth_version=auth_version+1,updated_at=CURRENT_TIMESTAMP WHERE id=$1`, agentID, string(hash)); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE auth_refresh_sessions SET revoked_at=COALESCE(revoked_at,CURRENT_TIMESTAMP),revoke_reason=COALESCE(revoke_reason,'password_change') WHERE agent_id=$1`, agentID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE auth_refresh_tokens SET revoked_at=COALESCE(revoked_at,CURRENT_TIMESTAMP) WHERE session_id IN (SELECT id FROM auth_refresh_sessions WHERE agent_id=$1)`, agentID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Service) verifyPassword(ctx context.Context, agentID int64, password string) error {
	var hash, status string
	if err := s.db.QueryRowContext(ctx, `SELECT password,status FROM agents WHERE id=$1`, agentID).Scan(&hash, &status); err != nil || status != "active" || bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return ErrInvalidCredentials
	}
	return nil
}
