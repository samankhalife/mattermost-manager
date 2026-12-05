package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/samankhalife/mattermost-manager/internal/domain"
)

var ErrNotFound = errors.New("record not found")
var ErrConflict = errors.New("record already exists")

type AgentRepository interface {
	CreateAgent(context.Context, *domain.Agent) error
	ByEmail(context.Context, string) (*domain.Agent, error)
	ListAgents(context.Context) ([]domain.Agent, error)
	DeleteAllAgents(context.Context) error
	FirstActive(context.Context) (*domain.Agent, error)
	ActiveWithTags(context.Context, []string) ([]domain.Agent, error)
	ActiveWithoutTags(context.Context, []string) (int, error)
	ActiveCount(context.Context) (int, error)
	SetMattermostUserID(context.Context, int64, string) error
	AttachTag(context.Context, int64, int64) error
}
type TagRepository interface {
	FindOrCreate(context.Context, string, string, string) (*domain.Tag, error)
	ByIDs(context.Context, []int64) ([]domain.Tag, error)
	ByNames(context.Context, []string) ([]domain.Tag, error)
}
type TeamRepository interface {
	CreateTeam(context.Context, *domain.MattermostTeam) error
	ByName(context.Context, string) (*domain.MattermostTeam, error)
	ByID(context.Context, int64) (*domain.MattermostTeam, error)
	ListTeams(context.Context) ([]domain.MattermostTeam, error)
	DeleteAllTeams(context.Context) error
	SetTags(context.Context, int64, []int64) error
	SetProducts(context.Context, int64, []int64) error
	SetInvite(context.Context, int64, string, string) error
}
type MattermostRuntimeConfig struct {
	ID         int64
	ServerURL  string
	APIToken   string
	Timeout    time.Duration
	RetryCount int
	UpdatedAt  time.Time
}

type MattermostConfigStore interface {
	ActiveMattermostConfig(context.Context) (MattermostRuntimeConfig, error)
}

type CatalogRepository interface {
	CreatePermission(context.Context, *domain.Permission) error
	CreateCustomer(context.Context, *domain.Customer) error
	CreateProduct(context.Context, *domain.Product) error
	CreateConfig(context.Context, *domain.MattermostConfig) error
	CreateChannel(context.Context, *domain.MattermostChannel) error
}

type SQL struct{ db *sql.DB }

func New(db *sql.DB) *SQL { return &SQL{db: db} }
func isDup(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "duplicate") || strings.Contains(message, "23505")
}

func (s *SQL) insertID(ctx context.Context, query string, args ...any) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, query+` RETURNING id`, args...).Scan(&id)
	return id, err
}

