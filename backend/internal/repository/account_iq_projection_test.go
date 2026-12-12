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
	mock.ExpectQuery(`SELECT .*"iq_quarantined".*"iq_quarantined_group_ids" FROM "accounts" .*FOR SHARE`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "iq_quarantined", "iq_quarantined_group_ids"}).AddRow(42, false, []byte("[5]")))
	blocked, err := repo.IsIQQuarantined(ctx, 42, 5)
	require.NoError(t, err)
	require.True(t, blocked)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIQDispatchGroupIsolationSharesCacheAcrossGroups(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	entClient := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	t.Cleanup(func() { _ = entClient.Close() })
	repo := &accountRepository{client: entClient, schedulerCache: NewSchedulerCache(client)}
	ctx := context.Background()
	require.NoError(t, server.Set("sched:iq:dispatch:42", "false"))
	mock.ExpectQuery(`SELECT .*"iq_quarantined_group_ids" FROM "accounts" .*FOR SHARE`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "iq_quarantined", "iq_quarantined_group_ids"}).AddRow(42, false, []byte("[2,4]")))
	for _, group := range []int64{2, 3, 4, 0} {
		blocked, e := repo.IsIQQuarantined(ctx, 42, group)
		require.NoError(t, e)
		require.Equal(t, group == 2 || group == 4, blocked)
	}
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
	read := func() (iqDispatchState, error) {
		reads++
		if reads == 1 {
			// A second instance commits quarantine after our first DB read.
			require.NoError(t, repo.FenceIQDispatch(ctx, 42))
			return iqDispatchState{}, nil
		}
		return iqDispatchState{Global: true}, nil
	}
	blocked, err := cache.iqDispatchState(ctx, 42, read)
	require.NoError(t, err)
	require.True(t, blocked.Global)
	require.Equal(t, 2, reads)
	for range 3 {
		blocked, err = cache.iqDispatchState(ctx, 42, read)
		require.NoError(t, err)
		require.True(t, blocked.Global)
	}
	require.Equal(t, 3, reads)
	require.NoError(t, repo.FenceIQDispatch(ctx, 42))
	allow := func() (iqDispatchState, error) { return iqDispatchState{}, nil }
	blocked, err = cache.iqDispatchState(ctx, 42, allow)
	require.NoError(t, err)
	require.False(t, blocked.Global)
	server.FastForward(2 * time.Minute)
	blocked, err = cache.iqDispatchState(ctx, 42, read)
	require.NoError(t, err)
	require.True(t, blocked.Global)
	server.SetError("ERR cache unavailable")
	blocked, err = cache.iqDispatchState(ctx, 42, allow)
	require.NoError(t, err)
	require.False(t, blocked.Global)
}

func TestIQQuarantineSchedulerProjection(t *testing.T) {
	row := &dbent.Account{ID: 1, Status: service.StatusActive, Schedulable: true, IqQuarantined: true, IqManualOverride: true, IqQuarantinedGroupIds: []int64{42}}
	account := accountEntityToService(row)
	meta := buildSchedulerMetadataAccount(*account)
	require.True(t, meta.Schedulable)
	require.True(t, meta.IQQuarantined)
	require.True(t, meta.IQManualOverride)
	require.Equal(t, []int64{42}, meta.IQQuarantinedGroupIDs)
	require.False(t, meta.IsSchedulable())
}
