package service

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestIsCustomerIgnoresSurveySystemPosts(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectBegin()
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	customer, err := isCustomer(context.Background(), tx, "system-bot", "", map[string]any{"from_survey": true})
	if err != nil {
		t.Fatal(err)
	}
	if customer {
		t.Fatal("survey system post classified as customer")
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
