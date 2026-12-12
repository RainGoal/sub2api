package service

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
)

func (s *IQTestService) scanIQRecoveries(ctx context.Context) {
	store, ok := s.IQTestRepository.(iqQuarantineStore)
	if !ok || s.checkIQTestEnabled(ctx) != nil {
		return
	}
	pending, err := store.IQPendingDecisions(ctx)
	if err != nil {
		logger.LegacyPrintf("service.iq_test", "Pending decisions: %v", err)
		return
	}
	for _, id := range pending {
		if ctx.Err() != nil {
			return
		}
		s.processIQDecision(id)
	}
	ids, err := store.IQDueRecoveries(ctx)
	if err != nil {
		logger.LegacyPrintf("service.iq_test", "Due IQ recoveries: %v", err)
		return
	}
	for _, id := range ids {
		// Leave at least one slot for operator requests and regular schedules.
		if ctx.Err() != nil || len(s.slots) >= cap(s.slots)-1 {
			return
		}
		_, err := s.startIQRecovery(ctx, id, false)
		if errors.Is(err, errIQBusy) {
			return
		}
		if err != nil && !errors.Is(err, domain.ErrIQTestConflict) {
			logger.LegacyPrintf("service.iq_test", "Start IQ recovery %d: %v", id, err)
		}
	}
}

func (s *IQTestService) RetestIQQuarantine(ctx context.Context, id int64) (*domain.IQTestRun, error) {
	return s.startIQRecovery(ctx, id, true)
}

func (s *IQTestService) startIQRecovery(ctx context.Context, id int64, manual bool) (*domain.IQTestRun, error) {
	store, ok := s.IQTestRepository.(iqQuarantineStore)
	if !ok {
		return nil, domain.ErrIQTestConflict
	}
	if !s.tryIQSlot() {
		return nil, errIQBusy
	}
	accepted := false
	defer func() {
		if !accepted {
			s.releaseIQSlot()
		}
	}()
	ctx, cancel := s.iqRunSetupContext(ctx)
	defer cancel()
	if err := s.checkIQTestEnabled(ctx); err != nil {
		return nil, err
	}
	q, err := store.GetIQQuarantine(ctx, id)
	if err != nil {
		return nil, err
	}
	if q.Status != "active" && (!manual || q.Status != "paused" && q.Status != "manual") {
		return nil, domain.ErrIQTestConflict
	}
	spec, err := parseIQSchedule(q.RecoveryCron, s.scheduleLocation)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	next := nextIQScheduleRun(spec, now)
	if !manual && !q.Deadline.After(now) {
		return nil, store.ClaimIQRecovery(ctx, q, nil, false, next, "timeout")
	}
	account, reason := s.iqRecoveryAccount(ctx, q)
	if reason != "" {
		if manual {
			return nil, domain.ErrIQTestConflict
		}
		return nil, store.ClaimIQRecovery(ctx, q, nil, false, next, reason)
	}
	d := q.Snapshot.Decision
	d.DueAt, d.QuarantineID = nil, q.ID
	p := q.Snapshot.Prompt
	run := &domain.IQTestRun{TriggerSource: domain.IQTestTriggerRecovery, TargetType: domain.IQTestTargetAccount, GroupID: &q.GroupID, RequestedModel: q.ModelID, BaselineScore: q.BaselineScore, Decision: &d}
	if err = prepareIQRunRecord(run, account, &p); err != nil {
		return nil, err
	}
	if err = store.ClaimIQRecovery(ctx, q, run, manual, next, ""); err != nil {
		return nil, err
	}
	if run.ID == 0 {
		return nil, nil
	}
	accepted = true
	task := s.startIQRunTask(*run, func(workCtx context.Context, _ func(TestEvent)) (*domain.IQTestRun, error) {
		return s.executeAndSaveIQRun(workCtx, run, []*Account{account}, d.UpstreamModel, &p, nil)
	})
	return &task.Initial, nil
}

