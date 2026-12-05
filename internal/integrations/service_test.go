package integrations

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func testService(t *testing.T) (*Service, sqlmock.Sqlmock, func()) {
	t.Helper()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	encryptor, err := NewEncryptor(bytes.Repeat([]byte{7}, EncryptionKeySize), 2)
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	service, err := New(db, encryptor)
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	return service, mock, func() { db.Close() }
}

func TestServiceCreateReturnsRedactedIntegration(t *testing.T) {
	service, mock, closeDB := testService(t)
	defer closeDB()
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	query := regexp.QuoteMeta(`INSERT INTO external_integrations(name,provider,base_url,public_url,enabled,status,configuration,created_by,updated_by,created_at,updated_at) VALUES($1,$2,$3,NULLIF($4,''),$5,'unknown',$6,$7,$7,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP) RETURNING id,name,provider,base_url,public_url,enabled,status,configuration,created_by,updated_by,created_at,updated_at`)
	mock.ExpectQuery(query).
		WithArgs("Jira", ProviderJiraCloud, "https://jira.example.test", "", true, []byte(`{"project_allowlist":["OPS"]}`), int64(9)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "provider", "base_url", "public_url", "enabled", "status", "configuration", "created_by", "updated_by", "created_at", "updated_at"}).AddRow(12, "Jira", ProviderJiraCloud, "https://jira.example.test", nil, true, StatusUnknown, []byte(`{"project_allowlist":["OPS"]}`), 9, 9, now, now))
	value, err := service.Create(context.Background(), CreateInput{Name: "Jira", Provider: ProviderJiraCloud, BaseURL: "https://jira.example.test", Enabled: true, Configuration: json.RawMessage(`{"project_allowlist":["OPS"]}`), ActorID: 9})
	if err != nil {
		t.Fatal(err)
	}
	if value.ID != 12 || value.Provider != ProviderJiraCloud || len(value.Credentials) != 0 {
		t.Fatalf("unexpected integration: %+v", value)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestServiceSetAndReadCredential(t *testing.T) {
	service, mock, closeDB := testService(t)
	defer closeDB()
	rotated := time.Date(2026, 11, 6, 11, 0, 0, 0, time.UTC)
	mock.ExpectQuery(regexp.QuoteMeta(`INSERT INTO integration_credentials(integration_id,credential_type,ciphertext,nonce,key_version,credential_hint,rotated_at,updated_by) VALUES($1,$2,$3,$4,$5,$6,CURRENT_TIMESTAMP,$7) ON CONFLICT(integration_id,credential_type) DO UPDATE SET ciphertext=EXCLUDED.ciphertext,nonce=EXCLUDED.nonce,key_version=EXCLUDED.key_version,credential_hint=EXCLUDED.credential_hint,rotated_at=CURRENT_TIMESTAMP,updated_by=EXCLUDED.updated_by RETURNING rotated_at`)).
		WithArgs(int64(4), CredentialJiraAPIToken, sqlmock.AnyArg(), sqlmock.AnyArg(), 2, "••••alue", int64(8)).
		WillReturnRows(sqlmock.NewRows([]string{"rotated_at"}).AddRow(rotated))
	dto, err := service.SetCredential(context.Background(), 4, 8, ProviderJiraCloud, CredentialJiraAPIToken, "top-secret-value")
	if err != nil {
		t.Fatal(err)
	}
	if !dto.Configured || dto.Hint != "••••alue" {
		t.Fatalf("unexpected DTO: %+v", dto)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestServiceSoftDelete(t *testing.T) {
	service, mock, closeDB := testService(t)
	defer closeDB()
	mock.ExpectExec(regexp.QuoteMeta(`UPDATE external_integrations SET enabled=FALSE,deleted_at=CURRENT_TIMESTAMP,updated_by=$2,updated_at=CURRENT_TIMESTAMP WHERE id=$1 AND deleted_at IS NULL`)).
		WithArgs(int64(4), int64(8)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	if err := service.Delete(context.Background(), 4, 8); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestServiceDeleteMissingReturnsNoRows(t *testing.T) {
	service, mock, closeDB := testService(t)
	defer closeDB()
	mock.ExpectExec(regexp.QuoteMeta(`UPDATE external_integrations SET enabled=FALSE,deleted_at=CURRENT_TIMESTAMP,updated_by=$2,updated_at=CURRENT_TIMESTAMP WHERE id=$1 AND deleted_at IS NULL`)).
		WithArgs(int64(4), int64(8)).
		WillReturnResult(sqlmock.NewResult(0, 0))
	if err := service.Delete(context.Background(), 4, 8); err != sql.ErrNoRows {
		t.Fatalf("err=%v", err)
	}
}
