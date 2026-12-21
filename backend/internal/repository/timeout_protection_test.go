package repository

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func (f *timeoutFixture) snapshot(ids []int64) *service.TimeoutCapacity {
	f.Helper()
	c := &service.TimeoutCapacity{Versions: map[int64]time.Time{}, Candidates: map[service.TimeoutScope][]int64{{Model: "test-model"}: ids}}
	require.NoError(f, f.db.QueryRow("SELECT updated_at FROM groups WHERE id=$1", f.policy.GroupID).Scan(&c.GroupVersion))
	for _, id := range ids {
		var stamp time.Time
		require.NoError(f, f.db.QueryRow("SELECT updated_at FROM accounts WHERE id=$1", id).Scan(&stamp))
		c.Versions[id] = stamp
	}
	return c
}

func (f *timeoutFixture) review(id int64, name string) service.TimeoutReview {
	f.Helper()
	e := f.event(name)
	e.AccountID = id
	result, err := f.Record(f.ctx, e)
	require.NoError(f, err)
	require.NotNil(f, result)
	require.Nil(f, result.Case)
	require.NotNil(f, result.Review)
	return *result.Review
}

// Exercise the real Ent readers and SQL writer without running recovery jobs
// for other test fixtures in the integration database.
type timeoutProtectionStore struct{ service.TimeoutStore }

func (timeoutProtectionStore) Due(context.Context, int) ([]int64, error) { return nil, nil }

