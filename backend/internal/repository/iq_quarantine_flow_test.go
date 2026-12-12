package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

// IQ_TEST_POSTGRES_DSN must point to a dedicated local test instance.
func newIQFlowDatabase(t *testing.T) *sql.DB {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("IQ_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("set IQ_TEST_POSTGRES_DSN to run PostgreSQL IQ flow tests")
	}
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		var err error
		dsn, err = pq.ParseURL(dsn)
		require.NoError(t, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	root, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, root.Close()) })
	var local bool
	require.NoError(t, root.QueryRowContext(ctx, `SELECT inet_server_addr() IS NULL OR inet_server_addr() IN ('127.0.0.1'::inet,'::1'::inet)`).Scan(&local))
	require.True(t, local, "IQ flow tests require local PostgreSQL")
	schema := fmt.Sprintf("iq_flow_test_%d", time.Now().UnixNano())
	_, err = root.ExecContext(ctx, "CREATE SCHEMA "+pq.QuoteIdentifier(schema))
	require.NoError(t, err)
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		_, dropErr := root.ExecContext(cleanupCtx, "DROP SCHEMA "+pq.QuoteIdentifier(schema)+" CASCADE")
		require.NoError(t, dropErr)
	})
	db, err := sql.Open("postgres", dsn+" search_path="+schema)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	_, err = db.ExecContext(ctx, `CREATE TABLE accounts (
 id BIGINT PRIMARY KEY,name text NOT NULL,status text DEFAULT 'active',schedulable boolean DEFAULT true,
 type text DEFAULT 'apikey',platform text DEFAULT 'openai',extra jsonb DEFAULT '{}',credentials jsonb DEFAULT '{}',
 expires_at timestamptz,auto_pause_on_expired boolean DEFAULT true,deleted_at timestamptz,updated_at timestamptz DEFAULT now(),
 rate_limit_reset_at timestamptz,overload_until timestamptz,temp_unschedulable_until timestamptz);
 CREATE TABLE groups(id BIGINT PRIMARY KEY,name text,status text DEFAULT 'active',deleted_at timestamptz);
 CREATE TABLE account_groups(account_id BIGINT,group_id BIGINT,PRIMARY KEY(account_id,group_id));
 CREATE TABLE settings(key text PRIMARY KEY,value text);
 CREATE TABLE scheduler_outbox(id BIGSERIAL PRIMARY KEY,event_type text,account_id bigint,group_id bigint,payload jsonb,dedup_key text,created_at timestamptz DEFAULT now());
 CREATE UNIQUE INDEX iq_scheduler_outbox_dedup ON scheduler_outbox(dedup_key) WHERE dedup_key IS NOT NULL;`)
	require.NoError(t, err)
	for pass := 1; pass <= 2; pass++ {
		for version := 265; version <= 273; version++ {
			files, err := fs.Glob(migrations.FS, fmt.Sprintf("%d_*.sql", version))
			require.NoError(t, err)
			require.Len(t, files, 1)
			data, err := migrations.FS.ReadFile(files[0])
			require.NoError(t, err)
			_, err = db.ExecContext(ctx, string(data))
			require.NoError(t, err, "migration %s pass %d", files[0], pass)
		}
	}
	return db
}

func TestIQQuarantineFlowMail(t *testing.T) {
	checkIQQuarantineMailPostgres(t, newIQFlowDatabase(t))
}

func newIQFlowPlan(t *testing.T, ctx context.Context) (*IQTestRepository, *domain.IQTestPrompt, domain.IQTestSchedule) {
	t.Helper()
	db := newIQFlowDatabase(t)
	repo := NewIQTestRepository(db)
	_, err := db.ExecContext(ctx, `
 INSERT INTO settings VALUES ('iq_test_enabled','true');
 INSERT INTO accounts (id,name) VALUES (10,'A'),(20,'B');
 INSERT INTO groups (id,name) VALUES(3,'G');
 INSERT INTO account_groups VALUES(10,3),(20,3);`)
	require.NoError(t, err)
	var promptID int64
	require.NoError(t, db.QueryRowContext(ctx, "SELECT id FROM iq_test_prompts WHERE slug='logic_sequence_json'").Scan(&promptID))
	prompt, err := repo.GetPrompt(ctx, promptID)
	require.NoError(t, err)
	policy := domain.IQQuarantinePolicy{Mode: "auto", AllowShared: true, MinAvailable: 1, RecoveryPasses: 2, RecoveryCron: "*/15 * * * *", NotifyQuarantined: true, NotifyReleased: true, Emails: []string{"admin@example.org"}}
	plan := domain.IQTestSchedule{Name: "Hourly", GroupID: 3, PromptID: promptID, ModelID: "M", CronExpression: "0 * * * *", Enabled: true, MaxResults: 30, Quarantine: &policy}
	require.NoError(t, repo.CreateSchedule(ctx, &plan))
	return repo, prompt, plan
}

