// Package auth provides JWT issuance, verification, revocation, and current authorization state.
package auth

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrInvalidToken       = errors.New("invalid token")
	ErrRevokedToken       = errors.New("revoked token")
	ErrRefreshReuse       = errors.New("refresh token reuse detected")
	ErrForbidden          = errors.New("forbidden")
)

const (
	AccessType  = "user_access"
	RefreshType = "user_refresh"
)

// Config defines trusted JWT identity, keys, and token lifetimes.
type Config struct {
	Issuer, Audience, ActiveKID string
	PrivateKey                  ed25519.PrivateKey
	PublicKeys                  map[string]ed25519.PublicKey
	AccessTTL, RefreshTTL       time.Duration
	ClockSkew, WSTicketTTL      time.Duration
}

// Claims are intentionally identity-only; permissions are resolved from current database state.
type Claims struct {
	Type        string `json:"typ"`
	SessionID   string `json:"sid"`
	AuthVersion int64  `json:"ver"`
	jwt.RegisteredClaims
}

// Principal is the current authenticated and authorized user state.
type Principal struct {
	AgentID     int64               `json:"id"`
	Name        string              `json:"name"`
	Email       string              `json:"email"`
	SessionID   string              `json:"-"`
	AccessJTI   string              `json:"-"`
	AuthVersion int64               `json:"-"`
	SuperAdmin  bool                `json:"is_super_admin"`
	Permissions map[string]struct{} `json:"-"`
}

// PermissionList returns stable permission slugs for API responses.
func (p Principal) PermissionList() []string {
	out := make([]string, 0, len(p.Permissions))
	for permission := range p.Permissions {
		out = append(out, permission)
	}
	sort.Strings(out)
	return out
}

// HasPermission enforces super-admin and manage-implies-view semantics.
func (p Principal) HasPermission(permission string) bool {
	if p.SuperAdmin {
		return true
	}
	if _, ok := p.Permissions[permission]; ok {
		return true
	}
	if strings.HasSuffix(permission, ".view") {
		_, ok := p.Permissions[strings.TrimSuffix(permission, ".view")+".manage"]
		return ok
	}
	return false
}

// Tokens is returned by login and refresh endpoints.
type Tokens struct {
	AccessToken      string
	RefreshToken     string
	AccessExpiresAt  time.Time
	RefreshExpiresAt time.Time
	SessionID        string
}

// Service centralizes authentication state and token lifecycle.
type Service struct {
	db  *sql.DB
	cfg Config
	now func() time.Time
}

// NewService validates cryptographic configuration before serving requests.
func NewService(db *sql.DB, cfg Config) (*Service, error) {
	if db == nil || len(cfg.PrivateKey) != ed25519.PrivateKeySize || cfg.ActiveKID == "" || cfg.Issuer == "" || cfg.Audience == "" {
		return nil, errors.New("invalid JWT service configuration")
	}
	if len(cfg.PublicKeys[cfg.ActiveKID]) != ed25519.PublicKeySize {
		return nil, errors.New("active JWT public key is unavailable")
	}
	if cfg.AccessTTL <= 0 || cfg.RefreshTTL <= cfg.AccessTTL || cfg.WSTicketTTL <= 0 {
		return nil, errors.New("invalid JWT token lifetimes")
	}
	return &Service{db: db, cfg: cfg, now: time.Now}, nil
}

// Login verifies credentials and starts a refresh family.
func (s *Service) Login(ctx context.Context, email, password, userAgent, ip string) (Tokens, Principal, error) {
	var p Principal
	var hash, status string
	err := s.db.QueryRowContext(ctx, `SELECT id,name,email,password,is_super_admin,status,auth_version FROM agents WHERE email=$1 LIMIT 1`, strings.TrimSpace(email)).Scan(&p.AgentID, &p.Name, &p.Email, &hash, &p.SuperAdmin, &status, &p.AuthVersion)
	if err != nil || status != "active" || bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return Tokens{}, Principal{}, ErrInvalidCredentials
	}
	p.Permissions, err = loadPermissions(ctx, s.db, p.AgentID)
	if err != nil {
		return Tokens{}, Principal{}, err
	}
	sessionID, err := randomUUID()
	if err != nil {
		return Tokens{}, Principal{}, err
	}
	now := s.now().UTC()
	_, err = s.db.ExecContext(ctx, `INSERT INTO auth_refresh_sessions(id,agent_id,auth_version,expires_at,user_agent,ip_address) VALUES($1,$2,$3,$4,NULLIF($5,''),NULLIF($6,'')::inet)`, sessionID, p.AgentID, p.AuthVersion, now.Add(s.cfg.RefreshTTL), bounded(userAgent, 512), ip)
	if err != nil {
		return Tokens{}, Principal{}, fmt.Errorf("create refresh session: %w", err)
	}
	tokens, err := s.issuePair(ctx, p.AgentID, p.AuthVersion, sessionID, now, "")
	p.SessionID = sessionID
	return tokens, p, err
}