// Reuse explicit batch selection for group membership and channel rules. Only the IQ
// block may be bypassed, on this private account copy, never on a cached account.
func (s *IQTestService) iqRecoveryAccount(ctx context.Context, q *domain.IQQuarantine) (*Account, string) {
	flags, err := s.settings.GetIQTestSettings(ctx)
	if err != nil || !flags.Enabled || q.Snapshot.Prompt.JudgeEnabled && !iqJudgeMatches(&q.Snapshot.Decision, flags) {
		return nil, "unavailable"
	}
	prompt, err := s.GetPrompt(ctx, q.PromptID)
	if err != nil || !prompt.Enabled {
		return nil, "unavailable"
	}
	accounts, model, err := s.iqBatchAccounts(ctx, IQTestBatchRequest{IQTestRequest: IQTestRequest{GroupID: q.GroupID, ModelID: q.ModelID}, AccountIDs: []int64{q.AccountID}})
	if err != nil || len(accounts) != 1 {
		return nil, "unavailable"
	}
	if model != q.Snapshot.Decision.UpstreamModel {
		return nil, "model_changed"
	}
	a := *accounts[0]
	blocked := a.IQQuarantined
	if q.Scope == domain.IQScopeGroup {
		blocked = slices.Contains(a.IQQuarantinedGroupIDs, q.GroupID)
	}
	if !blocked || a.IQManualOverride {
		return nil, "blocked"
	}
	// Only the private copy for this targeted recovery bypasses IQ blocks.
	a.IQQuarantined = false
	a.IQQuarantinedGroupIDs = nil
	thresholds := s.settings.GetAccountSchedulingThresholds(ctx)
	now := time.Now()
	if !a.IsSchedulableForModelWithContext(ctx, model) || !s.gateway.isAccountSchedulableForQuota(&a) ||
		!s.gateway.isAccountSchedulableForRPM(ctx, &a, false) || !s.gateway.iqTestHasQuota(ctx, &a) ||
		EvaluateAccountSchedulingThreshold(&a, thresholds, now).ShouldPause ||
		isAnthropicFableModel(model) && evaluateAnthropicFableSchedulingThreshold(&a, thresholds, now).ShouldPause {
		return nil, "blocked"
	}
	return &a, ""
}

func (s *IQTestService) ListIQQuarantines(ctx context.Context, f domain.IQQuarantineFilter) ([]domain.IQQuarantine, int64, error) {
	if !slices.Contains([]string{"", "active", "manual", "paused", "released", "observed"}, f.Status) {
		return nil, 0, iqTestBadRequest("Invalid IQ quarantine status")
	}
	store, ok := s.IQTestRepository.(iqQuarantineStore)
	if !ok {
		return nil, 0, domain.ErrIQTestConflict
	}
	rows, total, err := store.ListIQQuarantines(ctx, f)
	if err != nil || len(rows) == 0 {
		return rows, total, err
	}
	ids := make([]int64, 0, len(rows))
	for _, q := range rows {
		if !slices.Contains(ids, q.AccountID) {
			ids = append(ids, q.AccountID)
		}
	}
	accounts, err := s.accounts.GetByIDs(ctx, ids)
	if err != nil {
		return nil, 0, err
	}
	for i := range rows {
		for _, a := range accounts {
			if a.ID == rows[i].AccountID {
				rows[i].EffectiveSchedulable = iqSchedulableInGroup(a, rows[i].GroupID)
				if rows[i].Scope == domain.IQScopeGroup {
					rows[i].AffectedGroupIDs = []int64{rows[i].GroupID}
				} else {
					rows[i].AffectedGroupIDs = append([]int64{}, a.GroupIDs...)
				}
				break
			}
		}
	}
	return rows, total, nil
}

func (s *IQTestService) ChangeIQQuarantine(ctx context.Context, id, actor int64, action string) error {
	if action != "pause" && action != "resume" {
		return iqTestBadRequest("Invalid IQ quarantine action")
	}
	store, ok := s.IQTestRepository.(iqQuarantineStore)
	if !ok {
		return domain.ErrIQTestConflict
	}
	_, err := store.ChangeIQQuarantine(ctx, id, actor, action)
	return err
}

func iqSchedulableInGroup(a *Account, groupID int64) bool {
	return slices.Contains(a.GroupIDs, groupID) && a.IsSchedulable() && !a.IsIQQuarantinedForGroup(groupID)
}

func (s *IQTestService) OverrideIQAccount(ctx context.Context, id, actor int64, action string, groupID *int64) (*bool, error) {
	if !slices.Contains([]string{"release", "auto", "hold"}, action) || groupID != nil && (*groupID <= 0 || action != "release") {
		return nil, iqTestBadRequest("Invalid IQ account action")
	}
	store, ok := s.IQTestRepository.(iqQuarantineStore)
	if !ok {
		return nil, domain.ErrIQTestConflict
	}
	if err := store.OverrideIQAccount(ctx, id, actor, action, groupID, s.fenceIQAccount); err != nil {
		return nil, err
	}
	s.refreshIQAccount(ctx, id)
	// The override is already committed. A failed readback means unknown eligibility.
	accounts, err := s.accounts.GetByIDs(ctx, []int64{id})
	if err != nil || len(accounts) != 1 {
		return nil, nil
	}
	if groupID != nil {
		return new(iqSchedulableInGroup(accounts[0], *groupID)), nil
	}
	return new(accounts[0].IsSchedulable()), nil
}
