package service

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/samankhalife/mattermost-manager/internal/mattermost"
)

type reconciliationClientStub struct {
	teams       []mattermost.Team
	channels    map[string][]mattermost.Channel
	teamsErr    error
	channelsErr error
	membersErr  error
}

func (s reconciliationClientStub) ListTeams(context.Context, int, int) ([]mattermost.Team, error) {
	return s.teams, s.teamsErr
}
func (s reconciliationClientStub) ListTeamChannels(_ context.Context, teamID string, _, _ int) ([]mattermost.Channel, error) {
	return s.channels[teamID], s.channelsErr
}
func (s reconciliationClientStub) ListTeamMembers(context.Context, string, int, int) ([]mattermost.TeamMember, error) {
	return nil, s.membersErr
}
func TestMattermostReconciliationDiscoveryFailureDoesNotBeginTransaction(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	reconciler := &MattermostReconciler{DB: db, MM: reconciliationClientStub{teamsErr: errors.New("unavailable")}}
	if _, err := reconciler.Reconcile(context.Background()); err == nil {
		t.Fatal("expected discovery error")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
func TestMattermostReconciliationChannelDiscoveryFailureDoesNotBeginTransaction(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	reconciler := &MattermostReconciler{DB: db, MM: reconciliationClientStub{teams: []mattermost.Team{{ID: "team-1"}}, channelsErr: errors.New("unavailable")}}
	if _, err := reconciler.Reconcile(context.Background()); err == nil {
		t.Fatal("expected channel discovery error")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