func checkTimeoutProtection(t *testing.T, db *sql.DB) {
	t.Run("physical bindings through service and Ent", func(t *testing.T) {
		f, b, c := newTimeoutFixture(t, db), newTimeoutFixture(t, db), newTimeoutFixture(t, db)
		f.policy.MinAvailable = 2
		f.policy.Isolate = false
		f.policy.Overrides = map[int64]string{f.account: "allow", b.account: "allow"}
		f.policy.RecoveryMode = "manual"
		f.exec("INSERT INTO account_groups(group_id,account_id) VALUES($1,$2),($1,$3)", f.policy.GroupID, b.account, c.account)
		f.save()

		client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
		accounts := NewAccountRepository(client, db, nil)
		groups := NewGroupRepository(client, db)
		gateway := service.NewGatewayService(accounts, groups, nil, nil, nil, nil, nil, nil, nil, nil,
			nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
		svc := service.ProvideTimeoutService(timeoutProtectionStore{f.timeoutStore}, accounts, gateway, &service.OpenAIGatewayService{}, nil, nil, nil, nil)
		defer svc.Stop()
		e := f.event("first")
		e.Endpoint = service.OpenAIEndpointCapabilityChatCompletions
		require.NoError(t, svc.Record(f.ctx, e))
		f.blocked(true)
		e.AccountID, e.RequestID = b.account, "second"
		require.NoError(t, svc.Record(f.ctx, e))
		require.NoError(t, svc.Record(f.ctx, e))
		filter := service.TimeoutFilter{GroupID: f.policy.GroupID, PageSize: 10}
		events, n, err := svc.ProtectionEvents(f.ctx, filter, "")
		require.NoError(t, err)
		require.EqualValues(t, 1, n)
		require.Len(t, events, 1)
		require.Equal(t, "min_available", events[0].Reason)
		require.Equal(t, 1, *events[0].Remaining)
		require.Equal(t, e.Endpoint, events[0].Endpoint)
		nBase, err := svc.BaseAvailable(f.ctx, f.policy.GroupID)
		require.NoError(t, err)
		require.Equal(t, 2, nBase)
		blocked, err := svc.Blocked(f.ctx, b.policy.GroupID, b.account)
		require.NoError(t, err)
		require.False(t, blocked)
	})
	t.Run("five independent writers see identical candidates before deciding", func(t *testing.T) {
		f := newTimeoutFixture(t, db)
		f.policy.MinAvailable = 2
		f.save()
		ids := []int64{f.account}
		for range 4 {
			other := newTimeoutFixture(t, db)
			f.exec("INSERT INTO account_groups(group_id,account_id) VALUES($1,$2)", f.policy.GroupID, other.account)
			ids = append(ids, other.account)
		}
		scopes, err := f.MonitorScopes(f.ctx, f.policy.GroupID)
		require.NoError(t, err)
		require.Empty(t, scopes)
		snapshot := f.snapshot(ids)
		gate := make(chan struct{})
		var wg sync.WaitGroup
		var errs [5]error
		var results [5]*service.TimeoutCase
		var reviews [5]service.TimeoutReview
		for i, id := range ids {
			reviews[i] = f.review(id, fmt.Sprint(i))
			wg.Go(func() {
				<-gate
				results[i], errs[i] = NewTimeoutStore(db).DecideIsolation(f.ctx, reviews[i], snapshot)
			})
		}
		close(gate)
		wg.Wait()
		var retained int
		for i, c := range results {
			require.NoError(t, errs[i])
			if c == nil {
				retained++
			}
			again, err := f.DecideIsolation(f.ctx, reviews[i], snapshot)
			require.NoError(t, err)
			require.Nil(t, again)
		}
		require.Equal(t, 2, retained)
		filter := service.TimeoutFilter{GroupID: f.policy.GroupID, PageSize: 10}
		_, total, stats, err := f.List(f.ctx, filter)
		require.NoError(t, err)
		require.EqualValues(t, 3, total)
		available, err := f.BaseAvailable(f.ctx, f.policy.GroupID)
		require.NoError(t, err)
		require.Equal(t, 2, available)
		require.EqualValues(t, 2, stats.ProtectedCount)
		require.EqualValues(t, 5, stats.Timeouts)
		rows, n, err := f.ProtectionEvents(f.ctx, filter, "min_available")
		require.NoError(t, err)
		require.EqualValues(t, 2, n)
		require.Len(t, rows, 2)
		for _, event := range rows {
			require.Equal(t, 1, *event.Remaining)
			require.Equal(t, 2, event.Minimum)
			require.Equal(t, "test-model", event.LimitedModel)
			require.Positive(t, event.TriggerID)
			blocked, err := f.Blocked(f.ctx, f.policy.GroupID, event.AccountID)
			require.NoError(t, err)
			require.False(t, blocked)
		}
	})
	t.Run("unknown keeps counts, minimum consumes a round, new round can isolate", func(t *testing.T) {
		f := newTimeoutFixture(t, db)
		f.policy.MinAvailable = 1
		f.policy.Threshold = 2
		f.save()
		require.Nil(t, f.record(f.event("first")))
		pending := f.review(f.account, "unknown")
		c, err := f.DecideIsolation(f.ctx, pending, nil)
		require.NoError(t, err)
		require.Nil(t, c)
		f.blocked(false)
		// Unknown results keep their count, but the same review must never be retried.
		c, err = f.DecideIsolation(f.ctx, pending, f.snapshot([]int64{f.account}))
		require.NoError(t, err)
		require.Nil(t, c)
		floor := f.review(f.account, "keep")
		spare := f.snapshot([]int64{f.account})
		c, err = f.DecideIsolation(f.ctx, floor, spare)
		require.NoError(t, err)
		require.Nil(t, c)
		f.blocked(false)
		filter := service.TimeoutFilter{GroupID: f.policy.GroupID, AccountID: f.account, PageSize: 3}
		rows, n, err := f.ProtectionEvents(f.ctx, filter, "")
		require.NoError(t, err)
		require.EqualValues(t, 2, n)
		require.Equal(t, "min_available", rows[0].Reason)
		require.Zero(t, *rows[0].Remaining)
		require.Equal(t, "capacity_unknown", rows[1].Reason)
		require.Nil(t, rows[1].Remaining)
		result, err := f.Record(f.ctx, f.event("fresh"))
		require.NoError(t, err)
		require.Nil(t, result)
		other := newTimeoutFixture(t, db)
		f.exec("INSERT INTO account_groups(group_id,account_id) VALUES($1,$2)", f.policy.GroupID, other.account)
		c, err = f.DecideIsolation(f.ctx, f.review(f.account, "fresh2"), f.snapshot([]int64{f.account, other.account}))
		require.NoError(t, err)
		require.NotNil(t, c)
		require.Equal(t, 2, c.Failures)
		f.blocked(true)
	})
	t.Run("timeout waiting for policy rolls back only the decision", func(t *testing.T) {
		f := newTimeoutFixture(t, db)
		f.policy.MinAvailable = 1
		f.save()
		review := f.review(f.account, "lock")
		snapshot := f.snapshot([]int64{f.account})
		tx, err := db.BeginTx(f.ctx, nil)
		require.NoError(t, err)
		defer func() { _ = tx.Rollback() }()
		_, err = tx.ExecContext(f.ctx, "SELECT group_id FROM group_timeout_policies WHERE group_id=$1 FOR NO KEY UPDATE", f.policy.GroupID)
		require.NoError(t, err)
		ctx, cancel := context.WithTimeout(f.ctx, 100*time.Millisecond)
		defer cancel()
		c, err := f.DecideIsolation(ctx, review, snapshot)
		require.Error(t, err)
		require.Nil(t, c)
		require.NoError(t, tx.Rollback())
		f.blocked(false)
		var counted bool
		require.NoError(t, db.QueryRow("SELECT counted FROM group_timeout_events WHERE id=$1", review.EventID).Scan(&counted))
		require.True(t, counted)
		_, n, err := f.ProtectionEvents(f.ctx, service.TimeoutFilter{GroupID: f.policy.GroupID, PageSize: 10}, "")
		require.NoError(t, err)
		require.Zero(t, n)
	})
	t.Run("recheck versions, restrictions and policy under the lock", func(t *testing.T) {
		f, b := newTimeoutFixture(t, db), newTimeoutFixture(t, db)
		f.policy.MinAvailable = 1
		f.save()
		f.exec("INSERT INTO account_groups(group_id,account_id) VALUES($1,$2)", f.policy.GroupID, b.account)
		snapshot := f.snapshot([]int64{f.account, b.account})
		r := f.review(f.account, "late")
		f.exec("UPDATE accounts SET updated_at=updated_at+interval '1 second' WHERE id=$1", b.account)
		_, err := f.DecideIsolation(f.ctx, r, snapshot)
		require.ErrorIs(t, err, service.ErrTimeoutCapacityChanged)
		f.exec("UPDATE accounts SET iq_quarantined_group_ids=jsonb_build_array($1::bigint) WHERE id=$2", f.policy.GroupID, b.account)
		c, err := f.DecideIsolation(f.ctx, r, snapshot)
		require.NoError(t, err)
		require.Nil(t, c)
		f.blocked(false)
		stale := f.review(f.account, "edited")
		f.policy.MinAvailable = 0
		f.save()
		c, err = f.DecideIsolation(f.ctx, stale, nil)
		require.NoError(t, err)
		require.Nil(t, c)
		f.blocked(false)
		require.NotNil(t, f.record(f.event("disabled")))
	})
}