func TestIQQuarantineFlowLifecycle(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	repo, prompt, plan := newIQFlowPlan(t, ctx)
	db, promptID, policy := repo.db, prompt.ID, *plan.Quarantine
	raw, err := json.Marshal(prompt)
	require.NoError(t, err)
	accountID := int64(10)
	scheduled := func() *domain.IQTestRun {
		t.Helper()
		var due time.Time
		require.NoError(t, db.QueryRowContext(ctx, "UPDATE iq_test_schedules SET next_run_at=clock_timestamp() WHERE id=$1 RETURNING next_run_at", plan.ID).Scan(&due))
		r := &domain.IQTestRun{TriggerSource: domain.IQTestTriggerScheduled, TargetType: domain.IQTestTargetGroup, ScheduleID: &plan.ID, GroupID: &plan.GroupID, PromptID: &promptID, PromptSnapshot: raw, RequestedModel: plan.ModelID, Decision: &domain.IQDecisionContext{DueAt: &due, Revision: plan.Revision, UpstreamModel: plan.ModelID}}
		require.NoError(t, repo.CreateRun(ctx, r))
		return r
	}
	finish := func(r *domain.IQTestRun, score float64, verdict string) {
		t.Helper()
		r.AccountID = &accountID
		r.ResolvedModel = plan.ModelID
		r.Status = domain.IQTestStatusSuccess
		r.AutoScore = &score
		r.AutoVerdict = verdict
		r.FormatValid = true
		require.NoError(t, repo.FinishRun(ctx, r))
	}
	next := time.Now().Add(15 * time.Minute)
	degraded := func(r *domain.IQTestRun) bool {
		t.Helper()
		finish(r, 42, "degraded")
		snap := domain.IQQuarantineSnapshot{Policy: policy, Decision: *r.Decision, Prompt: *prompt, GroupName: "G", ScheduleName: plan.Name, ModelID: plan.ModelID, ResolvedModel: plan.ModelID, Score: 42}
		changed, err := repo.ApplyIQDecision(ctx, &domain.IQQuarantineDecision{Run: r, Snapshot: snap, Candidates: map[int64][][]int64{3: {{20}}}, Reason: "degraded", NextRunAt: &next}, nil)
		require.NoError(t, err)
		return changed
	}
	load := func(id int64) *domain.IQQuarantine {
		t.Helper()
		q, err := repo.GetIQQuarantine(ctx, id)
		require.NoError(t, err)
		return q
	}
	assertState := func(isolated bool, mailCount int) {
		t.Helper()
		var active, schedulable bool
		var count int
		require.NoError(t, db.QueryRowContext(ctx, `SELECT iq_quarantined,schedulable,(SELECT COUNT(*) FROM iq_quarantine_mail) FROM accounts WHERE id=10`).Scan(&active, &schedulable, &count))
		require.Equal(t, isolated, active)
		require.True(t, schedulable)
		require.Equal(t, mailCount, count)
	}
	start := func() *domain.IQQuarantine {
		t.Helper()
		r := scheduled()
		require.True(t, degraded(r))
		var id int64
		require.NoError(t, db.QueryRowContext(ctx, "SELECT id FROM iq_test_quarantines WHERE source_run_id=$1 AND status='active'", r.ID).Scan(&id))
		q := load(id)
		require.Equal(t, "pending", q.MailStatus)
		return q
	}
	claim := func(q *domain.IQQuarantine) *domain.IQTestRun {
		t.Helper()
		r := &domain.IQTestRun{TriggerSource: domain.IQTestTriggerRecovery, TargetType: domain.IQTestTargetAccount, GroupID: &plan.GroupID, AccountID: &accountID, PromptID: &promptID, PromptSnapshot: raw, RequestedModel: plan.ModelID, Decision: &domain.IQDecisionContext{QuarantineID: q.ID, UpstreamModel: plan.ModelID}}
		require.NoError(t, repo.ClaimIQRecovery(ctx, q, r, true, &next, ""))
		require.Positive(t, r.ID)
		return r
	}
	completeRecovery := func(q *domain.IQQuarantine, r *domain.IQTestRun, score float64, passed bool) {
		t.Helper()
		verdict := "normal"
		if !passed {
			verdict = "degraded"
		}
		finish(r, score, verdict)
		_, err := repo.ApplyIQDecision(ctx, &domain.IQQuarantineDecision{Run: r, Snapshot: q.Snapshot, Recovered: passed}, nil)
		require.NoError(t, err)
	}
	// A candidate may have become unavailable between scoring and the transaction.
	_, err = db.ExecContext(ctx, "UPDATE accounts SET schedulable=false WHERE id=20")
	require.NoError(t, err)
	require.False(t, degraded(scheduled()))
	assertState(false, 0)
	_, err = db.ExecContext(ctx, "UPDATE accounts SET schedulable=true WHERE id=20")
	require.NoError(t, err)

	first := start()
	assertState(true, 1)
	stop, err := repo.ClaimIQQuarantineMail(ctx)
	require.NoError(t, err)
	require.NotNil(t, stop)
	require.Equal(t, "quarantined", stop.Mail.Event)
	require.NoError(t, repo.FinishIQQuarantineMail(ctx, stop.ID, "sent", 0))
	completeRecovery(first, claim(first), 83, true)
	first = load(first.ID)
	require.Equal(t, 1, first.ConsecutivePasses)
	assertState(true, 1)
	completeRecovery(first, claim(first), 87, true)
	require.Equal(t, "released", load(first.ID).Status)
	assertState(false, 2)
	auto, err := repo.ClaimIQQuarantineMail(ctx)
	require.NoError(t, err)
	require.NotNil(t, auto)
	require.Equal(t, "released", auto.Mail.Event)
	require.False(t, auto.Mail.Manual)
	require.Equal(t, []float64{87, 83}, auto.Mail.Scores)
	require.NoError(t, repo.FinishIQQuarantineMail(ctx, auto.ID, "sent", 0))

	second := start()
	assertState(true, 3)
	late := claim(second)
	queued := scheduled()
	require.NoError(t, repo.OverrideIQAccount(ctx, accountID, 1, "release", nil, nil))
	require.NoError(t, repo.OverrideIQAccount(ctx, accountID, 1, "release", nil, nil))
	var auditCount int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM iq_test_quarantine_actions WHERE account_id=10 AND action='release'").Scan(&auditCount))
	require.Equal(t, 1, auditCount)
	assertState(false, 4)
	completeRecovery(second, late, 40, false)
	require.False(t, degraded(queued))
	assertState(false, 4)
	manual, err := repo.ClaimIQQuarantineMail(ctx)
	require.NoError(t, err)
	require.NotNil(t, manual)
	require.Equal(t, "released", manual.Mail.Event)
	require.True(t, manual.Mail.Manual)
	require.Equal(t, second.CycleID, manual.Mail.CycleID)
	require.NoError(t, repo.FinishIQQuarantineMail(ctx, manual.ID, "failed", 0))
	require.Equal(t, "failed", load(second.ID).MailStatus)
	require.NoError(t, repo.RetryIQQuarantineMail(ctx, second.ID))
	resent, err := repo.ClaimIQQuarantineMail(ctx)
	require.NoError(t, err)
	require.NotNil(t, resent)
	require.Equal(t, manual.ID, resent.ID)
	require.Equal(t, 1, resent.Attempts)
	require.NoError(t, repo.FinishIQQuarantineMail(ctx, resent.ID, "sent", 0))
	require.Equal(t, "sent", load(second.ID).MailStatus)
	assertState(false, 4)

	third := start()
	late = claim(third)
	id, err := repo.ChangeIQQuarantine(ctx, third.ID, 1, "pause")
	require.NoError(t, err)
	require.Equal(t, accountID, id)
	completeRecovery(third, late, 90, true)
	paused := load(third.ID)
	require.Equal(t, "paused", paused.Status)
	require.Zero(t, paused.ConsecutivePasses)
	require.Nil(t, paused.ActiveRunID)
	require.Nil(t, paused.NextRunAt)
	due, err := repo.IQDueRecoveries(ctx)
	require.NoError(t, err)
	require.Empty(t, due)
	_, err = repo.ChangeIQQuarantine(ctx, third.ID, 1, "resume")
	require.NoError(t, err)
	resumed := load(third.ID)
	require.Equal(t, "active", resumed.Status)
	require.NotNil(t, resumed.NextRunAt)
	require.Equal(t, 24*time.Hour, resumed.Deadline.Sub(*resumed.NextRunAt))
	due, err = repo.IQDueRecoveries(ctx)
	require.NoError(t, err)
	require.Equal(t, []int64{third.ID}, due)
	// Move the deadline back instead of sleeping. A future retest must not delay escalation.
	_, err = db.ExecContext(ctx, "UPDATE iq_test_quarantines SET deadline=now()-interval '1 minute',next_run_at=now()+interval '10 minutes' WHERE id=$1", third.ID)
	require.NoError(t, err)
	due, err = repo.IQDueRecoveries(ctx)
	require.NoError(t, err)
	require.Equal(t, []int64{third.ID}, due)
	require.NoError(t, repo.ClaimIQRecovery(ctx, load(third.ID), nil, false, nil, ""))
	expired := load(third.ID)
	require.Equal(t, "manual", expired.Status)
	require.Equal(t, "timeout", expired.Reason)
	require.Nil(t, expired.NextRunAt)
	assertState(true, 5)
	require.NoError(t, repo.OverrideIQAccount(ctx, accountID, 1, "hold", nil, nil))
	require.True(t, load(third.ID).ManualOverride)
	require.False(t, degraded(scheduled()))
	assertState(false, 6)
	held, err := repo.ClaimIQQuarantineMail(ctx)
	require.NoError(t, err)
	require.NotNil(t, held)
	require.Equal(t, "released", held.Mail.Event)
	require.Equal(t, third.CycleID, held.Mail.CycleID)
	require.True(t, held.Mail.Manual)
	require.NoError(t, repo.FinishIQQuarantineMail(ctx, held.ID, "sent", 0))
	queued = scheduled()
	require.NoError(t, repo.OverrideIQAccount(ctx, accountID, 1, "auto", nil, nil))
	require.False(t, load(third.ID).ManualOverride)
	require.False(t, degraded(queued))
	assertState(false, 6)
	fourth := start()
	assertState(true, 7)

	// A second plan hitting the same account has its own recovery progress,
	// but must not cause another suspension or an early release email.
	plan.Name = "Second plan"
	require.NoError(t, repo.CreateSchedule(ctx, &plan))
	require.False(t, degraded(scheduled()))
	items, total, err := repo.ListIQQuarantines(ctx, domain.IQQuarantineFilter{AccountID: accountID, Status: "active", Page: 1, PageSize: 10})
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.Len(t, items, 2)
	require.Equal(t, fourth.CycleID, items[0].CycleID)
	require.NotEqual(t, fourth.ID, items[0].ID)
	active := claim(fourth)
	other := &items[0]
	overlap := &domain.IQTestRun{AccountID: &accountID, Decision: &domain.IQDecisionContext{QuarantineID: other.ID}}
	require.ErrorIs(t, repo.ClaimIQRecovery(ctx, other, overlap, true, &next, ""), domain.ErrIQTestConflict)
	completeRecovery(fourth, active, 90, true)
	completeRecovery(fourth, claim(load(fourth.ID)), 86, true)
	require.Equal(t, "released", load(fourth.ID).Status)
	assertState(true, 7)
	late = claim(other)
	_, err = db.ExecContext(ctx, "UPDATE accounts SET schedulable=false WHERE id=10")
	require.NoError(t, err)
	completeRecovery(other, late, 95, true)
	require.Zero(t, load(other.ID).ConsecutivePasses)
	require.NoError(t, repo.OverrideIQAccount(ctx, accountID, 1, "release", nil, nil))
	released := load(other.ID)
	require.Equal(t, "released", released.Status)
	require.False(t, released.Schedulable, "IQ release must leave the manual stop intact")
	manual, err = repo.ClaimIQQuarantineMail(ctx)
	require.NoError(t, err)
	require.NotNil(t, manual)
	require.True(t, manual.Mail.Manual)
	require.Equal(t, fourth.CycleID, manual.Mail.CycleID)
	require.Equal(t, "released", manual.Mail.Event)
}