// VerifyAccess authenticates JWT and reloads current Agent and permission state.
func (s *Service) VerifyAccess(ctx context.Context, raw string) (Principal, error) {
	claims, err := s.parse(raw, AccessType)
	if err != nil {
		return Principal{}, err
	}
	if revoked, err := s.accessRevoked(ctx, claims.ID); err != nil || revoked {
		if err != nil {
			return Principal{}, err
		}
		return Principal{}, ErrRevokedToken
	}
	agentID, err := strconv.ParseInt(claims.Subject, 10, 64)
	if err != nil {
		return Principal{}, ErrInvalidToken
	}
	var p Principal
	var status string
	err = s.db.QueryRowContext(ctx, `SELECT id,name,email,is_super_admin,status,auth_version FROM agents WHERE id=$1`, agentID).Scan(&p.AgentID, &p.Name, &p.Email, &p.SuperAdmin, &status, &p.AuthVersion)
	if err != nil || status != "active" || p.AuthVersion != claims.AuthVersion {
		return Principal{}, ErrRevokedToken
	}
	var sessionValid bool
	err = s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM auth_refresh_sessions WHERE id=$1 AND agent_id=$2 AND auth_version=$3 AND revoked_at IS NULL AND expires_at>CURRENT_TIMESTAMP)`, claims.SessionID, agentID, claims.AuthVersion).Scan(&sessionValid)
	if err != nil || !sessionValid {
		if err != nil {
			return Principal{}, err
		}
		return Principal{}, ErrRevokedToken
	}
	p.Permissions, err = loadPermissions(ctx, s.db, agentID)
	if err != nil {
		return Principal{}, err
	}
	p.SessionID, p.AccessJTI = claims.SessionID, claims.ID
	return p, nil
}

// Refresh rotates a refresh token and revokes its family on reuse.
func (s *Service) Refresh(ctx context.Context, raw string) (Tokens, Principal, error) {
	claims, err := s.parse(raw, RefreshType)
	if err != nil {
		return Tokens{}, Principal{}, err
	}
	agentID, err := strconv.ParseInt(claims.Subject, 10, 64)
	if err != nil {
		return Tokens{}, Principal{}, ErrInvalidToken
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Tokens{}, Principal{}, err
	}
	defer tx.Rollback()
	var authVersion int64
	var status string
	var revoked sql.NullTime
	if err = tx.QueryRowContext(ctx, `SELECT a.auth_version,a.status,s.revoked_at FROM auth_refresh_sessions s JOIN agents a ON a.id=s.agent_id WHERE s.id=$1 AND s.agent_id=$2 FOR UPDATE`, claims.SessionID, agentID).Scan(&authVersion, &status, &revoked); err != nil || revoked.Valid || status != "active" || authVersion != claims.AuthVersion {
		return Tokens{}, Principal{}, ErrRevokedToken
	}
	oldHash := hashValue(claims.ID)
	var consumed sql.NullTime
	if err = tx.QueryRowContext(ctx, `SELECT consumed_at FROM auth_refresh_tokens WHERE jti_hash=$1 AND session_id=$2 FOR UPDATE`, oldHash, claims.SessionID).Scan(&consumed); err != nil {
		return Tokens{}, Principal{}, ErrRevokedToken
	}
	if consumed.Valid {
		_, _ = tx.ExecContext(ctx, `UPDATE auth_refresh_sessions SET revoked_at=CURRENT_TIMESTAMP,revoke_reason='refresh_reuse' WHERE id=$1 AND revoked_at IS NULL`, claims.SessionID)
		_, _ = tx.ExecContext(ctx, `UPDATE auth_refresh_tokens SET reuse_detected_at=CURRENT_TIMESTAMP,revoked_at=COALESCE(revoked_at,CURRENT_TIMESTAMP) WHERE session_id=$1`, claims.SessionID)
		if commitErr := tx.Commit(); commitErr != nil {
			return Tokens{}, Principal{}, commitErr
		}
		return Tokens{}, Principal{}, ErrRefreshReuse
	}
	now := s.now().UTC()
	tokens, accessClaims, refreshClaims, err := s.makePair(agentID, authVersion, claims.SessionID, now)
	if err != nil {
		return Tokens{}, Principal{}, err
	}
	newHash := hashValue(refreshClaims.ID)
	if _, err = tx.ExecContext(ctx, `UPDATE auth_refresh_tokens SET consumed_at=CURRENT_TIMESTAMP,replaced_by_hash=$2 WHERE jti_hash=$1`, oldHash, newHash); err != nil {
		return Tokens{}, Principal{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO auth_refresh_tokens(jti_hash,session_id,issued_at,expires_at) VALUES($1,$2,$3,$4)`, newHash, claims.SessionID, now, refreshClaims.ExpiresAt.Time); err != nil {
		return Tokens{}, Principal{}, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE auth_refresh_sessions SET last_used_at=CURRENT_TIMESTAMP WHERE id=$1`, claims.SessionID); err != nil {
		return Tokens{}, Principal{}, err
	}
	if err = tx.Commit(); err != nil {
		return Tokens{}, Principal{}, err
	}
	_ = accessClaims
	p, err := s.principal(ctx, agentID, claims.SessionID, authVersion)
	return tokens, p, err
}

func (s *Service) issuePair(ctx context.Context, agentID, authVersion int64, sessionID string, now time.Time, replaced string) (Tokens, error) {
	tokens, _, refreshClaims, err := s.makePair(agentID, authVersion, sessionID, now)
	if err != nil {
		return Tokens{}, err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO auth_refresh_tokens(jti_hash,session_id,issued_at,expires_at,replaced_by_hash) VALUES($1,$2,$3,$4,NULLIF($5,''))`, hashValue(refreshClaims.ID), sessionID, now, refreshClaims.ExpiresAt.Time, replaced)
	return tokens, err
}

