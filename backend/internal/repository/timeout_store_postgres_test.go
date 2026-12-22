package repository

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

// For a dedicated, disposable PostgreSQL instance on hosts without Docker.
// The integration harness exercises the same suite with its own database.
func TestTimeoutStorePostgresDSN(t *testing.T) {
	dsn := os.Getenv("SUB2API_TIMEOUT_TEST_DSN")
	if dsn == "" {
		t.Skip("set SUB2API_TIMEOUT_TEST_DSN to an isolated test database")
	}
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.NoError(t, ApplyMigrations(t.Context(), db))
	checkTimeoutStorePostgres(t, db)
}

type timeoutFixture struct {
	*testing.T
	*timeoutStore
	ctx     context.Context
	policy  service.TimeoutPolicy
	account int64
}

func newTimeoutFixture(t *testing.T, db *sql.DB) *timeoutFixture {
	store, ok := NewTimeoutStore(db).(*timeoutStore)
	require.True(t, ok)
	f := &timeoutFixture{T: t, ctx: t.Context(), timeoutStore: store}
	name := fmt.Sprintf("timeout-test-%d", time.Now().UnixNano())
	var group int64
	require.NoError(t, db.QueryRow(`INSERT INTO groups(name,platform) VALUES($1,'openai') RETURNING id`, name).Scan(&group))
	t.Cleanup(func() {
		_, err := db.Exec("DELETE FROM groups WHERE id=$1", group)
		require.NoError(t, err)
	})
	require.NoError(t, db.QueryRow(`INSERT INTO accounts(name,platform,type) VALUES($1,'openai','apikey') RETURNING id`, name).Scan(&f.account))
	t.Cleanup(func() {
		_, err := db.Exec("DELETE FROM accounts WHERE id=$1", f.account)
		require.NoError(t, err)
	})
	f.policy = service.DefaultTimeoutPolicy(group)
	f.exec("INSERT INTO account_groups(group_id,account_id) VALUES($1,$2)", group, f.account)
	p, err := f.Policy(f.ctx, group)
	require.NoError(t, err)
	require.Equal(t, f.policy, p)
	f.policy.Enabled, f.policy.Isolate, f.policy.Threshold = true, true, 1
	return f
}

func (f *timeoutFixture) exec(q string, args ...any) {
	f.Helper()
	_, err := f.db.ExecContext(f.ctx, q, args...)
	require.NoError(f, err)
}

func (f *timeoutFixture) save() {
	f.Helper()
	p, err := f.SavePolicy(f.ctx, f.policy, 17)
	require.NoError(f, err)
	f.policy = p
}

func (f *timeoutFixture) event(id string) service.TimeoutEvent {
	return service.TimeoutEvent{GroupID: f.policy.GroupID, AccountID: f.account, Revision: f.policy.Revision,
		Model: "test-model", Effort: "high", RequestID: id, Kind: "timeout", AttemptID: 1, At: time.Now()}
}

func (f *timeoutFixture) record(e service.TimeoutEvent) *service.TimeoutCase {
	f.Helper()
	c, err := f.Record(f.ctx, e)
	require.NoError(f, err)
	if c == nil {
		return nil
	}
	return c.Case
}

func (f *timeoutFixture) blocked(want bool) {
	f.Helper()
	single, err := f.Blocked(f.ctx, f.policy.GroupID, f.account)
	require.NoError(f, err)
	all, err := f.BlockedAccounts(f.ctx, f.policy.GroupID)
	require.NoError(f, err)
	require.Equal(f, want, single)
	require.Equal(f, want, all[f.account])
}

func (f *timeoutFixture) claim(id int64) *service.TimeoutCase {
	f.Helper()
	c, err := f.Claim(f.ctx, id, true)
	require.NoError(f, err)
	return c
}

func (f *timeoutFixture) probe(id int64, kind string) *service.TimeoutCase {
	f.Helper()
	cost := 0.012
	e := service.TimeoutEvent{Kind: kind, ElapsedMS: 73, Cost: &cost}
	if kind == "blocked" {
		e.Cost = nil
		e.Reason = "iq"
	}
	c, err := f.Finish(f.ctx, *f.claim(id), e, time.Now().Add(time.Minute))
	require.NoError(f, err)
	return c
}

