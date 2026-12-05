package httpapi

import (
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/samankhalife/mattermost-manager/internal/analytics"
	"github.com/samankhalife/mattermost-manager/internal/auth"
	"github.com/samankhalife/mattermost-manager/internal/broadcast"
	"github.com/samankhalife/mattermost-manager/internal/incidents"
	"github.com/samankhalife/mattermost-manager/internal/integrations"
	"github.com/samankhalife/mattermost-manager/internal/mattermost"
	"github.com/samankhalife/mattermost-manager/internal/queue"
	"github.com/samankhalife/mattermost-manager/internal/repository"
	"github.com/samankhalife/mattermost-manager/internal/service"
	"github.com/samankhalife/mattermost-manager/internal/surveys"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Dependencies supplies HTTP handlers with application services and operational dependencies.
type Dependencies struct {
	Agents                *service.AgentService
	Teams                 *service.TeamService
	AgentsRepo            repository.AgentRepository
	TeamsRepo             repository.TeamRepository
	MM                    mattermost.Client
	MMProvider            *mattermost.Provider
	Notifications         repository.NotificationRepository
	DB                    *sql.DB
	Auth                  *auth.Service
	Analytics             *analytics.Service
	Queue                 *queue.Store
	Surveys               *surveys.Service
	Incidents             *incidents.Service
	Integrations          *integrations.Service
	IntegrationTester     integrationConnectionTester
	SideEffectFence       bool
	ShadowReadsOnly       bool
	Broadcasts            *broadcast.Service
	WebhookSecret         string
	WebhookSecretRequired bool
	Realtime              *RealtimeHub
	ChannelIngestion      ChannelIngestionService
	MattermostReconciler  *service.MattermostReconciler
}

// NewHandler builds the API router; the optional dependency keeps legacy zero-argument callers source-compatible.
func NewHandler(deps ...Dependencies) http.Handler {
	if len(deps) == 0 {
		return ginRouter(Dependencies{})
	}
	return ginRouter(deps[0])
}

type handler struct{ d Dependencies }

func removedAdmin(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusGone, map[string]string{"error": "the legacy admin UI was removed; use /frontend/"})
}

func root(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("mattermost manager is running"))
}
func health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "timestamp": time.Now().UTC().Format(time.RFC3339), "service": "Mattermost Manager API"})
}

func (h handler) readiness(w http.ResponseWriter, r *http.Request) {
	if h.d.DB == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "not_ready", "reason": "database unavailable"})
		return
	}
	if err := h.d.DB.PingContext(r.Context()); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "not_ready", "reason": "database ping failed"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

