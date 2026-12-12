package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestIQQuarantinePolicyValidation(t *testing.T) {
	s, _, _ := makeIQScheduleTestService()
	defer s.Stop()
	policy := &domain.IQQuarantinePolicy{}
	require.NoError(t, s.validateIQPolicy(t.Context(), policy))
	require.Equal(t, domain.IQQuarantinePolicy{Mode: "off", MinAvailable: 1, RecoveryPasses: 2, RecoveryCron: "*/15 * * * *"}, *policy)
	for _, p := range []domain.IQQuarantinePolicy{
		{Mode: "unknown"}, {MinAvailable: -1}, {RecoveryPasses: 6}, {RecoveryCron: "60 * * * *"}, {RecoveryCron: "0 1 31 2 *"},
		{Mode: "auto", NotifyReleased: true}, {Emails: []string{"invalid"}}, {Emails: []string{"a@example.test\n"}},
	} {
		require.Error(t, s.validateIQPolicy(t.Context(), &p))
	}
	p := domain.IQQuarantinePolicy{Mode: "auto", RecoveryCron: "*/5 * * * *", NotifyQuarantined: true, Emails: []string{" a@example.test ", "A@example.test"}}
	require.NoError(t, s.validateIQPolicy(t.Context(), &p))
	require.Equal(t, "*/5 * * * *", p.RecoveryCron)
	require.Equal(t, []string{"a@example.test"}, p.Emails)
}

func TestIQQuarantineZeroRequiresTrustedScore(t *testing.T) {
	prompt := domain.IQTestPrompt{JudgeEnabled: true, PassScore: 60}
	r := domain.IQTestRun{Decision: &domain.IQDecisionContext{JudgeID: 9}, AccountID: new(int64(1)), Status: "success",
		FormatValid: true, AutoScore: new(0.0), JudgeScore: new(0.0), JudgeStatus: "completed"}
	setIQAutoVerdict(&r, &prompt)
	require.Equal(t, "degraded", r.AutoVerdict)
	require.True(t, iqReliableScore(&r, &prompt))
	r.JudgeStatus = "failed"
	require.False(t, iqReliableScore(&r, &prompt))
	r.JudgeStatus = "skipped"
	prompt.JudgeEnabled = false
	require.False(t, iqReliableScore(&r, &prompt))
	prompt.ValidationRules = json.RawMessage(`{"must_contain_all":["correct"]}`)
	require.True(t, iqReliableScore(&r, &prompt))
	r.FormatValid = false
	require.False(t, iqReliableScore(&r, &prompt))
	r.Status, r.FormatValid = "timeout", true
	require.False(t, iqReliableScore(&r, &prompt))
}

func TestIQQuarantineScoringTrust(t *testing.T) {
	snap := domain.IQQuarantineSnapshot{Prompt: domain.IQTestPrompt{PassScore: 60, JudgeEnabled: true}, ResolvedModel: "m", BaselineScore: new(90.0)}
	r := domain.IQTestRun{Decision: &domain.IQDecisionContext{JudgeID: 9}, AccountID: new(int64(1)), Status: "success", AutoScore: new(70.0), AutoVerdict: "normal", FormatValid: true, ResolvedModel: "m", JudgeScore: new(70.0), JudgeStatus: "completed"}
	require.False(t, iqRecoveryPassed(&r, &snap), "70 is still 20 below the frozen baseline")
	r.AutoScore = new(71.0)
	require.True(t, iqRecoveryPassed(&r, &snap))
	for _, state := range []string{"pending", "running", "failed", "skipped"} {
		r.JudgeStatus = state
		require.False(t, iqRecoveryPassed(&r, &snap))
	}
	r.JudgeStatus = "completed"
	r.Decision.JudgeID = 1
	require.False(t, iqRecoveryPassed(&r, &snap), "self-judging")
	r.Decision.JudgeID = 9
	r.AdminVerdict = "normal"
	require.False(t, iqRecoveryPassed(&r, &snap), "human review cannot substitute for a fresh result")
	r.AdminVerdict = ""
	r.ResolvedModel = "other"
	require.False(t, iqRecoveryPassed(&r, &snap))
	r.ResolvedModel = "m"
	snap.Prompt.JudgeEnabled = false
	r.JudgeStatus = "skipped"
	require.False(t, iqRecoveryPassed(&r, &snap), "no rules")
	snap.Prompt.ValidationRules = json.RawMessage(`{"must_contain_all":["correct"]}`)
	require.True(t, iqRecoveryPassed(&r, &snap))
}

