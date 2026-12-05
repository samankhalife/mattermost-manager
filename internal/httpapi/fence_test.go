package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestSideEffectFenceRejectsWrites(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	fixture := newJWTTestFixture(t, db, mock)
	fixture.expectRequest(mock)
	r := httptest.NewRequest(http.MethodPost, "/api/agents/", nil)
	fixture.authorize(r)
	w := httptest.NewRecorder()
	NewHandler(Dependencies{DB: db, Auth: fixture.service, SideEffectFence: true}).ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("status=%d", w.Code)
	}
}
