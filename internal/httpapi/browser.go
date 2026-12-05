package httpapi

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/samankhalife/mattermost-manager/internal/auth"
	"github.com/samankhalife/mattermost-manager/internal/mattermost"
)

func (h handler) login(w http.ResponseWriter, r *http.Request) {
	var input struct{ Email, Password string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&input) != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "invalid request"})
		return
	}
	if h.d.Auth == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"message": "authentication unavailable"})
		return
	}
	tokens, principal, err := h.d.Auth.Login(r.Context(), input.Email, input.Password, r.UserAgent(), remoteIP(r))
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "invalid credentials"})
		return
	}
	writeJSON(w, http.StatusOK, tokenResponse(tokens, principal))
}

func (h handler) refresh(w http.ResponseWriter, r *http.Request) {
	var input struct {
		RefreshToken string `json:"refresh_token"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&input) != nil || strings.TrimSpace(input.RefreshToken) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "refresh_token is required"})
		return
	}
	tokens, principal, err := h.d.Auth.Refresh(r.Context(), input.RefreshToken)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "invalid refresh token"})
		return
	}
	writeJSON(w, http.StatusOK, tokenResponse(tokens, principal))
}

func (h handler) me(w http.ResponseWriter, r *http.Request) {
	principal, ok := requestPrincipal(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "unauthenticated"})
		return
	}
	writeJSON(w, http.StatusOK, principalDTO(principal))
}

func (h handler) logout(w http.ResponseWriter, r *http.Request) {
	principal, ok := requestPrincipal(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "unauthenticated"})
		return
	}
	expires := time.Now().UTC().Add(15 * time.Minute)
	if token := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")); token != "" {
		var claims auth.Claims
		if parsed, _, err := jwt.NewParser().ParseUnverified(token, &claims); err == nil && parsed != nil && claims.ExpiresAt != nil {
			expires = claims.ExpiresAt.Time
		}
	}
	if err := h.d.Auth.Logout(r.Context(), principal, expires); err != nil {
		serverErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h handler) logoutAll(w http.ResponseWriter, r *http.Request) {
	principal, ok := requestPrincipal(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "unauthenticated"})
		return
	}
	if err := h.d.Auth.LogoutAll(r.Context(), principal.AgentID); err != nil {
		serverErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h handler) realtimeTicket(w http.ResponseWriter, r *http.Request) {
	principal, ok := requestPrincipal(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "unauthenticated"})
		return
	}
	ticket, expires, err := h.d.Auth.CreateWebSocketTicket(r.Context(), principal)
	if err != nil {
		serverErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ticket": ticket, "expires_in": max(0, int(time.Until(expires).Seconds()))})
}

func (h handler) dashboard(w http.ResponseWriter, r *http.Request) {
	data := map[string]any{}
	for key, query := range map[string]string{
		"agents": `SELECT COUNT(*) FROM agents`, "teams": `SELECT COUNT(*) FROM mattermost_teams`, "teams_active": `SELECT COUNT(*) FROM mattermost_teams WHERE is_active=TRUE`,
		"channels": `SELECT COUNT(*) FROM mattermost_channels`, "channels_active": `SELECT COUNT(*) FROM mattermost_channels WHERE is_active=TRUE`, "broadcasts": `SELECT COUNT(*) FROM broadcasts`, "notifications": `SELECT COUNT(*) FROM channel_notifications`,
	} {
		var count int
		if err := h.d.DB.QueryRowContext(r.Context(), query).Scan(&count); err == nil {
			data[key] = count
		}
	}
	started := time.Now()
	err := h.d.DB.PingContext(r.Context())
	if err == nil {
		data["database_latency_ms"] = time.Since(started).Milliseconds()
	} else {
		data["database_latency_ms"] = nil
	}
	data["mattermost_connected"] = nil
	data["mattermost"] = gin.H{"status": "not_configured"}
	if config, configErr := h.loadSettings(r.Context()); configErr == nil && config != nil {
		status := "inactive"
		var latency any
		if config.IsActive {
			status = "unreachable"
			started := time.Now()
			if client, clientErr := mattermost.New(mattermost.Config{URL: config.ServerURL, Token: config.APIToken, Timeout: 3 * time.Second, RetryCount: 0}); clientErr == nil {
				ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
				_, checkErr := client.GetUser(ctx, "me")
				cancel()
				latency = time.Since(started).Milliseconds()
				if checkErr == nil {
					status = "connected"
				} else {
					status = "invalid_token"
				}
			}
		}
		data["mattermost_connected"] = status == "connected"
		data["mattermost"] = gin.H{"status": status, "latency_ms": latency, "server_url": config.ServerURL, "public_url": nullable(config.PublicURL), "checked_at": time.Now().UTC()}
	}
	data["system_load_percent"] = nil
	writeJSON(w, http.StatusOK, data)
}

func (h handler) listAgentsBrowser(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.browserPrincipal(r); !ok {
		writeJSON(w, 401, map[string]string{"message": "unauthenticated"})
		return
	}
	rows, err := h.d.DB.QueryContext(r.Context(), `SELECT id,name,email,is_super_admin,mattermost_user_id,status,created_at,updated_at FROM agents ORDER BY id`)
	if err != nil {
		serverErr(w, err)
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id int64
		var name, email, status string
		var super bool
		var mm sql.NullString
		var created, updated time.Time
		if err := rows.Scan(&id, &name, &email, &super, &mm, &status, &created, &updated); err != nil {
			serverErr(w, err)
			return
		}
		items = append(items, map[string]any{"id": id, "name": name, "email": email, "is_super_admin": super, "mattermost_user_id": nullable(mm), "status": status, "created_at": created, "updated_at": updated})
	}
	if err := rows.Err(); err != nil {
		serverErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"data": items, "meta": map[string]int{"total": len(items)}})
}

func (h handler) listSimple(table string, columns string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := h.browserPrincipal(r); !ok {
			writeJSON(w, 401, map[string]string{"message": "unauthenticated"})
			return
		}
		rows, err := h.d.DB.QueryContext(r.Context(), `SELECT `+columns+` FROM `+table+` ORDER BY id`)
		if err != nil {
			serverErr(w, err)
			return
		}
		defer rows.Close()
		cols, err := rows.Columns()
		if err != nil {
			serverErr(w, err)
			return
		}
		items := []map[string]any{}
		for rows.Next() {
			vals := make([]any, len(cols))
			refs := make([]any, len(cols))
			for i := range vals {
				refs[i] = &vals[i]
			}
			if err := rows.Scan(refs...); err != nil {
				serverErr(w, err)
				return
			}
			item := map[string]any{}
			for i, c := range cols {
				item[c] = normalizeDB(vals[i])
			}
			items = append(items, item)
		}
		if err := rows.Err(); err != nil {
			serverErr(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"data": items, "meta": map[string]int{"total": len(items)}})
	}
}

func principalDTO(p auth.Principal) map[string]any {
	return map[string]any{"id": p.AgentID, "name": p.Name, "email": p.Email, "status": "active", "is_super_admin": p.SuperAdmin, "permissions": p.PermissionList()}
}

func tokenResponse(tokens auth.Tokens, principal auth.Principal) map[string]any {
	return map[string]any{
		"access_token": tokens.AccessToken, "refresh_token": tokens.RefreshToken, "token_type": "Bearer",
		"expires_in":         max(0, int(time.Until(tokens.AccessExpiresAt).Seconds())),
		"refresh_expires_in": max(0, int(time.Until(tokens.RefreshExpiresAt).Seconds())),
		"user":               principalDTO(principal),
	}
}

func remoteIP(r *http.Request) string {
	value := strings.TrimSpace(r.Header.Get("X-Forwarded-For"))
	if before, _, ok := strings.Cut(value, ","); ok {
		value = strings.TrimSpace(before)
	}
	if value == "" {
		value, _, _ = strings.Cut(r.RemoteAddr, ":")
	}
	return value
}
func secureToken() (string, error) {
	b := make([]byte, 32)
	if _, e := rand.Read(b); e != nil {
		return "", e
	}
	return hex.EncodeToString(b), nil
}
func nullable(v sql.NullString) any {
	if v.Valid {
		return v.String
	}
	return nil
}
func normalizeDB(v any) any {
	if b, ok := v.([]byte); ok {
		return string(b)
	}
	return v
}