type iqDecisionStoreFake struct {
	*iqScheduleTestRepo
	iqQuarantineStore
	decisions  []domain.IQQuarantineDecision
	historyErr error
}

func (s *iqDecisionStoreFake) ListBaselineScores(context.Context, *domain.IQTestRun) ([]float64, error) {
	return nil, s.historyErr
}

func (s *iqDecisionStoreFake) GetRun(_ context.Context, id int64) (*domain.IQTestRun, error) {
	item := s.runs[id-1]
	return &item, nil
}
func (s *iqDecisionStoreFake) IQDecisionContext(_ context.Context, id int64) (*domain.IQDecisionContext, error) {
	return s.runs[id-1].Decision, nil
}
func (s *iqDecisionStoreFake) ApplyIQDecision(_ context.Context, d *domain.IQQuarantineDecision, _ func(context.Context, int64) error) (bool, error) {
	s.decisions = append(s.decisions, *d)
	return false, nil
}

type iqAccountPicker struct{ iqBatchTestAccounts }

func (a iqAccountPicker) GetByID(_ context.Context, id int64) (*Account, error) {
	for i := range a.accounts {
		if a.accounts[i].ID == id {
			return &a.accounts[i], nil
		}
	}
	return nil, ErrAccountNotFound
}

func TestIQQuarantineOnlyAutomaticFinalAccount(t *testing.T) {
	for _, tc := range []struct {
		mode    string
		manual  bool
		minimum int
		reason  string
		third   bool
	}{
		{"auto", true, 1, "", true}, {"off", false, 1, "", true}, {"auto", false, 1, "degraded", true},
		{"observe", false, 1, "observe", true}, {"auto", false, 2, "capacity", true}, {"auto", false, 1, "capacity", false},
	} {
		svc, repo, _ := makeIQScheduleTestService()
		store := &iqDecisionStoreFake{iqScheduleTestRepo: repo}
		svc.IQTestRepository = store
		accounts, ok := svc.accounts.(iqBatchTestAccounts)
		require.True(t, ok)
		accounts.accounts[1].GroupIDs = []int64{repo.plan.GroupID, 43}
		if tc.third {
			backup := accounts.accounts[1]
			backup.ID, backup.Priority = 3, 3
			accounts.accounts = append(accounts.accounts, backup)
		}
		svc.gateway.accountRepo = accounts
		svc.accounts = iqAccountPicker{accounts}
		repo.plan.Quarantine = &domain.IQQuarantinePolicy{Mode: tc.mode, MinAvailable: tc.minimum, RecoveryCron: "*/15 * * * *", RecoveryPasses: 2}
		repo.prompt.ValidationRules = json.RawMessage(`{"must_contain_all":["correct"]}`)
		repo.prompt.PassScore = 60
		svc.executor = iqTestExecutionFunc(func(id int64) (IQTestExecution, error) {
			if id == 1 {
				return IQTestExecution{}, errors.New("upstream error")
			}
			return IQTestExecution{ResponseText: "wrong", ResolvedModel: "model"}, nil
		})
		now := time.Now()
		due := &now
		if tc.manual {
			due = nil
		}
		_, err := svc.runIQSchedule(t.Context(), repo.plan.ID, due)
		svc.Stop()
		require.NoError(t, err)
		if tc.reason == "" {
			require.Empty(t, store.decisions)
			continue
		}
		require.Len(t, store.decisions, 1)
		d := store.decisions[0]
		require.Zero(t, *d.Run.AutoScore)
		require.Equal(t, "degraded", d.Run.AutoVerdict)
		require.NotContains(t, d.Candidates, int64(43))
		require.Equal(t, tc.reason, d.Reason)
		require.EqualValues(t, 2, *d.Run.AccountID)
		if tc.third {
			require.Equal(t, [][]int64{{3}}, d.Candidates[repo.plan.GroupID])
		} else {
			require.Equal(t, 0, *d.Snapshot.SpareCount, "failed first choice cannot provide spare capacity")
		}
		require.Equal(t, tc.reason == "degraded", d.NextRunAt != nil)
	}
}