func (s *Service) makePair(agentID, authVersion int64, sessionID string, now time.Time) (Tokens, Claims, Claims, error) {
	access, err := s.newClaims(agentID, authVersion, sessionID, AccessType, now, s.cfg.AccessTTL)
	if err != nil {
		return Tokens{}, Claims{}, Claims{}, err
	}
	refresh, err := s.newClaims(agentID, authVersion, sessionID, RefreshType, now, s.cfg.RefreshTTL)
	if err != nil {
		return Tokens{}, Claims{}, Claims{}, err
	}
	accessRaw, err := s.sign(access)
	if err != nil {
		return Tokens{}, Claims{}, Claims{}, err
	}
	refreshRaw, err := s.sign(refresh)
	if err != nil {
		return Tokens{}, Claims{}, Claims{}, err
	}
	return Tokens{AccessToken: accessRaw, RefreshToken: refreshRaw, AccessExpiresAt: access.ExpiresAt.Time, RefreshExpiresAt: refresh.ExpiresAt.Time, SessionID: sessionID}, access, refresh, nil
}

func (s *Service) newClaims(agentID, version int64, sessionID, typ string, now time.Time, ttl time.Duration) (Claims, error) {
	jti, err := randomToken(24)
	if err != nil {
		return Claims{}, err
	}
	return Claims{Type: typ, SessionID: sessionID, AuthVersion: version, RegisteredClaims: jwt.RegisteredClaims{Issuer: s.cfg.Issuer, Subject: strconv.FormatInt(agentID, 10), Audience: jwt.ClaimStrings{s.cfg.Audience}, ExpiresAt: jwt.NewNumericDate(now.Add(ttl)), NotBefore: jwt.NewNumericDate(now), IssuedAt: jwt.NewNumericDate(now), ID: jti}}, nil
}

func (s *Service) sign(claims Claims) (string, error) {
	token := jwt.NewWithClaims(jwt.SigningMethodEdDSA, claims)
	token.Header["kid"] = s.cfg.ActiveKID
	return token.SignedString(s.cfg.PrivateKey)
}

func (s *Service) parse(raw, typ string) (Claims, error) {
	var claims Claims
	token, err := jwt.ParseWithClaims(raw, &claims, func(token *jwt.Token) (any, error) {
		if token.Method != jwt.SigningMethodEdDSA {
			return nil, ErrInvalidToken
		}
		kid, _ := token.Header["kid"].(string)
		key := s.cfg.PublicKeys[kid]
		if len(key) != ed25519.PublicKeySize {
			return nil, ErrInvalidToken
		}
		return key, nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodEdDSA.Alg()}), jwt.WithIssuer(s.cfg.Issuer), jwt.WithAudience(s.cfg.Audience), jwt.WithLeeway(s.cfg.ClockSkew), jwt.WithExpirationRequired(), jwt.WithIssuedAt())
	if err != nil || !token.Valid || claims.Type != typ || claims.Subject == "" || claims.SessionID == "" || claims.ID == "" || claims.AuthVersion < 1 {
		return Claims{}, ErrInvalidToken
	}
	return claims, nil
}