func checkTimeoutStorePostgres(t *testing.T, db *sql.DB) {
	t.Run("independent bindings and requests", func(t *testing.T) {
		f, b := newTimeoutFixture(t, db), newTimeoutFixture(t, db)
		b.exec("INSERT INTO account_groups(group_id,account_id) VALUES($1,$2)", b.policy.GroupID, f.account)
		b.policy.Overrides[f.account] = "deny"
		b.save()
		f.policy.Threshold = 2
		f.save()
		stale := f.event("expired")
		stale.At = stale.At.Add(-time.Hour)
		require.Nil(t, f.record(stale))
		e := f.event("one")
		require.Nil(t, f.record(e))
		e.AttemptID++
		require.Nil(t, f.record(e))
		e.Kind, e.NextAccountID = "switch", b.account
		require.Nil(t, f.record(e))
		e.Kind = "saved"
		require.Nil(t, f.record(e))
		other := b.event("one")
		other.AccountID = f.account
		require.Nil(t, b.record(other))
		other.Kind, other.NextAccountID = "switch", b.account
		require.Nil(t, b.record(other))
		_, total, stats, err := b.List(b.ctx, service.TimeoutFilter{GroupID: b.policy.GroupID, AccountID: f.account})
		require.NoError(t, err)
		require.Zero(t, total)
		require.Equal(t, service.TimeoutStats{Timeouts: 1, Switches: 1}, stats)
		f.blocked(false)
		c := f.record(f.event("two"))
		require.NotNil(t, c)
		require.Equal(t, 2, c.Failures)
		require.NotNil(t, c.NextAt)
		require.False(t, c.NextAt.Before(c.StartedAt.Add(5*time.Minute)))
		f.blocked(true)
		second := NewTimeoutStore(db)
		blocked, err := second.Blocked(f.ctx, b.policy.GroupID, f.account)
		require.NoError(t, err)
		require.False(t, blocked)
		p, err := second.Policy(f.ctx, b.policy.GroupID)
		require.NoError(t, err)
		require.Equal(t, b.policy, p)
		detail, err := second.Get(f.ctx, c.ID)
		require.NoError(t, err)
		require.Len(t, detail.Events, 5)
		require.Equal(t, b.account, detail.Events[1].NextAccountID)
		require.Equal(t, "saved", detail.Events[2].Kind)
		rows, total, stats, err := f.List(f.ctx, service.TimeoutFilter{GroupID: f.policy.GroupID, AccountID: f.account, Status: "active"})
		require.NoError(t, err)
		require.Len(t, rows, 1)
		require.EqualValues(t, 1, total)
		require.Equal(t, c.ID, rows[0].ID)
		require.Equal(t, service.TimeoutStats{Timeouts: 3, Switches: 1, Saved: 1, Isolated: 1}, stats)
		_, err = f.Action(f.ctx, c.ID, "release", 42)
		require.NoError(t, err)
		f.policy.WindowMinutes = 120
		f.save()
		require.Nil(t, f.record(f.event("new-round")))
	})
	t.Run("concurrent record and expiring lease", func(t *testing.T) {
		f := newTimeoutFixture(t, db)
		f.policy.Threshold = 3
		f.save()
		run := func(fn func(service.TimeoutStore, int) (*service.TimeoutCase, error), conflict bool) *service.TimeoutCase {
			var wg sync.WaitGroup
			var results [10]*service.TimeoutCase
			var errs [10]error
			for i := range results {
				wg.Go(func() { results[i], errs[i] = fn(NewTimeoutStore(db), i) })
			}
			wg.Wait()
			var only *service.TimeoutCase
			for i, c := range results {
				if c != nil {
					require.Nil(t, only)
					only = c
				}
				if conflict && c == nil {
					require.ErrorIs(t, errs[i], service.ErrTimeoutConflict)
				} else {
					require.NoError(t, errs[i])
				}
			}
			require.NotNil(t, only)
			return only
		}
		c := run(func(r service.TimeoutStore, i int) (*service.TimeoutCase, error) {
			result, err := r.Record(f.ctx, f.event(fmt.Sprint(i%3)))
			if result == nil {
				return nil, err
			}
			return result.Case, err
		}, false)
		require.Equal(t, 3, c.Failures)
		_, err := f.Claim(f.ctx, c.ID, false)
		require.ErrorIs(t, err, service.ErrTimeoutConflict)
		f.exec("UPDATE group_timeout_cases SET next_at=NOW() WHERE id=$1", c.ID)
		ids, err := f.Due(f.ctx, 100)
		require.NoError(t, err)
		require.Contains(t, ids, c.ID)
		claim := run(func(r service.TimeoutStore, _ int) (*service.TimeoutCase, error) {
			return r.Claim(f.ctx, c.ID, false)
		}, true)
		ids, err = f.Due(f.ctx, 100)
		require.NoError(t, err)
		require.NotContains(t, ids, c.ID)
		f.exec("UPDATE group_timeout_cases SET lease_until=NOW() WHERE id=$1", c.ID)
		replacement, err := f.Claim(f.ctx, c.ID, false)
		require.NoError(t, err)
		require.Greater(t, replacement.Version, claim.Version)
		e := service.TimeoutEvent{Kind: "probe_pass"}
		_, err = f.Finish(f.ctx, *claim, e, time.Time{})
		require.ErrorIs(t, err, service.ErrTimeoutConflict)
		done, err := f.Finish(f.ctx, *replacement, e, time.Time{})
		require.NoError(t, err)
		require.Equal(t, 1, done.Passes)
		_, err = f.Finish(f.ctx, *replacement, e, time.Time{})
		require.ErrorIs(t, err, service.ErrTimeoutConflict)
	})
	checkTimeoutLifecycle(t, db)
	checkTimeoutProtection(t, db)
}

