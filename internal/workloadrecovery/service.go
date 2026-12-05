package workloadrecovery

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

type Source string

const (
	ProcessorEvent Source = "processor_event"
	WorkerJob      Source = "worker_job"
)

type Safety string

const (
	Safe        Safety = "safe"
	Guarded     Safety = "guarded"
	Unsupported Safety = "unsupported"
)

type Action string

const (
	Retry        Action = "retry"
	RunNow       Action = "run_now"
	RecoverLease Action = "recover_lease"
	Discard      Action = "discard"
)

type Policy struct {
	Safety      Safety `json:"safety"`
	Retryable   bool   `json:"retryable"`
	Discardable bool   `json:"discardable"`
}
type Capabilities struct {
	Retry        bool `json:"retry"`
	RunNow       bool `json:"run_now"`
	RecoverLease bool `json:"recover_lease"`
	Discard      bool `json:"discard"`
}
type Item struct {
	ID             int64        `json:"id"`
	Source         Source       `json:"source"`
	Type           string       `json:"type"`
	Status         string       `json:"status"`
	Attempts       int          `json:"attempts"`
	MaxAttempts    int          `json:"max_attempts"`
	RecoveryCount  int          `json:"recovery_count"`
	AvailableAt    time.Time    `json:"available_at"`
	LeaseExpiresAt *time.Time   `json:"lease_expires_at,omitempty"`
	FailedAt       *time.Time   `json:"failed_at,omitempty"`
	CompletedAt    *time.Time   `json:"completed_at,omitempty"`
	CreatedAt      *time.Time   `json:"created_at,omitempty"`
	UpdatedAt      *time.Time   `json:"updated_at,omitempty"`
	LastError      string       `json:"last_error,omitempty"`
	IdempotencyKey string       `json:"idempotency_key,omitempty"`
	PayloadSummary string       `json:"payload_summary,omitempty"`
	Policy         Policy       `json:"policy"`
	Capabilities   Capabilities `json:"capabilities"`
}
type Audit struct {
	ID             int64     `json:"id"`
	RequestID      string    `json:"request_id"`
	ActorID        int64     `json:"actor_agent_id"`
	ActorName      string    `json:"actor_name,omitempty"`
	Action         string    `json:"action"`
	Outcome        string    `json:"outcome"`
	Reason         string    `json:"reason"`
	BeforeStatus   string    `json:"before_status"`
	AfterStatus    *string   `json:"after_status,omitempty"`
	BeforeAttempts int       `json:"before_attempts"`
	AfterAttempts  *int      `json:"after_attempts,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}
type Detail struct {
	Item    Item    `json:"item"`
	History []Audit `json:"history"`
}
type ListInput struct {
	Source        Source
	Status, Type  string
	Page, PerPage int
}
type ListResult struct {
	Data                 []Item `json:"data"`
	Total, Page, PerPage int
}
type RecoveryActivity struct {
	ID           int64     `json:"id"`
	Source       Source    `json:"source"`
	WorkloadID   int64     `json:"workload_id"`
	WorkloadType string    `json:"workload_type"`
	Action       string    `json:"action"`
	Outcome      string    `json:"outcome"`
	ActorName    string    `json:"actor_name,omitempty"`
	Reason       string    `json:"reason"`
	BeforeStatus string    `json:"before_status"`
	AfterStatus  *string   `json:"after_status,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}
type RecoveryListResult struct {
	Data                 []RecoveryActivity `json:"data"`
	Total, Page, PerPage int
}
type ActionInput struct {
	Action            Action `json:"action"`
	Reason            string `json:"reason"`
	ConfirmSideEffect bool   `json:"confirm_side_effect"`
	RequestID         string `json:"request_id"`
}
type ActionResult struct {
	ID      int64  `json:"id"`
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
}
type BulkInput struct {
	Source            Source  `json:"source"`
	IDs               []int64 `json:"ids"`
	Action            Action  `json:"action"`
	Reason            string  `json:"reason"`
	ConfirmSideEffect bool    `json:"confirm_side_effect"`
	RequestID         string  `json:"request_id"`
}
type BulkResult struct {
	Requested, Succeeded, Failed int            `json:"requested"`
	Results                      []ActionResult `json:"results"`
}

var ErrConflict = errors.New("workload state changed")
var ErrForbidden = errors.New("workload action is not permitted")

type Service struct {
	DB  *sql.DB
	Now func() time.Time
}

func New(db *sql.DB) (*Service, error) {
	if db == nil {
		return nil, errors.New("workload recovery database is required")
	}
	return &Service{DB: db, Now: time.Now}, nil
}

func policy(source Source, typ string) Policy {
	if source == ProcessorEvent {
		switch typ {
		case "posted", "post_edited", "post_deleted":
			return Policy{Safety: Safe, Retryable: true, Discardable: true}
		}
	} else {
		switch typ {
		case "analytics_refresh_facts", "analytics_rebuild_daily", "analytics_rebuild_range", "sync_notifications":
			return Policy{Safety: Safe, Retryable: true, Discardable: true}
		case "broadcast_team", "survey_deliver", "survey_close_confirmation":
			return Policy{Safety: Guarded, Retryable: true, Discardable: true}
		}
	}
	return Policy{Safety: Unsupported, Discardable: true}
}

func (s *Service) List(ctx context.Context, in ListInput) (ListResult, error) {
	if !validSource(in.Source) {
		return ListResult{}, errors.New("invalid workload source")
	}
	if in.Page < 1 {
		in.Page = 1
	}
	if in.PerPage < 1 {
		in.PerPage = 25
	}
	if in.PerPage > 100 {
		in.PerPage = 100
	}
	table, typeCol, attemptCol, leaseCol, failedCol, completedCol := sourceColumns(in.Source)
	where := "TRUE"
	args := []any{}
	add := func(clause string, v any) { args = append(args, v); where += " AND " + fmt.Sprintf(clause, len(args)) }
	if in.Status != "" {
		switch in.Status {
		case "pending", "leased", "succeeded", "failed", "discarded":
			add("status=$%d", in.Status)
		case "expired_lease":
			where += " AND status='leased' AND " + leaseCol + "<=CURRENT_TIMESTAMP"
		default:
			return ListResult{}, errors.New("invalid workload status filter")
		}
	}
	if in.Type != "" {
		add(typeCol+"=$%d", in.Type)
	}
	var total int
	if err := s.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table+" WHERE "+where, args...).Scan(&total); err != nil {
		return ListResult{}, err
	}
	args = append(args, in.PerPage, (in.Page-1)*in.PerPage)
	q := fmt.Sprintf("SELECT id,%s,status,%s,max_attempts,available_at,%s,%s,%s,created_at,updated_at,COALESCE(last_error,''),idempotency_key,recovery_count FROM %s WHERE %s ORDER BY COALESCE(%s,updated_at) DESC,id DESC LIMIT $%d OFFSET $%d", typeCol, attemptCol, leaseCol, failedCol, completedCol, table, where, failedCol, len(args)-1, len(args))
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return ListResult{}, err
	}
	defer rows.Close()
	out := ListResult{Page: in.Page, PerPage: in.PerPage, Total: total}
	for rows.Next() {
		var item Item
		var lease, failed, completed sql.NullTime
		if err := rows.Scan(&item.ID, &item.Type, &item.Status, &item.Attempts, &item.MaxAttempts, &item.AvailableAt, &lease, &failed, &completed, &item.CreatedAt, &item.UpdatedAt, &item.LastError, &item.IdempotencyKey, &item.RecoveryCount); err != nil {
			return out, err
		}
		item.Source = in.Source
		item.IdempotencyKey = abbreviateKey(item.IdempotencyKey)
		setTimes(&item, lease, failed, completed)
		enrich(&item, s.now())
		out.Data = append(out.Data, item)
	}
	return out, rows.Err()
}

