package service

import (
	"context"
	"sort"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
)

const monitorProbePoolReadTimeout = 500 * time.Millisecond

func (s *GatewayService) captureMonitorProbePool(ctx context.Context, groupID *int64, group *Group, model string) {
	trace := ProbeTraceFromContext(ctx)
	if trace == nil || trace.HasPool() || s.accountRepo == nil {
		return
	}
	ctx, platform, forced, err := s.resolvePlatform(ctx, groupID, group, model)
	if err != nil {
		return
	}
	mixed := !forced && (platform == PlatformAnthropic || platform == PlatformGemini)
	simple := s.cfg != nil && s.cfg.RunMode == config.RunModeSimple
	captureMonitorProbePool(ctx, trace, s.accountRepo, groupID, platform, model, mixed, simple, func(account *Account) bool {
		return model == "" || s.isModelSupportedByAccountWithContext(ctx, account, model)
	})
}

func (s *OpenAIGatewayService) captureMonitorProbePool(ctx context.Context, groupID *int64, platform, model string, compact bool) {
	trace := ProbeTraceFromContext(ctx)
	if trace == nil || trace.HasPool() || s.accountRepo == nil {
		return
	}
	simple := s.cfg != nil && s.cfg.RunMode == config.RunModeSimple
	captureMonitorProbePool(ctx, trace, s.accountRepo, groupID, platform, model, false, simple, func(account *Account) bool {
		if source, ok := CompositeRouteSourceFromContext(ctx); ok && source == CompositeRouteSourceAccount {
			if publicModel, ok := RequestedPublicModelFromContext(ctx); ok && !explicitModelMappingClaims(*account, publicModel) {
				return false
			}
		}
		return model == "" || supportsOpenAIRequestModel(account, model, compact)
	})
}

func captureMonitorProbePool(ctx context.Context, trace *ProbeTraceCollector, repo AccountRepository, groupID *int64, platform, model string, mixed, simple bool, supportsModel func(*Account) bool) {
	readCtx, cancel := context.WithTimeout(ctx, monitorProbePoolReadTimeout)
	defer cancel()
	platformFilter := platform
	if mixed {
		platformFilter = ""
	}
	groupFilter := AccountListGroupUngrouped
	switch {
	case groupID != nil && (mixed || !simple):
		groupFilter = *groupID
	case simple:
		groupFilter = 0
	}
	accounts, err := repo.ListAllWithFilters(readCtx, platformFilter, "", "", "", groupFilter, "")
	if err != nil {
		return
	}

	group := derefGroupID(groupID)
	sort.Slice(accounts, func(i, j int) bool { return accounts[i].ID < accounts[j].ID })
	pool := MonitorProbePoolSnapshot{}
	var eligible []MonitorProbeAccount
	for i := range accounts {
		account := &accounts[i]
		mixedAntigravity := mixed && account.Platform == PlatformAntigravity && account.IsMixedSchedulingEnabled()
		if account.Platform != platform && !mixedAntigravity {
			continue
		}
		pool.TotalAccounts++
		if account.IsSchedulable() && !account.IsIQQuarantinedForGroup(group) {
			pool.SchedulableAccounts++
		}
		supported := supportsModel(account)
		if supported && account.IsActive() && account.Schedulable && !account.IsIQQuarantinedForGroup(group) {
			pool.ModelSupportedAccounts++
		}
		reason := monitorProbePoolAccountReason(ctx, account, model, supported)
		if account.IsIQQuarantinedForGroup(group) {
			reason = "disabled"
		}
		switch reason {
		case "disabled":
			appendMonitorProbePoolEntry(&pool.FilteredDisabled, account, group, reason)
		case "model_unsupported":
			appendMonitorProbePoolEntry(&pool.FilteredModelUnsupported, account, group, reason)
		case "cooldown":
			appendMonitorProbePoolEntry(&pool.FilteredCooldown, account, group, reason)
		default:
			pool.EligibleAccounts++
			eligible = append(eligible, monitorProbeAccountPoolEntry(account, group, "timeout_isolation"))
		}
	}
	trace.setPoolCandidates(group, pool, eligible)
}

func monitorProbePoolAccountReason(ctx context.Context, account *Account, model string, modelSupported bool) string {
	switch {
	case !account.IsActive() || !account.Schedulable || account.IQQuarantined:
		return "disabled"
	case !account.IsSchedulableForModelWithContext(ctx, model):
		return "cooldown"
	case !modelSupported:
		return "model_unsupported"
	default:
		return ""
	}
}

func monitorProbeAccountPoolEntry(account *Account, groupID int64, reason string) MonitorProbeAccount {
	entry := NewMonitorProbeAccount(account, reason)
	if groupID > 0 {
		entry.Priority = account.SchedulingPriorityForGroup(groupID)
	}
	return entry
}

func appendMonitorProbePoolEntry(entries *[]MonitorProbeAccount, account *Account, groupID int64, reason string) {
	if len(*entries) < MonitorProbeAccountLimit {
		*entries = append(*entries, monitorProbeAccountPoolEntry(account, groupID, reason))
	}
}
