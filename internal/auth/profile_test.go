package auth

import (
	"context"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"golang.org/x/crypto/bcrypt"
)

func TestChangePasswordRevokesSessionsInTransaction(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	current, _ := bcrypt.GenerateFromPassword([]byte("current-password"), bcrypt.MinCost)
	service := &Service{db: db}
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT password,status FROM agents WHERE id=$1 FOR UPDATE`)).WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows([]string{"password", "status"}).AddRow(string(current), "active"))
	mock.ExpectExec(regexp.QuoteMeta(`UPDATE agents SET password=$2,auth_version=auth_version+1,updated_at=CURRENT_TIMESTAMP WHERE id=$1`)).WithArgs(int64(7), sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE auth_refresh_sessions").WithArgs(int64(7)).WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectExec("UPDATE auth_refresh_tokens").WithArgs(int64(7)).WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectCommit()
	if err := service.ChangePassword(context.Background(), 7, "current-password", "new-password-123"); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestChangePasswordRejectsWrongCurrentAndSamePassword(t *testing.T) {
	for _, test := range []struct {
		name, current, next string
		want                error
	}{
		{"wrong current", "wrong-password", "new-password-123", ErrInvalidCredentials},
		{"same password", "current-password", "current-password", ErrSamePassword},
	} {
		t.Run(test.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			hash, _ := bcrypt.GenerateFromPassword([]byte("current-password"), bcrypt.MinCost)
			service := &Service{db: db}
			mock.ExpectBegin()
			mock.ExpectQuery("SELECT password,status").WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows([]string{"password", "status"}).AddRow(string(hash), "active"))
			mock.ExpectRollback()
			err = service.ChangePassword(context.Background(), 7, test.current, test.next)
			if err != test.want {
				t.Fatalf("err=%v want=%v", err, test.want)
			}
		})
	}
}