func checkTimeoutLifecycle(t *testing.T, db *sql.DB) {
	t.Run("replay mode preserves recovery progress and case version", func(t *testing.T) {
		f := newTimeoutFixture(t, db)
		f.save()
		c := f.record(f.event("replay-mode"))
		require.NotNil(t, c)
		before := f.probe(c.ID, "probe_pass")
		require.Equal(t, 1, before.Passes)
		f.policy.LargeRequestReplayMode = service.TimeoutReplayObserve
		f.save()
		p, err := f.Policy(f.ctx, f.policy.GroupID)
		require.NoError(t, err)
		require.Equal(t, f.policy, p)
		after, err := f.Get(f.ctx, c.ID)
		require.NoError(t, err)
		require.Equal(t, before.Version, after.Version)
		require.Equal(t, before.Passes, after.Passes)
		require.Equal(t, before.Probes, after.Probes)
		require.WithinDuration(t, *before.NextAt, *after.NextAt, time.Millisecond)
		f.blocked(true)
	})
	t.Run("policy conflicts and clearing the window", func(t *testing.T) {
		f := newTimeoutFixture(t, db)
		initial := f.policy
		f.policy.Threshold = 2
		f.save()
		_, err := f.SavePolicy(f.ctx, initial, 3)
		require.ErrorIs(t, err, service.ErrTimeoutConflict)
		bad := f.policy
		bad.Overrides = map[int64]string{f.account + 100000: "allow"}
		_, err = f.SavePolicy(f.ctx, bad, 3)
		require.ErrorIs(t, err, service.ErrTimeoutInvalid)
		require.Nil(t, f.record(f.event("before-deny")))
		f.policy.Overrides[f.account] = "deny"
		f.save()
		require.Nil(t, f.record(f.event("denied")))
		f.policy.Isolate = false
		f.policy.Overrides[f.account] = "allow"
		f.save()
		require.Nil(t, f.record(f.event("allowed-1")))
		old := f.event("late")
		c := f.record(f.event("allowed-2"))
		require.NotNil(t, c)
		claim := f.claim(c.ID)
		f.policy.TimeoutSeconds++
		f.save()
		_, err = f.Finish(f.ctx, *claim, service.TimeoutEvent{Kind: "probe_pass"}, time.Time{})
		require.ErrorIs(t, err, service.ErrTimeoutConflict)
		claim = f.claim(c.ID)
		f.policy.Enabled = false
		f.save()
		f.blocked(false)
		_, err = f.Finish(f.ctx, *claim, service.TimeoutEvent{Kind: "probe_pass"}, time.Time{})
		require.ErrorIs(t, err, service.ErrTimeoutConflict)
		f.policy.Enabled = true
		f.save()
		require.Nil(t, f.record(old))
		require.Nil(t, f.record(f.event("enabled-1")))
		require.NotNil(t, f.record(f.event("enabled-2")))
		f.policy.Overrides[f.account] = "deny"
		f.save()
		f.blocked(false)
	})
	t.Run("real removal versus replacing membership", func(t *testing.T) {
		f := newTimeoutFixture(t, db)
		g, a := f.policy.GroupID, f.account
		f.policy.Overrides[a] = "allow"
		f.save()
		c := f.record(f.event("one"))
		require.NotNil(t, c)
		claim := f.claim(c.ID)
		tx, err := db.BeginTx(f.ctx, nil)
		require.NoError(t, err)
		defer func() { _ = tx.Rollback() }()
		const unbind = "DELETE FROM account_groups WHERE group_id=$1 AND account_id=$2"
		const bind = "INSERT INTO account_groups(group_id,account_id) VALUES($1,$2)"
		_, err = tx.Exec(unbind, g, a)
		require.NoError(t, err)
		_, err = tx.Exec(bind, g, a)
		require.NoError(t, err)
		require.NoError(t, tx.Commit())
		f.blocked(true)
		p, err := f.Policy(f.ctx, g)
		require.NoError(t, err)
		require.Equal(t, f.policy, p)
		f.exec(unbind, g, a)
		f.exec(bind, g, a)
		f.blocked(false)
		_, err = f.Finish(f.ctx, *claim, service.TimeoutEvent{Kind: "probe_pass"}, time.Time{})
		require.ErrorIs(t, err, service.ErrTimeoutConflict)
		closed, err := f.Get(f.ctx, c.ID)
		require.NoError(t, err)
		require.Equal(t, "unbound", closed.Reason)
		require.Equal(t, "released", closed.Events[len(closed.Events)-1].Kind)
		require.Nil(t, f.record(f.event("old-revision")))
		f.policy, err = f.Policy(f.ctx, g)
		require.NoError(t, err)
		require.Empty(t, f.policy.Overrides)
		require.Greater(t, f.policy.Revision, p.Revision)
		require.NotNil(t, f.record(f.event("new-revision")))
	})
	t.Run("pause resume and release fence", func(t *testing.T) {
		f := newTimeoutFixture(t, db)
		f.save()
		c := f.record(f.event("first"))
		require.NotNil(t, c)
		old := f.event("late")
		claim := f.claim(c.ID)
		paused, err := f.Action(f.ctx, c.ID, "pause", 42)
		require.NoError(t, err)
		require.Nil(t, paused.NextAt)
		_, err = f.Finish(f.ctx, *claim, service.TimeoutEvent{Kind: "probe_pass"}, time.Time{})
		require.ErrorIs(t, err, service.ErrTimeoutConflict)
		_, err = f.Claim(f.ctx, c.ID, false)
		require.ErrorIs(t, err, service.ErrTimeoutConflict)
		once := f.probe(c.ID, "probe_pass")
		require.Equal(t, "paused", once.Status)
		require.Nil(t, once.NextAt)
		active, err := f.Action(f.ctx, c.ID, "resume", 42)
		require.NoError(t, err)
		require.NotNil(t, active.NextAt)
		claim = f.claim(c.ID)
		f.exec("UPDATE accounts SET schedulable=false,iq_quarantined=true WHERE id=$1", f.account)
		released, err := f.Action(f.ctx, c.ID, "release", 42)
		require.NoError(t, err)
		require.NotNil(t, released.ReleasedAt)
		_, err = f.Finish(f.ctx, *claim, service.TimeoutEvent{Kind: "probe_pass"}, time.Time{})
		require.ErrorIs(t, err, service.ErrTimeoutConflict)
		require.Nil(t, f.record(old))
		f.blocked(false)
		var held bool
		require.NoError(t, db.QueryRow("SELECT NOT schedulable AND iq_quarantined FROM accounts WHERE id=$1", f.account).Scan(&held))
		require.True(t, held)
		var actor int64
		require.NoError(t, db.QueryRow("SELECT actor FROM group_timeout_events WHERE case_id=$1 AND kind='released'", c.ID).Scan(&actor))
		require.EqualValues(t, 42, actor)
	})
	t.Run("recovery timeline and relapse", func(t *testing.T) {
		f := newTimeoutFixture(t, db)
		f.save()
		c := f.record(f.event("one"))
		require.NotNil(t, c)
		require.Equal(t, 1, f.probe(c.ID, "probe_pass").Passes)
		blocked := f.probe(c.ID, "blocked")
		require.Equal(t, 1, blocked.Passes)
		require.Equal(t, 1, blocked.Probes)
		require.Equal(t, 0, f.probe(c.ID, "probe_fail").Passes)
		require.Equal(t, 1, f.probe(c.ID, "probe_pass").Passes)
		require.Equal(t, "released", f.probe(c.ID, "probe_pass").Status)
		f.blocked(false)
		for _, id := range []string{"first-real", "second-real"} {
			e := f.event(id)
			e.Kind = "success"
			require.Nil(t, f.record(e))
		}
		detail, err := f.Get(f.ctx, c.ID)
		require.NoError(t, err)
		require.Len(t, detail.Events, 9)
		require.Equal(t, "first-real", detail.Events[8].RequestID)
		require.NotNil(t, f.record(f.event("relapse")))
		items, total, stats, err := f.List(f.ctx, service.TimeoutFilter{GroupID: f.policy.GroupID, Status: "released", Page: 1, PageSize: 1})
		require.NoError(t, err)
		require.EqualValues(t, 1, total)
		require.Equal(t, c.ID, items[0].ID)
		require.Equal(t, service.TimeoutStats{Timeouts: 2, Isolated: 1, Recovered: 1, Relapses: 1, ProbeCost: 0.048}, stats)
	})
	t.Run("manual mode and limits", func(t *testing.T) {
		f := newTimeoutFixture(t, db)
		f.policy.MaxProbes = 2
		f.save()
		c := f.record(f.event("one"))
		require.NotNil(t, c)
		f.probe(c.ID, "probe_fail")
		done := f.probe(c.ID, "probe_pass")
		require.Equal(t, "manual", done.Status)
		require.Nil(t, done.NextAt)
		f.blocked(true)
		_, err := f.Action(f.ctx, c.ID, "release", 12)
		require.NoError(t, err)
		c = f.record(f.event("two"))
		require.NotNil(t, c)
		f.exec("UPDATE group_timeout_cases SET started_at=NOW()-INTERVAL '2 hours', deadline=NOW() WHERE id=$1", c.ID)
		manual, err := f.Claim(f.ctx, c.ID, false)
		require.NoError(t, err)
		require.Equal(t, "manual", manual.Status)
		require.Zero(t, manual.Probes)
		_, err = f.Action(f.ctx, c.ID, "release", 12)
		require.NoError(t, err)
		f.policy.RecoveryMode = "manual"
		f.save()
		c = f.record(f.event("three"))
		require.NotNil(t, c)
		require.Equal(t, "manual", c.Status)
		require.Nil(t, c.NextAt)
		_, err = f.Claim(f.ctx, c.ID, false)
		require.ErrorIs(t, err, service.ErrTimeoutConflict)
		require.Equal(t, "manual", f.probe(c.ID, "probe_pass").Status)
	})
}
