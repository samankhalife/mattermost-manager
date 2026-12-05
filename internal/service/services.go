package service

import (
	"context"
	"crypto/rand"
	"fmt"
	"github.com/samankhalife/mattermost-manager/internal/domain"
	"github.com/samankhalife/mattermost-manager/internal/mattermost"
	"github.com/samankhalife/mattermost-manager/internal/repository"
	"golang.org/x/crypto/bcrypt"
	"math/big"
	"strings"
)

// AgentService creates the local identity first and best-effort provisions its Mattermost counterpart.
type AgentService struct {
	Agents repository.AgentRepository
	Tags   repository.TagRepository
	MM     mattermost.Client
}

// AgentResult exposes provisioning details needed for partial-success operator feedback.
type AgentResult struct {
	Agent            *domain.Agent
	Password         string
	PasswordType     string
	MattermostStatus string
	MattermostUserID string
	MattermostError  string
}

// Create persists a usable local agent even when downstream Mattermost provisioning fails.
func (s *AgentService) Create(ctx context.Context, name, email, department, password string, unique bool) (*AgentResult, error) {
	if password == "" {
		if unique {
			password = uniquePassword(email, department)
		} else {
			// TODO: Remove the shared legacy fallback; it creates predictable credentials when callers omit a password.
			password = "arvan2024!"
		}
	}
	a := &domain.Agent{Name: name, Email: email, Status: "active"}
	hash, e := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if e != nil {
		return nil, e
	}
	a.Password = string(hash)
	if e = s.Agents.CreateAgent(ctx, a); e != nil {
		return nil, e
	}
	r := &AgentResult{Agent: a, Password: password, PasswordType: "default", MattermostStatus: "no_config"}
	if department != "" {
		t, e := s.Tags.FindOrCreate(ctx, department, "Department: "+department, tagColor(department))
		if e != nil {
			return nil, e
		}
		_ = s.Agents.AttachTag(ctx, a.ID, t.ID)
		a.Tags = []domain.Tag{*t}
	}
	if unique {
		r.PasswordType = "generated"
	}
	if password != "arvan2024!" && !unique {
		r.PasswordType = "custom"
	}
	username := strings.ReplaceAll(strings.Split(email, "@")[0], ".", "_")
	id, e := s.MM.CreateUser(ctx, username, email, password, name, false)
	if e == nil {
		r.MattermostStatus = "success"
		r.MattermostUserID = id
		_ = s.Agents.SetMattermostUserID(ctx, a.ID, id)
	} else {
		r.MattermostError = e.Error()
	}
	return r, nil
}

// Bulk processes agents independently so one invalid or conflicting row does not abort the import.
func (s *AgentService) Bulk(ctx context.Context, items []map[string]any, defaultPassword string, unique bool) ([]map[string]any, []map[string]any) {
	ok := []map[string]any{}
	fail := []map[string]any{}
	for i, item := range items {
		name, _ := item["name"].(string)
		email, _ := item["email"].(string)
		department, _ := item["department"].(string)
		password, _ := item["password"].(string)
		if _, e := s.Agents.ByEmail(ctx, email); e == nil {
			fail = append(fail, map[string]any{"index": i, "email": email, "error": "Agent with this email already exists"})
			continue
		}
		if password == "" {
			password = defaultPassword
		}
		r, e := s.Create(ctx, name, email, department, password, unique)
		if e != nil {
			fail = append(fail, map[string]any{"index": i, "email": email, "error": e.Error()})
			continue
		}
		ok = append(ok, map[string]any{"index": i, "id": r.Agent.ID, "name": name, "email": email, "department": department, "password": r.Password, "password_type": r.PasswordType, "mattermost_status": r.MattermostStatus, "mattermost_user_id": r.MattermostUserID, "mattermost_error": r.MattermostError})
	}
	return ok, fail
}
func tagColor(d string) string {
	switch d {
	case "Development":
		return "#3B82F6"
	case "Tier 1":
		return "#10B981"
	case "Tier 2":
		return "#F59E0B"
	case "Team Lead":
		return "#EF4444"
	case "QC":
		return "#06B6D4"
	}
	return "#6B7280"
}
func uniquePassword(email, department string) string {
	prefix := strings.Split(email, "@")[0]
	n, _ := rand.Int(rand.Reader, big.NewInt(900))
	p := prefix + "-" + strings.ToLower(strings.ReplaceAll(department, " ", "")) + fmt.Sprintf("%03d!", n.Int64()+100)
	if len(p) < 8 {
		p = "arvan-" + p
	}
	return p
}

// TeamService coordinates remote team creation with the local ownership and access model.
type TeamService struct {
	Teams  repository.TeamRepository
	Agents repository.AgentRepository
	Tags   repository.TagRepository
	MM     mattermost.Client
}

var allowedTags = []string{"Tier 1", "Tier 2", "QC", "Team Lead"}

// Create provisions Mattermost before persisting local metadata, with optional best-effort agent membership.
func (s *TeamService) Create(ctx context.Context, name, display, description, typ string, auto bool, tagIDs []int64) (*domain.MattermostTeam, map[string]any, error) {
	if typ == "" {
		typ = "I"
	}
	slug := mattermost.SanitizeName(name)
	exists, e := s.MM.TeamExists(ctx, slug)
	if e != nil {
		return nil, nil, e
	}
	if exists {
		return nil, nil, repository.ErrConflict
	}
	mm, e := s.MM.CreateTeam(ctx, name, display, description, typ)
	if e != nil {
		return nil, nil, e
	}
	if _, e = s.MM.RenameChannel(ctx, mm.ID, "town-square", "General"); e != nil {
		return nil, nil, fmt.Errorf("rename Town Square channel: %w", e)
	}
	if _, e = s.MM.RenameChannel(ctx, mm.ID, "off-topic", "Announcement"); e != nil {
		return nil, nil, fmt.Errorf("rename Off-Topic channel: %w", e)
	}
	owner, e := s.Agents.FirstActive(ctx)
	if e != nil {
		return nil, nil, fmt.Errorf("no active agent available to assign as team owner")
	}
	t := &domain.MattermostTeam{Name: name, MattermostName: &mm.Name, DisplayName: display, MattermostTeamID: mm.ID, Description: &description, AgentID: &owner.ID, Type: typ, IsActive: true}
	if e = s.Teams.CreateTeam(ctx, t); e != nil {
		return nil, nil, e
	}
	if len(tagIDs) > 0 {
		_ = s.Teams.SetTags(ctx, t.ID, tagIDs)
	}
	result := map[string]any{}
	if auto {
		agents, _ := s.Agents.ActiveWithTags(ctx, allowedTags)
		restricted, _ := s.Agents.ActiveWithoutTags(ctx, allowedTags)
		added := 0
		failed := 0
		for _, a := range agents {
			if a.MattermostUserID != nil && s.MM.AddTeamMember(ctx, mm.ID, *a.MattermostUserID) == nil {
				added++
			} else {
				failed++
			}
		}
		tags, _ := s.Tags.ByNames(ctx, allowedTags)
		ids := make([]int64, len(tags))
		for i, v := range tags {
			ids[i] = v.ID
		}
		_ = s.Teams.SetTags(ctx, t.ID, ids)
		total, _ := s.Agents.ActiveCount(ctx)
		result = map[string]any{"total_agents": total, "allowed_agents": len(agents), "restricted_agents": restricted, "successfully_added": added, "failed_to_add": failed, "allowed_tags": allowedTags}
	}
	return t, result, nil
}
