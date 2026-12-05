package auth

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestLoadPermissionsIncludesTransitiveImplications(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mock.ExpectQuery("SELECT slug FROM permissions").
		WithArgs(int64(7), int64(7)).
		WillReturnRows(sqlmock.NewRows([]string{"slug"}).
			AddRow("surveys.responses.export").
			AddRow("surveys.responses.view"))

	permissions, err := loadPermissions(context.Background(), db, 7)
	if err != nil {
		t.Fatal(err)
	}
	for _, slug := range []string{"surveys.responses.export", "surveys.responses.view"} {
		if _, ok := permissions[slug]; !ok {
			t.Fatalf("missing effective permission %q: %#v", slug, permissions)
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
