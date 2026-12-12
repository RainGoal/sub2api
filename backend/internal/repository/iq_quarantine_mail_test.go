package repository

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func TestIQQuarantineMailEnqueue(t *testing.T) {
	repo, mock := newIQTestMockRepository(t)
	ctx := context.Background()
	mock.ExpectBegin()
	tx, err := repo.db.BeginTx(ctx, nil)
	require.NoError(t, err)
	m := domain.IQQuarantineMail{CycleID: 9, Event: "quarantined", Emails: []string{" A@Example.Org ", "a@example.org", "", "b@example.org"}}
	mock.ExpectExec("INSERT INTO iq_quarantine_mail.*ON CONFLICT .* DO NOTHING").WithArgs(9, m.Event, sqlmock.AnyArg(), pq.Array([]string{"a@example.org", "b@example.org"})).WillReturnResult(sqlmock.NewResult(1, 2))
	require.NoError(t, enqueueIQQuarantineMail(ctx, tx, m))
	m.Event = "released"
	m.Emails = nil
	mock.ExpectExec("UPDATE iq_quarantine_mail SET superseded=true.*'cancelled'").WithArgs(9).WillReturnResult(sqlmock.NewResult(0, 2))
	require.NoError(t, enqueueIQQuarantineMail(ctx, tx, m))
	mock.ExpectCommit()
	require.NoError(t, tx.Commit())
}

func TestIQQuarantineMailClaims(t *testing.T) {
	repo, mock := newIQTestMockRepository(t)
	ctx := context.Background()
	mock.ExpectExec("UPDATE iq_quarantine_mail SET status='unknown'").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery("WITH candidate AS .*NOT EXISTS .*FOR UPDATE OF m SKIP LOCKED.*RETURNING").
		WillReturnRows(sqlmock.NewRows([]string{"id", "recipient", "attempts", "payload"}).AddRow(7, "a@example.org", 2, `{"CycleID":9,"Event":"released"}`))
	d, err := repo.ClaimIQQuarantineMail(ctx)
	require.NoError(t, err)
	require.Equal(t, int64(9), d.Mail.CycleID)
	require.Equal(t, 2, d.Attempts)
	mock.ExpectExec("UPDATE iq_quarantine_mail SET status=CASE WHEN superseded .* WHERE id=.* AND status='sending'").WithArgs(7, "retry", 300).WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, repo.FinishIQQuarantineMail(ctx, d.ID, "retry", 5*time.Minute))
	mock.ExpectExec("UPDATE iq_quarantine_mail .*status='failed' AND NOT superseded").WithArgs(9).WillReturnResult(sqlmock.NewResult(0, 0))
	require.ErrorIs(t, repo.RetryIQQuarantineMail(ctx, 9), sql.ErrNoRows)
}
