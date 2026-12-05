package schemavalidate

import (
	"context"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestDefaultRequirementsIncludePermissionResourceModel(t *testing.T) {
	wanted := map[string]bool{
		"permissions.domain":                         false,
		"permissions.resource":                       false,
		"permissions.action":                         false,
		"permissions.permissions_resource_action_uq": false,
		"permission_implications":                    false,
	}
	for _, requirement := range DefaultRequirements {
		key := requirement.Table
		if requirement.Column != "" {
			key += "." + requirement.Column
		}
		if requirement.Index != "" {
			key += "." + requirement.Index
		}
		if _, ok := wanted[key]; ok {
			wanted[key] = true
		}
	}
	for key, found := range wanted {
		if !found {
			t.Errorf("missing schema requirement %s", key)
		}
	}
}

func TestValidateMissingTable(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=current_schema() AND table_name=$1`)).WithArgs("agents").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT COUNT(*) FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='go_schema_migrations' AND column_name IN ('version','checksum','applied_at')`)).WillReturnError(context.Canceled)
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT checksum FROM go_schema_migrations WHERE version=$1`)).
		WithArgs("sql/0000_baseline_v1.sql").
		WillReturnError(context.Canceled)
	r, err := Validate(context.Background(), db, []Requirement{{Table: "agents"}})
	if err != nil {
		t.Fatal(err)
	}
	if r.Passed {
		t.Fatal("missing table must fail")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