func TestIQQuarantineFlowGroupScopes(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	repo, prompt, plan := newIQFlowPlan(t, ctx)
	db := repo.db
	_, err := db.ExecContext(ctx, `INSERT INTO accounts(id,name) VALUES (30,'C');
 INSERT INTO groups(id,name) VALUES(4,'Other');
 INSERT INTO account_groups VALUES(10,4),(30,4)`)
	require.NoError(t, err)
	raw, err := json.Marshal(prompt)
	require.NoError(t, err)
	accountID := int64(10)
	next := time.Now().Add(-time.Minute)
	newDecision := func(group int64, global bool) *domain.IQQuarantineDecision {
		t.Helper()
		p := *plan.Quarantine
		p.AllowShared, p.RecoveryPasses = global, 1
		s := plan
		s.GroupID, s.Quarantine, s.Name = group, &p, fmt.Sprintf("Plan %d %v", group, global)
		require.NoError(t, repo.CreateSchedule(ctx, &s))
		due := time.Now()
		r := &domain.IQTestRun{TriggerSource: domain.IQTestTriggerScheduled, TargetType: domain.IQTestTargetGroup,
			ScheduleID: &s.ID, GroupID: &group, PromptID: &prompt.ID, PromptSnapshot: raw, RequestedModel: s.ModelID,
			Decision: &domain.IQDecisionContext{DueAt: &due, Revision: s.Revision, UpstreamModel: s.ModelID}}
		require.NoError(t, repo.CreateRun(ctx, r))
		r.AccountID, r.AutoScore, r.AutoVerdict = &accountID, new(0.0), "degraded"
		r.Status, r.FormatValid, r.ResolvedModel = domain.IQTestStatusSuccess, true, s.ModelID
		require.NoError(t, repo.FinishRun(ctx, r))
		candidates := map[int64][][]int64{3: {{20}}, 4: {{30}}}
		if !global {
			candidates = map[int64][][]int64{group: candidates[group]}
		}
		return &domain.IQQuarantineDecision{Run: r, Reason: "degraded", NextRunAt: &next, Candidates: candidates,
			Snapshot: domain.IQQuarantineSnapshot{Policy: p, Decision: *r.Decision, Prompt: *prompt, ModelID: s.ModelID, ResolvedModel: s.ModelID}}
	}
	fences := 0
	fence := func(_ context.Context, id int64) error {
		require.Equal(t, accountID, id)
		fences++
		return nil
	}
	apply := func(d *domain.IQQuarantineDecision, wantChange bool) {
		t.Helper()
		changed, err := repo.ApplyIQDecision(ctx, d, fence)
		require.NoError(t, err)
		require.Equal(t, wantChange, changed)
	}
	open := func(group int64, global bool) *domain.IQQuarantine {
		t.Helper()
		d := newDecision(group, global)
		apply(d, true)
		var id int64
		require.NoError(t, db.QueryRowContext(ctx, "SELECT id FROM iq_test_quarantines WHERE source_run_id=$1", d.Run.ID).Scan(&id))
		q, err := repo.GetIQQuarantine(ctx, id)
		require.NoError(t, err)
		require.Equal(t, global, q.Scope == domain.IQScopeAccount)
		return q
	}
	check := func(global bool, groups string, wantFences int) {
		t.Helper()
		var ok bool
		require.NoError(t, db.QueryRowContext(ctx, `SELECT iq_quarantined=$1 AND iq_quarantined_group_ids=$2::jsonb AND schedulable
 FROM accounts WHERE id=10`, global, groups).Scan(&ok))
		require.True(t, ok)
		require.Equal(t, wantFences, fences)
	}
	mail := func(q *domain.IQQuarantine, event string, manual bool) {
		t.Helper()
		item, err := repo.ClaimIQQuarantineMail(ctx)
		require.NoError(t, err)
		require.NotNil(t, item)
		require.Equal(t, q.Scope, item.Mail.Scope)
		require.Equal(t, q.GroupID, item.Mail.GroupID)
		require.Equal(t, q.CycleID, item.Mail.CycleID)
		require.Equal(t, event, item.Mail.Event)
		require.Equal(t, manual, item.Mail.Manual)
		require.NoError(t, repo.FinishIQQuarantineMail(ctx, item.ID, "sent", 0))
	}
	retest := func(q *domain.IQQuarantine) *domain.IQQuarantineDecision {
		t.Helper()
		r := &domain.IQTestRun{TriggerSource: domain.IQTestTriggerRecovery, TargetType: domain.IQTestTargetAccount,
			GroupID: &q.GroupID, AccountID: &accountID, PromptID: &prompt.ID, PromptSnapshot: raw, RequestedModel: plan.ModelID,
			Decision: &domain.IQDecisionContext{QuarantineID: q.ID, UpstreamModel: plan.ModelID}}
		require.NoError(t, repo.ClaimIQRecovery(ctx, q, r, false, &next, ""))
		r.Status, r.FormatValid, r.ResolvedModel = domain.IQTestStatusSuccess, true, plan.ModelID
		r.AutoScore, r.AutoVerdict = new(100.0), "excellent"
		require.NoError(t, repo.FinishRun(ctx, r))
		return &domain.IQQuarantineDecision{Run: r, Recovered: true, Snapshot: q.Snapshot}
	}

	a := open(3, false)
	check(false, "[3]", 1)
	b := open(4, false)
	check(false, "[3,4]", 2)
	require.NotEqual(t, a.CycleID, b.CycleID)
	mail(a, "quarantined", false)
	mail(b, "quarantined", false)
	due, err := repo.IQDueRecoveries(ctx)
	require.NoError(t, err)
	require.ElementsMatch(t, []int64{a.ID, b.ID}, due)
	apply(retest(a), true)
	check(false, "[4]", 3)
	mail(a, "released", false)

	// A manual B release invalidates B and global decisions already queued,
	// while a separate A decision remains eligible.
	lateB, lateA, lateAll := newDecision(4, false), newDecision(3, false), newDecision(3, true)
	lateRecovery := retest(b)
	for range 2 {
		require.NoError(t, repo.OverrideIQAccount(ctx, accountID, 1, "release", &b.GroupID, fence))
	}
	check(false, "[]", 4)
	mail(b, "released", true)
	apply(lateB, false)
	apply(lateAll, false)
	apply(lateRecovery, false)
	apply(lateA, true)
	check(false, "[3]", 5)
	global := open(4, true)
	check(true, "[3]", 6)
	require.NoError(t, repo.OverrideIQAccount(ctx, accountID, 1, "release", &a.GroupID, fence))
	check(true, "[]", 7)
	apply(retest(global), true)
	check(false, "[]", 8)

	// Account-level manual takeover releases all groups with one fence.
	open(3, false)
	open(4, false)
	require.NoError(t, repo.OverrideIQAccount(ctx, accountID, 1, "hold", nil, fence))
	check(false, "[]", 11)
	var releases int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT COUNT(*) FROM iq_quarantine_mail WHERE event='released'").Scan(&releases))
	require.Equal(t, 6, releases)
}