type iqRecoveryCronStore struct {
	*iqDecisionStoreFake
	q domain.IQQuarantine
}

func (s *iqRecoveryCronStore) GetIQQuarantine(context.Context, int64) (*domain.IQQuarantine, error) {
	return &s.q, nil
}

func (s *iqRecoveryCronStore) ClaimIQRecovery(ctx context.Context, q *domain.IQQuarantine, run *domain.IQTestRun, _ bool, next *time.Time, _ string) error {
	q.NextRunAt = next
	return s.CreateRun(ctx, run)
}

func TestIQQuarantineFiveMinuteRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		svc, repo, _ := makeIQScheduleTestService()
		defer svc.Stop()
		accounts, ok := svc.accounts.(iqBatchTestAccounts)
		require.True(t, ok)
		accounts.accounts[0].IQQuarantinedGroupIDs = []int64{repo.plan.GroupID}
		now := time.Now()
		store := &iqRecoveryCronStore{iqDecisionStoreFake: &iqDecisionStoreFake{iqScheduleTestRepo: repo},
			q: domain.IQQuarantine{ID: 8, Scope: domain.IQScopeGroup, Status: "active", AccountID: accounts.accounts[0].ID, GroupID: repo.plan.GroupID,
				PromptID: repo.prompt.ID, ModelID: repo.plan.ModelID, RecoveryCron: "*/5 * * * *", Deadline: now.Add(time.Hour),
				Snapshot: domain.IQQuarantineSnapshot{Prompt: repo.prompt, Decision: domain.IQDecisionContext{UpstreamModel: repo.plan.ModelID}}}}
		svc.IQTestRepository = store
		run, err := svc.startIQRecovery(t.Context(), store.q.ID, false)
		require.NoError(t, err)
		require.NotNil(t, run)
		synctest.Wait()
		require.NotNil(t, store.q.NextRunAt)
		require.True(t, store.q.NextRunAt.Equal(now.Truncate(5*time.Minute).Add(5*time.Minute)))
	})
}

func TestIQQuarantineRecoveryRespectsOtherRestrictions(t *testing.T) {
	svc, repo, _ := makeIQScheduleTestService()
	defer svc.Stop()
	accs, ok := svc.accounts.(iqBatchTestAccounts)
	require.True(t, ok)
	account := &accs.accounts[0]
	account.IQQuarantined = true
	q := domain.IQQuarantine{AccountID: account.ID, GroupID: repo.plan.GroupID, PromptID: repo.plan.PromptID, ModelID: repo.plan.ModelID,
		Snapshot: domain.IQQuarantineSnapshot{Decision: domain.IQDecisionContext{UpstreamModel: repo.plan.ModelID}}}
	target, why := svc.iqRecoveryAccount(t.Context(), &q)
	require.Empty(t, why)
	require.Equal(t, account.ID, target.ID)
	require.True(t, account.IQQuarantined)
	q.Scope = domain.IQScopeGroup
	account.IQQuarantined = false
	account.IQQuarantinedGroupIDs = []int64{43}
	_, why = svc.iqRecoveryAccount(t.Context(), &q)
	require.Equal(t, "blocked", why, "a different group's block does not enable this retest")
	account.IQQuarantinedGroupIDs = append(account.IQQuarantinedGroupIDs, q.GroupID)
	target, why = svc.iqRecoveryAccount(t.Context(), &q)
	require.Empty(t, why)
	require.False(t, target.IsIQQuarantinedForGroup(q.GroupID))
	require.True(t, account.IsIQQuarantinedForGroup(q.GroupID))
	account.Schedulable = false
	_, why = svc.iqRecoveryAccount(t.Context(), &q)
	require.Equal(t, "blocked", why)
	account.Schedulable = true
	account.RateLimitResetAt = new(time.Now().Add(time.Hour))
	_, why = svc.iqRecoveryAccount(t.Context(), &q)
	require.Equal(t, "blocked", why)
	account.RateLimitResetAt = nil
	q.Snapshot.Decision.UpstreamModel = "old"
	_, why = svc.iqRecoveryAccount(t.Context(), &q)
	require.Equal(t, "model_changed", why)
}