func (s *SQL) ActiveMattermostConfig(ctx context.Context) (MattermostRuntimeConfig, error) {
	var result MattermostRuntimeConfig
	var raw []byte
	var updated sql.NullTime
	err := s.db.QueryRowContext(ctx, `SELECT id,server_url,api_token,COALESCE(default_settings,'{}'::jsonb),updated_at FROM mattermost_configs WHERE is_active=TRUE AND server_url<>'' AND api_token<>'' ORDER BY updated_at DESC,id DESC LIMIT 1`).Scan(&result.ID, &result.ServerURL, &result.APIToken, &raw, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return result, ErrNotFound
	}
	if err != nil {
		return result, err
	}
	var defaults struct {
		RequestTimeoutSeconds int `json:"request_timeout_seconds"`
		RetryCount            int `json:"retry_count"`
	}
	_ = json.Unmarshal(raw, &defaults)
	if defaults.RequestTimeoutSeconds > 0 {
		result.Timeout = time.Duration(defaults.RequestTimeoutSeconds) * time.Second
	}
	if defaults.RetryCount >= 0 {
		result.RetryCount = defaults.RetryCount
	}
	if updated.Valid {
		result.UpdatedAt = updated.Time
	}
	return result, nil
}
func (s *SQL) CreateAgent(ctx context.Context, a *domain.Agent) error {
	var e error
	a.ID, e = s.insertID(ctx, `INSERT INTO agents (name,email,password,is_super_admin,status,created_at,updated_at) VALUES ($1,$2,$3,$4,$5,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`, a.Name, a.Email, a.Password, a.IsSuperAdmin, a.Status)
	if e != nil {
		if isDup(e) {
			return ErrConflict
		}
		return fmt.Errorf("create agent: %w", e)
	}
	return nil
}
func scanAgent(row interface{ Scan(...any) error }) (*domain.Agent, error) {
	var a domain.Agent
	e := row.Scan(&a.ID, &a.Name, &a.Email, &a.Password, &a.IsSuperAdmin, &a.MattermostUserID, &a.MattermostToken, &a.Status, &a.CreatedAt, &a.UpdatedAt)
	if errors.Is(e, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if e != nil {
		return nil, e
	}
	return &a, nil
}

const agentCols = `id,name,email,password,is_super_admin,mattermost_user_id,mattermost_token,status,created_at,updated_at`

func (s *SQL) ByEmail(ctx context.Context, email string) (*domain.Agent, error) {
	a, e := scanAgent(s.db.QueryRowContext(ctx, `SELECT `+agentCols+` FROM agents WHERE email=$1`, email))
	if e != nil {
		return nil, e
	}
	a.Tags, _ = s.agentTags(ctx, a.ID)
	return a, nil
}
func (s *SQL) FirstActive(ctx context.Context) (*domain.Agent, error) {
	return scanAgent(s.db.QueryRowContext(ctx, `SELECT `+agentCols+` FROM agents WHERE status='active' ORDER BY id LIMIT 1`))
}
func (s *SQL) ListAgents(ctx context.Context) ([]domain.Agent, error) {
	rows, e := s.db.QueryContext(ctx, `SELECT `+agentCols+` FROM agents ORDER BY id`)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []domain.Agent
	for rows.Next() {
		a, e := scanAgent(rows)
		if e != nil {
			return nil, e
		}
		a.Tags, _ = s.agentTags(ctx, a.ID)
		out = append(out, *a)
	}
	return out, rows.Err()
}
func (s *SQL) agentTags(ctx context.Context, id int64) ([]domain.Tag, error) {
	return s.tagsQuery(ctx, `SELECT t.id,t.name,t.description,t.color,t.created_at,t.updated_at FROM tags t JOIN agent_tag at ON at.tag_id=t.id WHERE at.agent_id=$1`, id)
}
func (s *SQL) DeleteAllAgents(ctx context.Context) error {
	_, e := s.db.ExecContext(ctx, `DELETE FROM agents`)
	return e
}
func (s *SQL) SetMattermostUserID(ctx context.Context, id int64, mmid string) error {
	_, e := s.db.ExecContext(ctx, `UPDATE agents SET mattermost_user_id=$1,updated_at=CURRENT_TIMESTAMP WHERE id=$2`, mmid, id)
	return e
}
func (s *SQL) AttachTag(ctx context.Context, agentID, tagID int64) error {
	_, e := s.db.ExecContext(ctx, `INSERT INTO agent_tag (agent_id,tag_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, agentID, tagID)
	return e
}
func (s *SQL) ActiveWithTags(ctx context.Context, names []string) ([]domain.Agent, error) {
	if len(names) == 0 {
		return nil, nil
	}
	q, args := in(names)
	rows, e := s.db.QueryContext(ctx, `SELECT DISTINCT `+agentCols+` FROM agents a JOIN agent_tag at ON at.agent_id=a.id JOIN tags t ON t.id=at.tag_id WHERE a.status='active' AND a.mattermost_user_id IS NOT NULL AND t.name IN (`+q+`)`, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []domain.Agent
	for rows.Next() {
		a, e := scanAgent(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}
func (s *SQL) ActiveWithoutTags(ctx context.Context, names []string) (int, error) {
	q, args := in(names)
	var n int
	e := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM agents a WHERE a.status='active' AND NOT EXISTS (SELECT 1 FROM agent_tag at JOIN tags t ON t.id=at.tag_id WHERE at.agent_id=a.id AND t.name IN (`+q+`))`, args...).Scan(&n)
	return n, e
}
func (s *SQL) ActiveCount(ctx context.Context) (int, error) {
	var n int
	e := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM agents WHERE status='active'`).Scan(&n)
	return n, e
}
func (s *SQL) FindOrCreate(ctx context.Context, name, description, color string) (*domain.Tag, error) {
	var tag domain.Tag
	err := s.db.QueryRowContext(ctx, `INSERT INTO tags (name,description,color,created_at,updated_at) VALUES ($1,$2,$3,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP) ON CONFLICT (name) DO UPDATE SET name=EXCLUDED.name RETURNING id,name,description,color,created_at,updated_at`, name, description, color).
		Scan(&tag.ID, &tag.Name, &tag.Description, &tag.Color, &tag.CreatedAt, &tag.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &tag, nil
}
func (s *SQL) tagsQuery(ctx context.Context, q string, args ...any) ([]domain.Tag, error) {
	rows, e := s.db.QueryContext(ctx, q, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []domain.Tag
	for rows.Next() {
		var t domain.Tag
		if e := rows.Scan(&t.ID, &t.Name, &t.Description, &t.Color, &t.CreatedAt, &t.UpdatedAt); e != nil {
			return nil, e
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
func (s *SQL) tagsQueryOne(ctx context.Context, q string, args ...any) (*domain.Tag, error) {
	var t domain.Tag
	e := s.db.QueryRowContext(ctx, q, args...).Scan(&t.ID, &t.Name, &t.Description, &t.Color, &t.CreatedAt, &t.UpdatedAt)
	if errors.Is(e, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &t, e
}
func in(values []string) (string, []any) {
	p := make([]string, len(values))
	a := make([]any, len(values))
	for i, v := range values {
		p[i] = fmt.Sprintf("$%d", i+1)
		a[i] = v
	}
	return strings.Join(p, ","), a
}
func (s *SQL) ByIDs(ctx context.Context, ids []int64) ([]domain.Tag, error) {
	if len(ids) == 0 {
		return []domain.Tag{}, nil
	}
	p := make([]string, len(ids))
	a := make([]any, len(ids))
	for i, id := range ids {
		p[i] = fmt.Sprintf("$%d", i+1)
		a[i] = id
	}
	return s.tagsQuery(ctx, `SELECT id,name,description,color,created_at,updated_at FROM tags WHERE id IN (`+strings.Join(p, ",")+`)`, a...)
}
func (s *SQL) ByNames(ctx context.Context, names []string) ([]domain.Tag, error) {
	q, a := in(names)
	return s.tagsQuery(ctx, `SELECT id,name,description,color,created_at,updated_at FROM tags WHERE name IN (`+q+`)`, a...)
}
func (s *SQL) CreateTeam(ctx context.Context, t *domain.MattermostTeam) error {
	var e error
	t.ID, e = s.insertID(ctx, `INSERT INTO mattermost_teams (name,mattermost_name,display_name,mattermost_team_id,description,agent_id,type,is_active,created_at,updated_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`, t.Name, t.MattermostName, t.DisplayName, t.MattermostTeamID, t.Description, t.AgentID, t.Type, t.IsActive)
	if e != nil {
		if isDup(e) {
			return ErrConflict
		}
		return e
	}
	return nil
}
func scanTeam(row interface{ Scan(...any) error }) (*domain.MattermostTeam, error) {
	var t domain.MattermostTeam
	e := row.Scan(&t.ID, &t.Name, &t.MattermostName, &t.DisplayName, &t.MattermostTeamID, &t.Description, &t.AgentID, &t.Type, &t.IsActive, &t.InviteLink, &t.InviteToken, &t.PanelEmail, &t.AccountID, &t.DefaultLocale, &t.CreatedAt, &t.UpdatedAt)
	if errors.Is(e, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &t, e
}

const teamCols = `id,name,mattermost_name,display_name,mattermost_team_id,description,agent_id,type,is_active,invite_link,invite_token,panel_email,account_id,default_locale,created_at,updated_at`

func (s *SQL) ByName(ctx context.Context, n string) (*domain.MattermostTeam, error) {
	return scanTeam(s.db.QueryRowContext(ctx, `SELECT `+teamCols+` FROM mattermost_teams WHERE name=$1`, n))
}
func (s *SQL) ByID(ctx context.Context, id int64) (*domain.MattermostTeam, error) {
	team, err := scanTeam(s.db.QueryRowContext(ctx, `SELECT `+teamCols+` FROM mattermost_teams WHERE id=$1`, id))
	if err != nil {
		return nil, err
	}
	team.Products, _ = s.productsForTeam(ctx, id)
	return team, nil
}
func (s *SQL) ListTeams(ctx context.Context) ([]domain.MattermostTeam, error) {
	rows, e := s.db.QueryContext(ctx, `SELECT `+teamCols+` FROM mattermost_teams ORDER BY id`)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []domain.MattermostTeam
	for rows.Next() {
		t, e := scanTeam(rows)
		if e != nil {
			return nil, e
		}
		t.Tags, _ = s.tagsQuery(ctx, `SELECT t.id,t.name,t.description,t.color,t.created_at,t.updated_at FROM tags t JOIN mattermost_team_tag mt ON mt.tag_id=t.id WHERE mt.mattermost_team_id=$1`, t.ID)
		t.Products, _ = s.productsForTeam(ctx, t.ID)
		out = append(out, *t)
	}
	return out, rows.Err()
}
func (s *SQL) DeleteAllTeams(ctx context.Context) error {
	_, e := s.db.ExecContext(ctx, `DELETE FROM mattermost_teams`)
	return e
}
func (s *SQL) SetTags(ctx context.Context, id int64, tagIDs []int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = lockTeam(ctx, tx, id); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM mattermost_team_tag WHERE mattermost_team_id=$1`, id); err != nil {
		return err
	}
	seen := map[int64]struct{}{}
	for _, tagID := range tagIDs {
		if tagID < 1 {
			continue
		}
		if _, exists := seen[tagID]; exists {
			continue
		}
		seen[tagID] = struct{}{}
		if _, err = tx.ExecContext(ctx, `INSERT INTO mattermost_team_tag (mattermost_team_id,tag_id) VALUES ($1,$2)`, id, tagID); err != nil {
			return err
		}
	}
	return tx.Commit()
}
func (s *SQL) productsForTeam(ctx context.Context, teamID int64) ([]domain.Product, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT p.id,p.name,p.description,p.is_active,p.created_at,p.updated_at FROM products p JOIN mattermost_team_product mtp ON mtp.product_id=p.id WHERE mtp.mattermost_team_id=$1 ORDER BY p.sort_order,p.name`, teamID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	products := []domain.Product{}
	for rows.Next() {
		var product domain.Product
		if err := rows.Scan(&product.ID, &product.Name, &product.Description, &product.IsActive, &product.CreatedAt, &product.UpdatedAt); err != nil {
			return nil, err
		}
		products = append(products, product)
	}
	return products, rows.Err()
}
func (s *SQL) SetProducts(ctx context.Context, id int64, productIDs []int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = lockTeam(ctx, tx, id); err != nil {
		return err
	}
	productIDs = uniquePositiveIDs(productIDs)
	if len(productIDs) > 0 {
		placeholders := make([]string, len(productIDs))
		args := make([]any, len(productIDs))
		for index, productID := range productIDs {
			placeholders[index] = fmt.Sprintf("$%d", index+1)
			args[index] = productID
		}
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM products WHERE is_active=TRUE AND id IN (`+strings.Join(placeholders, ",")+`)`, args...).Scan(&count); err != nil {
			return err
		}
		if count != len(productIDs) {
			return fmt.Errorf("one or more products are unavailable")
		}
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM mattermost_team_product WHERE mattermost_team_id=$1`, id); err != nil {
		return err
	}
	for _, productID := range productIDs {
		if _, err = tx.ExecContext(ctx, `INSERT INTO mattermost_team_product(mattermost_team_id,product_id) VALUES($1,$2)`, id, productID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func lockTeam(ctx context.Context, tx *sql.Tx, id int64) error {
	var locked int64
	err := tx.QueryRowContext(ctx, `SELECT id FROM mattermost_teams WHERE id=$1 FOR UPDATE`, id).Scan(&locked)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func uniquePositiveIDs(values []int64) []int64 {
	seen := make(map[int64]struct{}, len(values))
	out := make([]int64, 0, len(values))
	for _, value := range values {
		if value < 1 {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func (s *SQL) SetInvite(ctx context.Context, id int64, link, token string) error {
	_, e := s.db.ExecContext(ctx, `UPDATE mattermost_teams SET invite_link=$1,invite_token=$2,updated_at=CURRENT_TIMESTAMP WHERE id=$3`, link, token, id)
	return e
}
func (s *SQL) CreatePermission(ctx context.Context, p *domain.Permission) error {
	var e error
	p.ID, e = s.insertID(ctx, `INSERT INTO permissions (name,slug,description,created_at,updated_at) VALUES ($1,$2,$3,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`, p.Name, p.Slug, p.Description)
	return e
}
func (s *SQL) CreateCustomer(ctx context.Context, c *domain.Customer) error {
	var e error
	c.ID, e = s.insertID(ctx, `INSERT INTO customers (name,email,phone,created_at,updated_at) VALUES ($1,$2,$3,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`, c.Name, c.Email, c.Phone)
	return e
}
func (s *SQL) CreateProduct(ctx context.Context, p *domain.Product) error {
	var e error
	p.ID, e = s.insertID(ctx, `INSERT INTO products (name,description,is_active,created_at,updated_at) VALUES ($1,$2,$3,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`, p.Name, p.Description, p.IsActive)
	return e
}
func (s *SQL) CreateConfig(ctx context.Context, c *domain.MattermostConfig) error {
	settings, e := json.Marshal(c.DefaultSettings)
	if e != nil {
		return e
	}
	c.ID, e = s.insertID(ctx, `INSERT INTO mattermost_configs (server_url,public_url,api_token,default_settings,is_active,created_at,updated_at) VALUES ($1,$2,$3,$4,$5,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`, c.ServerURL, c.PublicURL, c.APIToken, settings, c.IsActive)
	return e
}
func (s *SQL) CreateChannel(ctx context.Context, c *domain.MattermostChannel) error {
	var e error
	c.ID, e = s.insertID(ctx, `INSERT INTO mattermost_channels (name,display_name,mattermost_channel_id,mattermost_team_id,agent_id,purpose,visibility,is_active,created_at,updated_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`, c.Name, c.DisplayName, c.MattermostChannelID, c.MattermostTeamID, c.AgentID, c.Purpose, c.Visibility, c.IsActive)
	return e
}

var _ = time.Now