func (s *Service) ListRecoveries(ctx context.Context, source Source, page, perPage int) (RecoveryListResult, error) {
	if !validSource(source) {
		return RecoveryListResult{}, errors.New("invalid workload source")
	}
	if page < 1 {
		page = 1
	}
	if perPage < 1 {
		perPage = 25
	}
	if perPage > 100 {
		perPage = 100
	}
	var total int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM workload_recovery_audit WHERE source=$1`, source).Scan(&total); err != nil {
		return RecoveryListResult{}, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT w.id,w.source,w.workload_id,w.workload_type,w.action,w.outcome,COALESCE(a.name,''),w.reason,w.before_status,w.after_status,w.created_at FROM workload_recovery_audit w LEFT JOIN agents a ON a.id=w.actor_agent_id WHERE w.source=$1 ORDER BY w.created_at DESC,w.id DESC LIMIT $2 OFFSET $3`, source, perPage, (page-1)*perPage)
	if err != nil {
		return RecoveryListResult{}, err
	}
	defer rows.Close()
	out := RecoveryListResult{Total: total, Page: page, PerPage: perPage}
	for rows.Next() {
		var item RecoveryActivity
		var after sql.NullString
		if err := rows.Scan(&item.ID, &item.Source, &item.WorkloadID, &item.WorkloadType, &item.Action, &item.Outcome, &item.ActorName, &item.Reason, &item.BeforeStatus, &after, &item.CreatedAt); err != nil {
			return out, err
		}
		if after.Valid {
			item.AfterStatus = &after.String
		}
		out.Data = append(out.Data, item)
	}
	return out, rows.Err()
}