func TestIQQuarantineMissingBaselineRetries(t *testing.T) {
	svc, repo, _ := makeIQScheduleTestService()
	defer svc.Stop()
	store := &iqDecisionStoreFake{iqScheduleTestRepo: repo, historyErr: errors.New("history unavailable")}
	svc.IQTestRepository = store
	accounts, ok := svc.accounts.(iqBatchTestAccounts)
	require.True(t, ok)
	svc.accounts = iqAccountPicker{accounts}
	repo.plan.Quarantine = &domain.IQQuarantinePolicy{Mode: "auto", MinAvailable: 1, RecoveryCron: "*/15 * * * *", RecoveryPasses: 2}
	repo.prompt.ValidationRules = json.RawMessage(`{"must_contain_all":["correct"],"min_output_chars":1}`)
	repo.prompt.PassScore = 60
	snapshot, err := json.Marshal(repo.prompt)
	require.NoError(t, err)
	now := time.Now()
	repo.runs = []domain.IQTestRun{{
		ID: 1, TriggerSource: domain.IQTestTriggerScheduled, TargetType: domain.IQTestTargetGroup, Status: "success",
		ScheduleID: &repo.plan.ID, GroupID: &repo.plan.GroupID, PromptID: &repo.prompt.ID, AccountID: new(int64(1)),
		PromptSnapshot: snapshot, RequestedModel: repo.plan.ModelID, FormatValid: true, FinishedAt: &now,
		AutoVerdict: "degraded", AutoScore: new(40.0), JudgeStatus: "skipped",
		Decision: &domain.IQDecisionContext{DueAt: &now, UpstreamModel: repo.plan.ModelID, FirstAccountID: 1},
	}}
	require.ErrorIs(t, svc.decideIQRun(t.Context(), store, 1), store.historyErr)
	require.Empty(t, store.decisions)
	store.historyErr = nil
	require.NoError(t, svc.decideIQRun(t.Context(), store, 1))
	require.Len(t, store.decisions, 1)
	require.Equal(t, "degraded", store.decisions[0].Reason)
}

func TestIQQuarantineProtectsOtherModels(t *testing.T) {
	svc, repo, _ := makeIQScheduleTestService()
	defer svc.Stop()
	g, err := svc.gateway.groupRepo.GetByIDLite(t.Context(), repo.plan.GroupID)
	require.NoError(t, err)
	g.ModelAllowlist = GroupModelAllowlist{Enabled: true, Models: []string{repo.plan.ModelID, "claude-opus-4-6"}}
	accounts, ok := svc.accounts.(iqBatchTestAccounts)
	require.True(t, ok)
	accounts.accounts[1].Credentials = map[string]any{"model_mapping": map[string]any{repo.plan.ModelID: repo.plan.ModelID}}
	check := func() *domain.IQQuarantineDecision {
		return &domain.IQQuarantineDecision{
			Run:        &domain.IQTestRun{GroupID: &g.ID, RequestedModel: repo.plan.ModelID, Decision: &domain.IQDecisionContext{FirstAccountID: 1, UpstreamModel: repo.plan.ModelID}},
			Snapshot:   domain.IQQuarantineSnapshot{Policy: domain.IQQuarantinePolicy{MinAvailable: 1}},
			Candidates: map[int64][][]int64{},
		}
	}
	target := &accounts.accounts[0]
	d := check()
	require.Equal(t, "capacity", svc.iqGroupCapacity(t.Context(), g, target, nil, d))
	require.Equal(t, 0, *d.Snapshot.SpareCount)
	peer := *target
	peer.ID = 3
	peer.Credentials = map[string]any{"model_mapping": map[string]any{"claude-opus-4-6": "claude-opus-4-6"}}
	accounts.accounts = append(accounts.accounts, peer)
	svc.gateway.accountRepo = accounts
	d = check()
	require.Empty(t, svc.iqGroupCapacity(t.Context(), g, target, nil, d))
	require.Equal(t, [][]int64{{2}, {3}}, d.Candidates[g.ID])
	g.ModelRoutingEnabled = true
	g.ModelRouting = map[string][]int64{"claude-opus-4-6": {1}}
	require.Equal(t, "capacity", svc.iqGroupCapacity(t.Context(), g, target, nil, check()))
}