func metrics(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	_, _ = w.Write([]byte("# HELP mattermost_manager_up Process availability.\n# TYPE mattermost_manager_up gauge\nmattermost_manager_up 1\n"))
}
func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func decode(r *http.Request, v any) error {
	return json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20)).Decode(v)
}
func validation(w http.ResponseWriter, errs map[string][]string) {
	writeJSON(w, 422, map[string]any{"success": false, "message": "Validation failed", "errors": errs})
}
func (h handler) createAgent(w http.ResponseWriter, r *http.Request) {
	if h.writesForbidden(w) {
		return
	}
	var x struct {
		Name       string `json:"name"`
		Email      string `json:"email"`
		Department string `json:"department"`
		Password   string `json:"password"`
		Unique     bool   `json:"generate_unique_password"`
	}
	if decode(r, &x) != nil || x.Name == "" || !strings.Contains(x.Email, "@") || (x.Password != "" && len(x.Password) < 8) {
		validation(w, map[string][]string{"agent": {"The name, email, and password fields are invalid."}})
		return
	}
	res, e := h.d.Agents.Create(r.Context(), x.Name, x.Email, x.Department, x.Password, x.Unique)
	if errors.Is(e, repository.ErrConflict) {
		validation(w, map[string][]string{"email": {"The email has already been taken."}})
		return
	}
	if e != nil {
		writeJSON(w, 500, map[string]any{"success": false, "message": "Failed to create agent", "error": e.Error()})
		return
	}
	writeJSON(w, 201, map[string]any{"success": true, "message": "Agent created successfully", "data": map[string]any{"id": res.Agent.ID, "name": res.Agent.Name, "email": res.Agent.Email, "department": x.Department, "password": res.Password, "password_type": res.PasswordType, "mattermost_status": res.MattermostStatus, "mattermost_user_id": res.MattermostUserID, "mattermost_error": res.MattermostError, "tags": res.Agent.Tags}})
}
func (h handler) listAgents(w http.ResponseWriter, r *http.Request) {
	a, e := h.d.AgentsRepo.ListAgents(r.Context())
	if e != nil {
		serverErr(w, e)
		return
	}
	writeJSON(w, 200, map[string]any{"success": true, "data": a})
}
func (h handler) bulkAgents(w http.ResponseWriter, r *http.Request) {
	if h.writesForbidden(w) {
		return
	}
	var x struct {
		Agents          []map[string]any `json:"agents"`
		DefaultPassword string           `json:"default_password"`
		Unique          bool             `json:"generate_unique_passwords"`
	}
	if decode(r, &x) != nil || len(x.Agents) == 0 {
		validation(w, map[string][]string{"agents": {"The agents field is required."}})
		return
	}
	if x.DefaultPassword == "" {
		x.DefaultPassword = "arvan2024!"
	}
	ok, fail := h.d.Agents.Bulk(r.Context(), x.Agents, x.DefaultPassword, x.Unique)
	created, failed, skipped := 0, 0, 0
	for _, v := range ok {
		switch v["mattermost_status"] {
		case "success":
			created++
		case "no_config":
			skipped++
		default:
			failed++
		}
	}
	writeJSON(w, 200, map[string]any{"success": true, "message": "Bulk import completed", "summary": map[string]any{"total_processed": len(x.Agents), "successful": len(ok), "failed": len(fail), "mattermost_created": created, "mattermost_failed": failed, "mattermost_skipped": skipped}, "successful_imports": ok, "failures": fail, "mattermost_summary": map[string]any{"created": created, "failed": failed, "skipped": skipped, "no_config": skipped}})
}
func (h handler) deleteAgents(w http.ResponseWriter, r *http.Request) {
	if h.writesForbidden(w) {
		return
	}
	if e := h.d.AgentsRepo.DeleteAllAgents(r.Context()); e != nil {
		serverErr(w, e)
		return
	}
	writeJSON(w, 200, map[string]any{"success": true, "message": "All agents deleted successfully"})
}
func (h handler) createTeam(w http.ResponseWriter, r *http.Request) {
	if h.writesForbidden(w) {
		return
	}
	var x struct {
		Name        string  `json:"name"`
		DisplayName string  `json:"display_name"`
		Description string  `json:"description"`
		Type        string  `json:"type"`
		Auto        *bool   `json:"auto_assign_agents"`
		TagIDs      []int64 `json:"tag_ids"`
	}
	if decode(r, &x) != nil || x.Name == "" || x.DisplayName == "" || (x.Type != "" && x.Type != "I" && x.Type != "O") {
		validation(w, map[string][]string{"team": {"The name and display_name fields are required; type must be I or O."}})
		return
	}
	auto := true
	if x.Auto != nil {
		auto = *x.Auto
	}
	t, a, e := h.d.Teams.Create(r.Context(), x.Name, x.DisplayName, x.Description, x.Type, auto, x.TagIDs)
	if e != nil {
		code := 500
		if errors.Is(e, repository.ErrConflict) || errors.Is(e, mattermost.ErrUnavailable) || strings.Contains(e.Error(), "no active agent") {
			code = 422
		}
		writeJSON(w, code, map[string]any{"success": false, "message": "Failed to create team in Mattermost", "error": e.Error()})
		return
	}
	writeJSON(w, 201, map[string]any{"success": true, "message": "Team created successfully", "data": map[string]any{"id": t.ID, "name": t.Name, "display_name": t.DisplayName, "description": t.Description, "type": t.Type, "mattermost_team_id": t.MattermostTeamID, "mattermost_status": "success", "agent_assignment": a, "default_channels_created": false}})
}
func (h handler) listTeams(w http.ResponseWriter, r *http.Request) {
	t, e := h.d.TeamsRepo.ListTeams(r.Context())
	if e != nil {
		serverErr(w, e)
		return
	}
	writeJSON(w, 200, map[string]any{"success": true, "data": t})
}
func (h handler) bulkTeams(w http.ResponseWriter, r *http.Request) {
	if h.writesForbidden(w) {
		return
	}
	var x struct {
		Teams []struct {
			Name        string `json:"name"`
			DisplayName string `json:"display_name"`
			Description string `json:"description"`
			Type        string `json:"type"`
		} `json:"teams"`
		Auto *bool `json:"auto_assign_agents"`
	}
	if decode(r, &x) != nil || len(x.Teams) == 0 {
		validation(w, map[string][]string{"teams": {"The teams field is required."}})
		return
	}
	auto := true
	if x.Auto != nil {
		auto = *x.Auto
	}
	ok := []any{}
	fail := []any{}
	for i, v := range x.Teams {
		t, a, e := h.d.Teams.Create(r.Context(), v.Name, v.DisplayName, v.Description, v.Type, auto, nil)
		if e != nil {
			fail = append(fail, map[string]any{"index": i, "name": v.Name, "error": e.Error()})
			continue
		}
		ok = append(ok, map[string]any{"index": i, "id": t.ID, "name": t.Name, "display_name": t.DisplayName, "mattermost_team_id": t.MattermostTeamID, "mattermost_status": "success", "agent_assignment": a, "default_channels_created": false})
	}
	writeJSON(w, 200, map[string]any{"success": true, "message": "Bulk team import completed", "summary": map[string]any{"total_processed": len(x.Teams), "successful": len(ok), "failed": len(fail), "auto_assign_agents": auto}, "successful_imports": ok, "failures": fail})
}
func (h handler) deleteTeams(w http.ResponseWriter, r *http.Request) {
	if h.writesForbidden(w) {
		return
	}
	teams, e := h.d.TeamsRepo.ListTeams(r.Context())
	if e == nil {
		for _, t := range teams {
			_ = h.d.MM.ArchiveTeam(r.Context(), t.MattermostTeamID)
		}
	}
	if e = h.d.TeamsRepo.DeleteAllTeams(r.Context()); e != nil {
		serverErr(w, e)
		return
	}
	writeJSON(w, 200, map[string]any{"success": true, "message": "All teams deleted successfully"})
}
func (h handler) teamID(r *http.Request) (int64, error) {
	return strconv.ParseInt(r.PathValue("id"), 10, 64)
}
func (h handler) assignAgents(w http.ResponseWriter, r *http.Request) {
	if h.writesForbidden(w) {
		return
	}
	id, e := h.teamID(r)
	if e != nil {
		validation(w, map[string][]string{"team_id": {"Invalid team ID"}})
		return
	}
	t, e := h.d.TeamsRepo.ByID(r.Context(), id)
	if e != nil {
		validation(w, map[string][]string{"team_id": {"Invalid team ID"}})
		return
	}
	agents, _ := h.d.AgentsRepo.ActiveWithTags(r.Context(), []string{"Tier 1", "Tier 2", "QC", "Team Lead"})
	added, failed := 0, 0
	for _, a := range agents {
		if a.MattermostUserID != nil && h.d.MM.AddTeamMember(r.Context(), t.MattermostTeamID, *a.MattermostUserID) == nil {
			added++
		} else {
			failed++
		}
	}
	total, _ := h.d.AgentsRepo.ActiveCount(r.Context())
	restricted, _ := h.d.AgentsRepo.ActiveWithoutTags(r.Context(), []string{"Tier 1", "Tier 2", "QC", "Team Lead"})
	writeJSON(w, 200, map[string]any{"success": true, "message": "Agents assigned to team successfully", "team": map[string]any{"id": t.ID, "name": t.Name, "display_name": t.DisplayName}, "assignment_result": map[string]any{"total_agents": total, "allowed_agents": len(agents), "restricted_agents": restricted, "successfully_added": added, "failed_to_add": failed, "allowed_tags": []string{"Tier 1", "Tier 2", "QC", "Team Lead"}}})
}
func (h handler) invite(w http.ResponseWriter, r *http.Request) {
	if h.writesForbidden(w) {
		return
	}
	id, e := h.teamID(r)
	if e != nil {
		validation(w, map[string][]string{"team_id": {"Invalid team ID"}})
		return
	}
	t, e := h.d.TeamsRepo.ByID(r.Context(), id)
	if e != nil {
		validation(w, map[string][]string{"team_id": {"Invalid team ID"}})
		return
	}
	in, e := h.d.MM.GenerateInvite(r.Context(), t.MattermostTeamID)
	if e != nil {
		writeJSON(w, 422, map[string]any{"success": false, "message": "Failed to generate invite link", "error": e.Error()})
		return
	}
	_ = h.d.TeamsRepo.SetInvite(r.Context(), id, in.Link, in.Token)
	writeJSON(w, 200, map[string]any{"success": true, "message": "Invite link generated successfully", "data": map[string]any{"team_id": id, "name": t.Name, "display_name": t.DisplayName, "invite_link": in.Link, "invite_token": in.Token}})
}
func (h handler) fencedWebhook(w http.ResponseWriter, r *http.Request) {
	if h.writesForbidden(w) {
		return
	}
	h.webhook(w, r)
}
func (h handler) writesForbidden(w http.ResponseWriter) bool {
	if !h.d.SideEffectFence && !h.d.ShadowReadsOnly {
		return false
	}
	writeJSON(w, http.StatusForbidden, map[string]any{"success": false, "error": "writes disabled by side-effect fence"})
	return true
}
func serverErr(w http.ResponseWriter, e error) {
	writeJSON(w, 500, map[string]any{"success": false, "error": e.Error()})
}
