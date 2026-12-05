package httpapi

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gin-gonic/gin"
	"github.com/samankhalife/mattermost-manager/internal/auth"
	"github.com/samankhalife/mattermost-manager/internal/workloadrecovery"
)

func recoveryRequest(t *testing.T, db *sql.DB, principal auth.Principal, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	h := handler{d: Dependencies{DB: db}}
	engine.Use(func(c *gin.Context) { c.Request = withPrincipal(c.Request, principal); c.Next() })
	engine.GET("/api/v1/system/workloads", h.listWorkloads)
	engine.GET("/api/v1/system/workloads/:source/:id", h.workloadDetail)
	engine.POST("/api/v1/system/workloads/:source/:id/actions", h.workloadAction)
	engine.POST("/api/v1/system/workloads/bulk-actions", h.bulkWorkloadAction)
	req := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(context.Background())
	req.Header.Set("Content-Type", "application/json")
	out := httptest.NewRecorder()
	engine.ServeHTTP(out, req)
	return out
}
func TestRecoveryListRequiresViewPermission(t *testing.T) {
	db, mock, _ := sqlmock.New()
	defer db.Close()
	res := recoveryRequest(t, db, auth.Principal{AgentID: 1, Permissions: map[string]struct{}{}}, http.MethodGet, "/api/v1/system/workloads?source=worker_job", "")
	if res.Code != http.StatusForbidden {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
func TestRecoveryActionRequiresManagePermission(t *testing.T) {
	db, mock, _ := sqlmock.New()
	defer db.Close()
	p := auth.Principal{AgentID: 1, Permissions: map[string]struct{}{"settings.system-health.recovery.view": {}}}
	res := recoveryRequest(t, db, p, http.MethodPost, "/api/v1/system/workloads/worker_job/1/actions", `{"action":"retry","reason":"fixed"}`)
	if res.Code != http.StatusForbidden {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
func TestRecoveryRejectsInvalidActionBeforeTransaction(t *testing.T) {
	db, mock, _ := sqlmock.New()
	defer db.Close()
	p := auth.Principal{AgentID: 1, Permissions: map[string]struct{}{"settings.system-health.recovery.manage": {}}}
	res := recoveryRequest(t, db, p, http.MethodPost, "/api/v1/system/workloads/worker_job/1/actions", `{"action":"delete","reason":"no"}`)
	if res.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
func detailRows(now time.Time) *sqlmock.Rows {
	return sqlmock.NewRows([]string{"id", "type", "status", "attempts", "max", "available", "lease", "failed", "completed", "created", "updated", "error", "key", "recovery", "payload"}).AddRow(1, "analytics_refresh_facts", "failed", 8, 8, now, nil, now, now, now, now, "timeout", "secret-key", 0, `{"token":"secret","ok":1}`)
}
func TestRecoveryDetailOmitsPayloadWithoutPayloadPermission(t *testing.T) {
	db, mock, _ := sqlmock.New()
	defer db.Close()
	now := time.Now().UTC()
	mock.ExpectQuery("SELECT id,job_type,status").WithArgs(int64(1)).WillReturnRows(detailRows(now))
	mock.ExpectQuery("SELECT a.id,a.request_id").WithArgs(workloadrecovery.WorkerJob, int64(1)).WillReturnRows(sqlmock.NewRows([]string{"id", "request", "actor", "name", "action", "outcome", "reason", "before", "after", "before_attempts", "after_attempts", "created"}))
	p := auth.Principal{AgentID: 1, Permissions: map[string]struct{}{"settings.system-health.recovery.view": {}}}
	res := recoveryRequest(t, db, p, http.MethodGet, "/api/v1/system/workloads/worker_job/1", "")
	if res.Code != http.StatusOK || strings.Contains(res.Body.String(), "payload_summary") || strings.Contains(res.Body.String(), `\"token\":\"secret\"`) {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
func TestRecoveryDetailReturnsRedactedPayloadWithPermission(t *testing.T) {
	db, mock, _ := sqlmock.New()
	defer db.Close()
	now := time.Now().UTC()
	mock.ExpectQuery("SELECT id,job_type,status").WithArgs(int64(1)).WillReturnRows(detailRows(now))
	mock.ExpectQuery("SELECT a.id,a.request_id").WithArgs(workloadrecovery.WorkerJob, int64(1)).WillReturnRows(sqlmock.NewRows([]string{"id", "request", "actor", "name", "action", "outcome", "reason", "before", "after", "before_attempts", "after_attempts", "created"}))
	p := auth.Principal{AgentID: 1, Permissions: map[string]struct{}{"settings.system-health.recovery.view": {}, "settings.system-health.recovery.payload": {}}}
	res := recoveryRequest(t, db, p, http.MethodGet, "/api/v1/system/workloads/worker_job/1", "")
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `\"token\":\"[redacted]\"`) || strings.Contains(res.Body.String(), `\"token\":\"secret\"`) {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