func TestIQQuarantineFlowConcurrentCapacity(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	repo, prompt, plan := newIQFlowPlan(t, ctx)
	plan.Quarantine.AllowShared = false
	raw, err := json.Marshal(prompt)
	require.NoError(t, err)
	next := time.Now().Add(15 * time.Minute)
	var jobs []*domain.IQQuarantineDecision
	for _, accountID := range []int64{10, 20} {
		due := time.Now().Add(-time.Duration(accountID) * time.Minute)
		score := 42.0
		run := &domain.IQTestRun{TriggerSource: domain.IQTestTriggerScheduled, TargetType: domain.IQTestTargetGroup, ScheduleID: &plan.ID, GroupID: &plan.GroupID, PromptID: &prompt.ID, PromptSnapshot: raw, RequestedModel: plan.ModelID, Decision: &domain.IQDecisionContext{DueAt: &due, Revision: plan.Revision, UpstreamModel: plan.ModelID}}
		require.NoError(t, repo.CreateRun(ctx, run))
		run.AccountID = &accountID
		run.AutoScore = &score
		run.Status = domain.IQTestStatusSuccess
		run.AutoVerdict = "degraded"
		run.FormatValid = true
		run.ResolvedModel = plan.ModelID
		require.NoError(t, repo.FinishRun(ctx, run))
		snap := domain.IQQuarantineSnapshot{Policy: *plan.Quarantine, Decision: *run.Decision, Prompt: *prompt, GroupName: "G", ScheduleName: plan.Name, ModelID: plan.ModelID, ResolvedModel: plan.ModelID, Score: score}
		other := int64(10)
		if accountID == 10 {
			other = 20
		}
		jobs = append(jobs, &domain.IQQuarantineDecision{Run: run, Snapshot: snap, Candidates: map[int64][][]int64{3: {{other}}}, Reason: "degraded", NextRunAt: &next})
	}
	type outcome struct {
		changed bool
		err     error
	}
	gate := make(chan struct{})
	results := make(chan outcome, len(jobs))
	for _, job := range jobs {
		go func(d *domain.IQQuarantineDecision) {
			<-gate
			changed, err := repo.ApplyIQDecision(ctx, d, nil)
			results <- outcome{changed, err}
		}(job)
	}
	close(gate)
	first, second := <-results, <-results
	require.NoError(t, first.err)
	require.NoError(t, second.err)
	require.NotEqual(t, first.changed, second.changed)
	var isolated, protected, mailCount int
	require.NoError(t, repo.db.QueryRowContext(ctx, `SELECT
 (SELECT count(*) FROM accounts WHERE NOT iq_quarantined AND iq_quarantined_group_ids='[3]'::jsonb),
 (SELECT count(*) FROM iq_test_quarantines WHERE status='observed' AND reason='capacity'),
 (SELECT count(*) FROM iq_quarantine_mail WHERE event='quarantined')`).Scan(&isolated, &protected, &mailCount))
	require.Equal(t, 1, isolated)
	require.Equal(t, 1, protected)
	require.Equal(t, 1, mailCount)
}

