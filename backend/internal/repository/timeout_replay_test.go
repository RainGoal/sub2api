package repository

import (
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestTimeoutReplayPolicyLegacyAndModeOnlySave(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	store := NewTimeoutStore(db)
	const group int64 = 7
	old := func() *sqlmock.Rows {
		return sqlmock.NewRows([]string{"settings", "revision"}).AddRow([]byte(`{"enabled":true,"isolate":true}`), int64(3))
	}
	mock.ExpectQuery("SELECT settings,revision FROM group_timeout_policies").WithArgs(group).WillReturnRows(old())
	p, err := store.Policy(t.Context(), group)
	require.NoError(t, err)
	require.Equal(t, service.TimeoutReplayLegacy, p.LargeRequestReplayMode)
	p.LargeRequestReplayMode = service.TimeoutReplayObserve
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT id FROM groups").WithArgs(group).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(group))
	mock.ExpectQuery("SELECT settings,revision FROM group_timeout_policies .* FOR UPDATE").WithArgs(group).WillReturnRows(old())
	mock.ExpectExec("INSERT INTO group_timeout_policies").WithArgs(group, int64(4), sqlmock.AnyArg(), int64(1)).WillReturnResult(sqlmock.NewResult(1, 1))
	// No UPDATE of counted events or case versions for a replay-only edit.
	mock.ExpectCommit()
	saved, err := store.SavePolicy(t.Context(), p, 1)
	require.NoError(t, err)
	require.EqualValues(t, 4, saved.Revision)
	require.Equal(t, service.TimeoutReplayObserve, saved.LargeRequestReplayMode)
	require.NoError(t, mock.ExpectationsWereMet())
}
