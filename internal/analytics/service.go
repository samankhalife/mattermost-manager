package analytics

import (
	"database/sql"
	"errors"
	"time"
)

// Service owns bounded Analytics maintenance and report queries.
type Service struct {
	DB  *sql.DB
	Now func() time.Time
}

func New(db *sql.DB) (*Service, error) {
	if db == nil {
		return nil, errors.New("analytics requires a database")
	}
	return &Service{DB: db, Now: time.Now}, nil
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}