func (s *Service) Get(ctx context.Context, source Source, id int64, includePayload bool) (Detail, error) {
	if !validSource(source) || id < 1 {
		return Detail{}, errors.New("invalid workload")
	}
	table, typeCol, attemptCol, leaseCol, failedCol, completedCol := sourceColumns(source)
	payloadCol := "payload"
	if source == ProcessorEvent {
		payloadCol = "raw_event"
	}
	q := fmt.Sprintf("SELECT id,%s,status,%s,max_attempts,available_at,%s,%s,%s,created_at,updated_at,COALESCE(last_error,''),idempotency_key,recovery_count,%s FROM %s WHERE id=$1", typeCol, attemptCol, leaseCol, failedCol, completedCol, payloadCol, table)
	var item Item
	var lease, failed, completed sql.NullTime
	var payload []byte
	err := s.DB.QueryRowContext(ctx, q, id).Scan(&item.ID, &item.Type, &item.Status, &item.Attempts, &item.MaxAttempts, &item.AvailableAt, &lease, &failed, &completed, &item.CreatedAt, &item.UpdatedAt, &item.LastError, &item.IdempotencyKey, &item.RecoveryCount, &payload)
	if err != nil {
		return Detail{}, err
	}
	item.Source = source
	setTimes(&item, lease, failed, completed)
	enrich(&item, s.now())
	if includePayload {
		item.PayloadSummary = redact(payload)
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT a.id,a.request_id,a.actor_agent_id,COALESCE(g.name,''),a.action,a.outcome,a.reason,a.before_status,a.after_status,a.before_attempts,a.after_attempts,a.created_at FROM workload_recovery_audit a LEFT JOIN agents g ON g.id=a.actor_agent_id WHERE a.source=$1 AND a.workload_id=$2 ORDER BY a.created_at DESC,a.id DESC LIMIT 100`, source, id)
	if err != nil {
		return Detail{}, err
	}
	defer rows.Close()
	detail := Detail{Item: item}
	for rows.Next() {
		var a Audit
		var after sql.NullString
		var afterAttempts sql.NullInt64
		if err := rows.Scan(&a.ID, &a.RequestID, &a.ActorID, &a.ActorName, &a.Action, &a.Outcome, &a.Reason, &a.BeforeStatus, &after, &a.BeforeAttempts, &afterAttempts, &a.CreatedAt); err != nil {
			return detail, err
		}
		if after.Valid {
			a.AfterStatus = &after.String
		}
		if afterAttempts.Valid {
			v := int(afterAttempts.Int64)
			a.AfterAttempts = &v
		}
		detail.History = append(detail.History, a)
	}
	return detail, rows.Err()
}

func (s *Service) Apply(ctx context.Context, actor int64, source Source, id int64, in ActionInput) (ActionResult, error) {
	if actor < 1 || !validSource(source) || id < 1 || !validAction(in.Action) {
		return ActionResult{}, errors.New("invalid recovery action")
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if in.Reason == "" {
		return ActionResult{}, errors.New("recovery reason is required")
	}
	if in.RequestID == "" {
		in.RequestID = fmt.Sprintf("manual:%d:%d", actor, s.now().UnixNano())
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return ActionResult{}, err
	}
	defer tx.Rollback()
	table, typeCol, attemptCol, leaseCol, _, _ := sourceColumns(source)
	q := fmt.Sprintf("SELECT %s,status,%s,max_attempts,%s,COALESCE(last_error,'') FROM %s WHERE id=$1 FOR UPDATE", typeCol, attemptCol, leaseCol, table)
	var typ, status, lastErr string
	var attempts, maxAttempts int
	var lease sql.NullTime
	if err = tx.QueryRowContext(ctx, q, id).Scan(&typ, &status, &attempts, &maxAttempts, &lease, &lastErr); err != nil {
		return ActionResult{}, err
	}
	p := policy(source, typ)
	before := status
	allowed, newStatus, newAttempts := false, status, attempts
	set := []string{}
	switch in.Action {
	case Retry:
		allowed = status == "failed" && p.Retryable && (p.Safety != Guarded || in.ConfirmSideEffect)
		newStatus = "pending"
		newAttempts = attempts
		set = []string{"status='pending'", "available_at=CURRENT_TIMESTAMP", "last_error=NULL", "recovery_count=recovery_count+1", "last_retried_at=CURRENT_TIMESTAMP", "last_retried_by_agent_id=$3"}
		if source == ProcessorEvent {
			set = append(set, "succeeded_at=NULL", "failed_at=NULL", "lease_owner=NULL", "lease_token=NULL", "leased_at=NULL", "lease_expires_at=NULL", "max_attempts=GREATEST(max_attempts,attempt_count+1)")
		} else {
			set = append(set, "completed_at=NULL", "leased_until=NULL", "lease_token=NULL", "max_attempts=GREATEST(max_attempts,attempts+1)")
		}
	case RunNow:
		allowed = status == "pending"
		newStatus = "pending"
		set = []string{"available_at=CURRENT_TIMESTAMP", "recovery_count=recovery_count+1", "last_retried_at=CURRENT_TIMESTAMP", "last_retried_by_agent_id=$3", "discard_reason=NULLIF($4,'')"}
	case RecoverLease:
		allowed = status == "leased" && lease.Valid && !lease.Time.After(s.now())
		newStatus = "pending"
		set = []string{"status='pending'", "available_at=CURRENT_TIMESTAMP", "last_error=NULL", "recovery_count=recovery_count+1", "last_retried_at=CURRENT_TIMESTAMP", "last_retried_by_agent_id=$3"}
		if source == ProcessorEvent {
			set = append(set, "succeeded_at=NULL", "failed_at=NULL", "lease_owner=NULL", "lease_token=NULL", "leased_at=NULL", "lease_expires_at=NULL", "max_attempts=GREATEST(max_attempts,attempt_count+1)")
		} else {
			set = append(set, "completed_at=NULL", "leased_until=NULL", "lease_token=NULL", "max_attempts=GREATEST(max_attempts,attempts+1)")
		}
	case Discard:
		allowed = (status == "pending" || status == "failed") && p.Discardable
		newStatus = "discarded"
		set = []string{"status='discarded'", "discarded_at=CURRENT_TIMESTAMP", "discarded_by_agent_id=$3", "discard_reason=$4", "last_error=NULL"}
		if source == ProcessorEvent {
			set = append(set, "failed_at=NULL")
		} else {
			set = append(set, "completed_at=CURRENT_TIMESTAMP")
		}
	}
	if !allowed {
		if err = audit(ctx, tx, in.RequestID, actor, source, id, typ, string(in.Action), "rejected", in.Reason, before, nil, attempts, nil, lastErr); err != nil {
			return ActionResult{}, err
		}
		if err = tx.Commit(); err != nil {
			return ActionResult{}, err
		}
		return ActionResult{ID: id, Status: "rejected", Message: "action is not permitted for current state or policy"}, ErrForbidden
	}
	update := fmt.Sprintf("UPDATE %s SET %s,updated_at=CURRENT_TIMESTAMP WHERE id=$1 AND status=$2", table, strings.Join(set, ","))
	updateArgs := []any{id, before, actor}
	if strings.Contains(update, "$4") {
		updateArgs = append(updateArgs, in.Reason)
	}
	res, err := tx.ExecContext(ctx, update, updateArgs...)
	if err != nil {
		return ActionResult{}, err
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return ActionResult{}, ErrConflict
	}
	afterAttempts := newAttempts
	if err = audit(ctx, tx, in.RequestID, actor, source, id, typ, string(in.Action), "succeeded", in.Reason, before, &newStatus, attempts, &afterAttempts, lastErr); err != nil {
		return ActionResult{}, err
	}
	if err = tx.Commit(); err != nil {
		return ActionResult{}, err
	}
	return ActionResult{ID: id, Status: string(in.Action)}, nil
}

func (s *Service) Bulk(ctx context.Context, actor int64, in BulkInput) (BulkResult, error) {
	if len(in.IDs) < 1 || len(in.IDs) > 100 || !validSource(in.Source) || !validAction(in.Action) {
		return BulkResult{}, errors.New("bulk action requires 1 to 100 ids")
	}
	if strings.TrimSpace(in.RequestID) == "" {
		in.RequestID = fmt.Sprintf("bulk:%d:%d", actor, s.now().UnixNano())
	}
	out := BulkResult{Requested: len(in.IDs)}
	for _, id := range in.IDs {
		r, e := s.Apply(ctx, actor, in.Source, id, ActionInput{Action: in.Action, Reason: in.Reason, ConfirmSideEffect: in.ConfirmSideEffect, RequestID: in.RequestID})
		if e != nil {
			out.Failed++
			if r.ID == 0 {
				r.ID = id
			}
			if r.Status == "" {
				r.Status = "rejected"
			}
			r.Message = e.Error()
		} else {
			out.Succeeded++
		}
		out.Results = append(out.Results, r)
	}
	return out, nil
}

func audit(ctx context.Context, tx *sql.Tx, request string, actor int64, source Source, id int64, typ, action, outcome, reason, before string, after *string, beforeAttempts int, afterAttempts *int, lastErr string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO workload_recovery_audit(request_id,actor_agent_id,source,workload_id,workload_type,action,outcome,reason,before_status,after_status,before_attempts,after_attempts,sanitized_error) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,NULLIF($13,''))`, request, actor, source, id, typ, action, outcome, reason, before, after, beforeAttempts, afterAttempts, sanitize(lastErr))
	return err
}
func sourceColumns(s Source) (string, string, string, string, string, string) {
	if s == ProcessorEvent {
		return "mattermost_events", "event_type", "attempt_count", "lease_expires_at", "failed_at", "succeeded_at"
	}
	return "go_outbox_jobs", "job_type", "attempts", "leased_until", "completed_at", "completed_at"
}
func validSource(s Source) bool { return s == ProcessorEvent || s == WorkerJob }
func validAction(a Action) bool {
	return a == Retry || a == RunNow || a == RecoverLease || a == Discard
}
func abbreviateKey(value string) string {
	if len(value) <= 16 {
		return value
	}
	return value[:8] + "…" + value[len(value)-6:]
}
func setTimes(i *Item, l, f, c sql.NullTime) {
	if l.Valid {
		i.LeaseExpiresAt = &l.Time
	}
	if f.Valid {
		i.FailedAt = &f.Time
	}
	if c.Valid {
		i.CompletedAt = &c.Time
	}
}
func enrich(i *Item, now time.Time) {
	i.LastError = sanitize(i.LastError)
	i.Policy = policy(i.Source, i.Type)
	i.Capabilities = Capabilities{Retry: i.Status == "failed" && i.Policy.Retryable, RunNow: i.Status == "pending", RecoverLease: i.Status == "leased" && i.LeaseExpiresAt != nil && !i.LeaseExpiresAt.After(now), Discard: (i.Status == "pending" || i.Status == "failed") && i.Policy.Discardable}
}
func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

var secretPattern = regexp.MustCompile(`(?i)(token|authorization|password|secret)\s*[:=]\s*[^\s,;]+`)

func sanitize(v string) string {
	v = secretPattern.ReplaceAllString(v, "$1=[redacted]")
	if len(v) > 500 {
		v = v[:500]
	}
	return v
}
func redact(payload []byte) string {
	var v any
	if json.Unmarshal(payload, &v) != nil {
		return "Payload unavailable"
	}
	redactValue(v)
	b, _ := json.Marshal(v)
	if len(b) > 2000 {
		b = b[:2000]
	}
	return string(b)
}
func redactValue(v any) {
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			l := strings.ToLower(k)
			if strings.Contains(l, "token") || strings.Contains(l, "password") || strings.Contains(l, "secret") || strings.Contains(l, "authorization") {
				x[k] = "[redacted]"
			} else {
				redactValue(val)
			}
		}
	case []any:
		for _, val := range x {
			redactValue(val)
		}
	}
}