func TestIQQuarantineFlowBaseline(t *testing.T) {
	db := newIQFlowDatabase(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	repo := NewIQTestRepository(db)
	var promptID int64
	require.NoError(t, db.QueryRowContext(ctx, "SELECT MIN(id) FROM iq_test_prompts").Scan(&promptID))
	groupID := int64(3)
	finished := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	run := &domain.IQTestRun{ID: 99, TargetType: domain.IQTestTargetGroup, GroupID: &groupID, PromptID: &promptID, RequestedModel: "M", ResolvedModel: "upstream", FinishedAt: &finished, PromptSnapshot: json.RawMessage(`{"name":"Q"}`), Decision: &domain.IQDecisionContext{}}
	check := func(want bool) {
		t.Helper()
		got, err := repo.IQBaselineComparable(ctx, run)
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(ctx, query, args...)
		require.NoError(t, err)
	}
	// IDs 1–8 share a finish time, #9 is newer and #1 falls outside the seven-row window.
	exec(`INSERT INTO iq_test_runs(id,trigger_source,prompt_id,prompt_snapshot,target_type,group_id,requested_model,resolved_model,status,auto_score,finished_at)
 SELECT n,'scheduled',$1,'{"name":"Q"}','group',3,'M',CASE WHEN n IN (1,9) THEN 'other' ELSE 'upstream' END,
 'success',80+n,$2::timestamptz+CASE WHEN n=9 THEN interval '1 second' ELSE interval '0 seconds' END
 FROM generate_series(1,9) AS n`, promptID, finished)
	scores, err := repo.ListBaselineScores(ctx, run)
	require.NoError(t, err)
	require.Equal(t, []float64{88, 87, 86, 85, 84, 83, 82}, scores)
	check(true)
	exec("UPDATE iq_test_runs SET resolved_model='upstream' WHERE id=1")
	run.ID = 3
	check(false)
	run.ID = 4
	check(true)
	run.ID = 99
	run.PromptSnapshot = json.RawMessage(`{"name":"changed"}`)
	check(false)
	run.PromptSnapshot = json.RawMessage(`{"name":"Q"}`)
	exec("UPDATE iq_test_runs SET iq_rejudged=true WHERE id=2")
	check(false)
	exec("UPDATE iq_test_runs SET iq_rejudged=false, resolved_model='different' WHERE id=2")
	check(false)
	exec("UPDATE iq_test_runs SET resolved_model='upstream' WHERE id=2")
	run.Decision = &domain.IQDecisionContext{JudgeID: 11, JudgeModel: "judge", JudgeEffort: "high"}
	check(false)
	exec(`UPDATE iq_test_runs SET judge_status='completed',judge_score=90,iq_context='{"JudgeID":11,"JudgeModel":"judge","JudgeEffort":"high"}'`)
	check(true)
	exec("UPDATE iq_test_runs SET iq_context=NULL WHERE id=5")
	check(false)
	exec(`UPDATE iq_test_runs SET iq_context='{"JudgeID":11,"JudgeModel":"judge","JudgeEffort":"low"}' WHERE id=5`)
	check(false)
}
