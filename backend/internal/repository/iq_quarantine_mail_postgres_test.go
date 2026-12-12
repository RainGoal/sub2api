package repository

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/stretchr/testify/require"
)

func checkIQQuarantineMailPostgres(t *testing.T, integrationDB *sql.DB) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	repo := NewIQTestRepository(integrationDB)
	cycle := time.Now().UnixNano()
	t.Cleanup(func() {
		_, err := integrationDB.Exec("DELETE FROM iq_quarantine_mail WHERE cycle_id=$1", cycle)
		require.NoError(t, err)
	})
	enqueue := func(event string, recipients ...string) {
		tx, err := integrationDB.BeginTx(ctx, nil)
		require.NoError(t, err)
		defer func() { _ = tx.Rollback() }()
		m := domain.IQQuarantineMail{CycleID: cycle, Event: event, Emails: recipients}
		require.NoError(t, enqueueIQQuarantineMail(ctx, tx, m))
		require.NoError(t, tx.Commit())
	}
	claim := func() *domain.IQQuarantineDelivery {
		d, err := repo.ClaimIQQuarantineMail(ctx)
		require.NoError(t, err)
		return d
	}
	enqueue("quarantined", " A@example.org ", "a@example.org", "b@example.org")
	enqueue("quarantined", "a@example.org")
	// One worker holds the oldest row. Another must skip it without waiting.
	tx, err := integrationDB.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	var lockedID int64
	require.NoError(t, tx.QueryRowContext(ctx, "SELECT id FROM iq_quarantine_mail WHERE cycle_id=$1 ORDER BY id LIMIT 1 FOR UPDATE", cycle).Scan(&lockedID))
	other := claim()
	require.NotNil(t, other)
	require.NotEqual(t, lockedID, other.ID)
	require.NoError(t, tx.Rollback())
	require.NoError(t, repo.FinishIQQuarantineMail(ctx, other.ID, "retry", time.Minute))
	sending := claim()
	require.NotNil(t, sending)
	require.Equal(t, lockedID, sending.ID)
	require.Nil(t, claim())
	enqueue("released", "a@example.org")
	require.Nil(t, claim())
	// Simulate process death in SMTP. An expired claim is not sent a second time.
	_, err = integrationDB.ExecContext(ctx, "UPDATE iq_quarantine_mail SET due_at=NOW() WHERE cycle_id=$1", cycle)
	require.NoError(t, err)
	released := claim()
	require.NotNil(t, released)
	require.Equal(t, "released", released.Mail.Event)
	require.NoError(t, repo.FinishIQQuarantineMail(ctx, released.ID, "sent", 0))
	require.Nil(t, claim())
	for id, want := range map[int64]string{sending.ID: "unknown", other.ID: "cancelled", released.ID: "sent"} {
		var got string
		require.NoError(t, integrationDB.QueryRowContext(ctx, "SELECT status FROM iq_quarantine_mail WHERE id=$1", id).Scan(&got))
		require.Equal(t, want, got)
	}
}
