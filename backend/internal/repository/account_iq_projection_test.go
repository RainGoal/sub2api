package repository

import (
	"context"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/DATA-DOG/go-sqlmock"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestIQDispatchWithoutRedisReadsOnlyQuarantineFlag(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	t.Cleanup(func() { _ = client.Close() })
	repo := &accountRepository{client: client}
	ctx := context.Background()
	require.NoError(t, repo.FenceIQDispatch(ctx, 42))
	mock.ExpectQuery(`SELECT .*"iq_quarantined" FROM "accounts" .*FOR SHARE`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "iq_quarantined"}).AddRow(42, true))
	blocked, err := repo.IsIQQuarantined(ctx, 42)
	require.NoError(t, err)
	require.True(t, blocked)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIQDispatchFenceRejectsInFlightCacheFill(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	cache, ok := NewSchedulerCache(client).(*schedulerCache)
	require.True(t, ok)
	repo := &accountRepository{schedulerCache: cache}
	ctx := context.Background()
	reads := 0
	read := func() (bool, error) {
		reads++
		if reads == 1 {
			// A second instance commits quarantine after our first DB read.
			require.NoError(t, repo.FenceIQDispatch(ctx, 42))
			return false, nil
		}
		return true, nil
	}
	blocked, err := cache.iqDispatchBlocked(ctx, 42, read)
	require.NoError(t, err)
	require.True(t, blocked)
	require.Equal(t, 2, reads)
	for range 3 {
		blocked, err = cache.iqDispatchBlocked(ctx, 42, read)
		require.NoError(t, err)
		require.True(t, blocked)
	}
	require.Equal(t, 3, reads)
	require.NoError(t, repo.FenceIQDispatch(ctx, 42))
	allow := func() (bool, error) { return false, nil }
	blocked, err = cache.iqDispatchBlocked(ctx, 42, allow)
	require.NoError(t, err)
	require.False(t, blocked)
	server.FastForward(2 * time.Minute)
	blocked, err = cache.iqDispatchBlocked(ctx, 42, read)
	require.NoError(t, err)
	require.True(t, blocked)
	server.SetError("ERR cache unavailable")
	blocked, err = cache.iqDispatchBlocked(ctx, 42, allow)
	require.NoError(t, err)
	require.False(t, blocked)
}

func TestIQQuarantineSchedulerProjection(t *testing.T) {
	row := &dbent.Account{ID: 1, Status: service.StatusActive, Schedulable: true, IqQuarantined: true, IqManualOverride: true}
	account := accountEntityToService(row)
	meta := buildSchedulerMetadataAccount(*account)
	require.True(t, meta.Schedulable)
	require.True(t, meta.IQQuarantined)
	require.True(t, meta.IQManualOverride)
	require.False(t, meta.IsSchedulable())
}
