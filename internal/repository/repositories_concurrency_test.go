package repository

import (
	"context"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestFindOrCreateUsesConflictSafeInsert(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UTC()
	mock.ExpectQuery(regexp.QuoteMeta(`INSERT INTO tags (name,description,color,created_at,updated_at) VALUES ($1,$2,$3,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP) ON CONFLICT (name) DO UPDATE SET name=EXCLUDED.name RETURNING id,name,description,color,created_at,updated_at`)).
		WithArgs("operator", "Operations", "#112233").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "description", "color", "created_at", "updated_at"}).
			AddRow(7, "operator", "Operations", "#112233", now, now))

	tag, err := New(db).FindOrCreate(context.Background(), "operator", "Operations", "#112233")
	if err != nil {
		t.Fatal(err)
	}
	if tag.ID != 7 || tag.Name != "operator" {
		t.Fatalf("tag = %#v", tag)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSetTagsLocksParentBeforeReplacingAssociations(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT id FROM mattermost_teams WHERE id=$1 FOR UPDATE`)).
		WithArgs(int64(9)).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(9))
	mock.ExpectExec(regexp.QuoteMeta(`DELETE FROM mattermost_team_tag WHERE mattermost_team_id=$1`)).
		WithArgs(int64(9)).
		WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO mattermost_team_tag (mattermost_team_id,tag_id) VALUES ($1,$2)`)).
		WithArgs(int64(9), int64(3)).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	if err := New(db).SetTags(context.Background(), 9, []int64{3, 3}); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSetProductsRollsBackWhenParentDoesNotExist(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT id FROM mattermost_teams WHERE id=$1 FOR UPDATE`)).
		WithArgs(int64(404)).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectRollback()

	if err := New(db).SetProducts(context.Background(), 404, []int64{2}); err != ErrNotFound {
		t.Fatalf("error = %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
