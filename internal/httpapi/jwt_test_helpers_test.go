package httpapi

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"net/http"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/samankhalife/mattermost-manager/internal/auth"
	"golang.org/x/crypto/bcrypt"
)

type jwtTestFixture struct {
	service *auth.Service
	token   string
}

func newJWTTestFixture(t *testing.T, db *sql.DB, mock sqlmock.Sqlmock, permissions ...string) jwtTestFixture {
	t.Helper()
	mock.MatchExpectationsInOrder(false)
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	service, err := auth.NewService(db, auth.Config{
		Issuer: "test", Audience: "test-api", ActiveKID: "test", PrivateKey: privateKey,
		PublicKeys: map[string]ed25519.PublicKey{"test": publicKey}, AccessTTL: time.Minute,
		RefreshTTL: time.Hour, ClockSkew: time.Second, WSTicketTTL: time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte("password"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery("SELECT id,name,email,password,is_super_admin,status,auth_version FROM agents").
		WithArgs("agent@example.test").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "email", "password", "is_super_admin", "status", "auth_version"}).AddRow(1, "Agent", "agent@example.test", string(hash), false, "active", 1))
	expectJWTPermissions(mock, permissions)
	mock.ExpectExec("INSERT INTO auth_refresh_sessions").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec("INSERT INTO auth_refresh_tokens").WillReturnResult(sqlmock.NewResult(1, 1))
	tokens, _, err := service.Login(context.Background(), "agent@example.test", "password", "test", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	return jwtTestFixture{service: service, token: tokens.AccessToken}
}

func (f jwtTestFixture) expectRequest(mock sqlmock.Sqlmock, permissions ...string) {
	mock.ExpectQuery("SELECT EXISTS\\(SELECT 1 FROM auth_revoked_access_tokens").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	mock.ExpectQuery("SELECT id,name,email,is_super_admin,status,auth_version FROM agents WHERE id=\\$1").WithArgs(int64(1)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "email", "is_super_admin", "status", "auth_version"}).AddRow(1, "Agent", "agent@example.test", false, "active", 1))
	mock.ExpectQuery("SELECT EXISTS\\(SELECT 1 FROM auth_refresh_sessions").WithArgs(sqlmock.AnyArg(), int64(1), int64(1)).
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	expectJWTPermissions(mock, permissions)
}

func expectJWTPermissions(mock sqlmock.Sqlmock, permissions []string) {
	rows := sqlmock.NewRows([]string{"slug"})
	for _, permission := range permissions {
		rows.AddRow(permission)
	}
	mock.ExpectQuery("SELECT slug FROM permissions").WithArgs(int64(1), int64(1)).WillReturnRows(rows)
}

func (f jwtTestFixture) authorize(request *http.Request) {
	request.Header.Set("Authorization", "Bearer "+f.token)
}
