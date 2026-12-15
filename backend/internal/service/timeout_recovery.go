package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"
)

// Reserve capacity for operators even when every automatic probe is waiting for
// its first output. Claim is the cross-instance per-case exclusion mechanism.
var (
	timeoutAutoSlots   = make(chan struct{}, 4)
	timeoutManualSlots = make(chan struct{}, 2)
)

func (s *TimeoutService) Start() {
	if s == nil || s.store == nil {
		return
	}
	if s.stop == nil {
		s.stop = make(chan struct{})
	}
	go func() {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go func() {
			select {
			case <-s.stop:
				cancel()
			case <-ctx.Done():
			}
		}()
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for ctx.Err() == nil {
			s.scanTimeoutRecoveries(ctx)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

func (s *TimeoutService) Stop() {
	if s == nil || s.stop == nil {
		return
	}
	select {
	case <-s.stop:
	default:
		close(s.stop)
	}
}

func (s *TimeoutService) scanTimeoutRecoveries(ctx context.Context) {
	free := cap(timeoutAutoSlots) - len(timeoutAutoSlots)
	if free == 0 {
		return
	}
	query, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ids, err := s.store.Due(query, free)
	if err != nil {
		if ctx.Err() == nil {
			slog.Warn("timeout recovery scan failed", "error", err)
		}
		return
	}
	for _, id := range ids {
		select {
		case timeoutAutoSlots <- struct{}{}:
			go func() {
				defer func() { <-timeoutAutoSlots }()
				err := s.runTimeoutRecovery(ctx, id, false, 0)
				if err != nil && !errors.Is(err, ErrTimeoutConflict) && ctx.Err() == nil {
					slog.Warn("timeout recovery failed", "case", id, "error", err)
				}
			}()
		default:
			return
		}
	}
}

func (s *TimeoutService) Retest(ctx context.Context, id, actor int64) error {
	if s == nil || s.store == nil {
		return ErrTimeoutNotFound
	}
	select {
	case timeoutManualSlots <- struct{}{}:
		defer func() { <-timeoutManualSlots }()
	default:
		return ErrTimeoutConflict
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-s.stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	return s.runTimeoutRecovery(ctx, id, true, actor)
}

func (s *TimeoutService) runTimeoutRecovery(ctx context.Context, id int64, manual bool, actor int64) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	select {
	case <-s.stop:
		return context.Canceled
	default:
	}
	c, err := s.store.Claim(ctx, id, manual)
	if err != nil {
		return err
	}
	// A due deadline can transition the case to manual inside Claim with no lease.
	if !manual && c != nil && c.Status == "manual" && c.Reason == "recovery_limit" {
		s.notify(ctx, c)
		return nil
	}
	if c == nil || c.Status == "released" || !manual && c.Status != "active" {
		return ErrTimeoutConflict
	}
	p, err := s.Policy(ctx, c.GroupID)
	if err != nil {
		return err
	}
	if !p.Allows(c.AccountID) || !manual && p.RecoveryMode != "auto" {
		return ErrTimeoutConflict
	}
	now := time.Now()
	e := TimeoutEvent{GroupID: c.GroupID, AccountID: c.AccountID, Revision: p.Revision, Model: c.Model, Effort: c.Effort, At: now, Kind: "blocked", RequestID: fmt.Sprintf("probe-%d-%d", c.ID, c.Version)}
	if manual {
		e.RequestID = fmt.Sprintf("manual-%d-%d-%d", actor, c.ID, c.Version)
	}
	deadline := c.StartedAt.Add(time.Duration(p.MaxMinutes) * time.Minute)
	cooldown := c.StartedAt.Add(time.Duration(p.CooldownMinutes) * time.Minute)
	var next time.Time
	if c.Status == "active" && p.RecoveryMode == "auto" {
		spec, parseErr := parseIQSchedule(p.RecoveryCron, iqScheduleLocation(s.cfg))
		if parseErr != nil {
			return ErrTimeoutInvalid
		}
		switch {
		case !manual && (!now.Before(deadline) || c.Probes >= p.MaxProbes):
			e.Kind, e.Reason = "manual", "recovery_limit"
		case !manual && now.Before(cooldown):
			e.Reason = "cooldown"
		default:
			s.executeTimeoutRecovery(ctx, c, p, &e, manual, deadline)
		}
		after := time.Now()
		if after.Before(cooldown) {
			after = cooldown.Add(-time.Nanosecond)
		}
		next = spec.Next(after.In(spec.Location))
	} else {
		s.executeTimeoutRecovery(ctx, c, p, &e, manual, deadline)
	}
	// Always settle a claimed slot, even if the caller went away. Finish checks
	// the claimed version under lock, so manual changes win over late results.
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if ctx.Err() != nil {
		e.Kind, e.Reason = "blocked", "cancelled"
	}
	updated, err := s.store.Finish(finish, *c, e, next)
	if err != nil {
		return err
	}
	if updated != nil && updated.Status != c.Status {
		s.notify(finish, updated)
	}
	return ctx.Err()
}

func (s *TimeoutService) executeTimeoutRecovery(ctx context.Context, c *TimeoutCase, p TimeoutPolicy, e *TimeoutEvent, manual bool, deadline time.Time) {
	account, blockers := s.timeoutRecoveryTarget(ctx, c)
	if slices.Contains(blockers, "model_changed") {
		e.Kind, e.Reason = "manual", "model_changed"
		return
	}
	if len(blockers) > 0 {
		e.Reason = blockers[0]
		return
	}
	if s.tester == nil || s.tester.httpUpstream == nil {
		e.Reason = "unavailable"
		return
	}
	slot, err := s.gateway.tryAcquireAccountSlot(ctx, account.ID, account.Concurrency)
	if err != nil || slot == nil || !slot.Acquired {
		e.Reason = "concurrency"
		return
	}
	defer slot.ReleaseFunc()
	current, err := s.store.Get(ctx, c.ID)
	if err != nil || current == nil || current.Status != c.Status || current.Version != c.Version {
		e.Reason = "state_changed"
		return
	}
	if !manual {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, deadline)
		defer cancel()
	}
	if ctx.Err() == nil {
		// The case records the requested model. Use the same canonical alias
		// as the gateway for the wire request and its cost estimate.
		if account.IsOpenAI() {
			e.Model = resolveOpenAIAccountUpstreamModelForRequest(account, c.Model, false)
		}
		s.probeTimeoutAccount(ctx, account, p, e)
	}
	if !manual && !time.Now().Before(deadline) {
		e.Kind, e.Reason = "manual", "recovery_limit"
	}
}

// Enrich includes other restrictions even after an operator releases a case.
// Older history may refer to a binding that has since been isolated again.
func (s *TimeoutService) Enrich(ctx context.Context, c *TimeoutCase) {
	if c == nil {
		return
	}
	_, c.Blockers = s.timeoutRecoveryTarget(ctx, c)
	if c.Status != "released" {
		c.Blockers = append(c.Blockers, "timeout")
	} else if blocked, err := s.Blocked(ctx, c.GroupID, c.AccountID); err != nil {
		c.Blockers = append(c.Blockers, "unavailable")
	} else if blocked {
		c.Blockers = append(c.Blockers, "timeout")
	}
	c.Schedulable = len(c.Blockers) == 0
}

func (s *TimeoutService) timeoutRecoveryTarget(ctx context.Context, c *TimeoutCase) (*Account, []string) {
	if s == nil || s.accounts == nil {
		return nil, []string{"unavailable"}
	}
	a, err := s.accounts.GetByID(ctx, c.AccountID)
	if err != nil || a == nil || a.ID != c.AccountID {
		return nil, []string{"account_unavailable"}
	}
	if !slices.Contains(a.GroupIDs, c.GroupID) {
		return nil, []string{"unbound"}
	}
	reasons := []string{}
	if !a.IsActive() {
		reasons = append(reasons, "inactive")
	}
	if !a.Schedulable {
		reasons = append(reasons, "manual")
	}
	if a.IsIQQuarantinedForGroup(c.GroupID) {
		reasons = append(reasons, "iq")
	}
	now := time.Now()
	if a.AutoPauseOnExpired && a.ExpiresAt != nil && !a.ExpiresAt.After(now) {
		reasons = append(reasons, "expired")
	}
	if a.IsRateLimited() || a.IsOverloaded() || a.TempUnschedulableUntil != nil && a.TempUnschedulableUntil.After(now) {
		reasons = append(reasons, "rate_limited")
	}
	if a.ProxyID != nil && (a.Proxy == nil || a.Proxy.ID != *a.ProxyID || !a.Proxy.IsActive()) {
		reasons = append(reasons, "proxy_unavailable")
	}
	if s.gateway == nil || s.gateway.groupRepo == nil {
		return nil, append(reasons, "unavailable")
	}
	g := s.gateway
	ctx, group, platform, model, err := g.iqTestGroupModel(ctx, c.GroupID, c.Model)
	if err != nil || group == nil || group.ID != c.GroupID {
		return nil, append(reasons, "group_unavailable")
	}
	if group.RequirePrivacySet && !a.IsPrivacySet() || group.RequireOAuthOnly && a.Type == AccountTypeAPIKey ||
		g.isUpstreamModelRestrictedByChannel(ctx, c.GroupID, a, model) {
		reasons = append(reasons, "group_restricted")
	}
	if g.channelService != nil {
		model = g.channelService.ResolveChannelMapping(ctx, c.GroupID, model).MappedModel
	}
	if platform != a.Platform || !a.IsOpenAI() && !a.IsAnthropic() ||
		!a.IsOAuth() && a.Type != AccountTypeAPIKey || a.IsOpenAIAgentIdentity() || isOpenAIImageModel(model) ||
		a.IsOpenAI() && !a.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityChatCompletions) {
		reasons = append(reasons, "unsupported_route")
	}
	// Distinguish mutable channel/account mappings from built-in Codex
	// normalization. Passthrough requests skip account model mapping.
	mapped := model
	if a.IsOpenAI() && !a.IsOpenAIPassthroughEnabled() || a.IsAnthropic() && a.Type == AccountTypeAPIKey {
		mapped = a.GetMappedModel(model)
	}
	if model == "" || !a.IsModelSupported(model) || mapped != c.Model || model != c.Model {
		reasons = append(reasons, "model_changed")
	}
	ctx = withOpenAIQuotaAutoPauseSettings(ctx, s.settings.GetOpenAIQuotaAutoPauseSettings(ctx))
	quotaPaused, _ := shouldAutoPauseOpenAIAccountByQuota(ctx, a)
	thresholds := s.settings.GetAccountSchedulingThresholds(ctx)
	if quotaPaused || !g.isAccountSchedulableForQuota(a) || !g.iqTestHasQuota(ctx, a) ||
		EvaluateAccountSchedulingThreshold(a, thresholds, now).ShouldPause ||
		isAnthropicFableModel(model) && evaluateAnthropicFableSchedulingThreshold(a, thresholds, now).ShouldPause {
		reasons = append(reasons, "quota")
	}
	if !g.isAccountSchedulableForRPM(ctx, a, false) || a.IsSchedulable() && !a.IsSchedulableForModelWithContext(ctx, model) {
		reasons = append(reasons, "rate_limited")
	}
	if len(reasons) == 0 && !a.IsSchedulable() {
		reasons = append(reasons, "unavailable")
	}
	return a, reasons
}
