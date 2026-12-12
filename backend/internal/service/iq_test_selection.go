package service

import (
	"context"
	"sort"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

var errIQNoCandidate = infraerrors.Conflict("IQ_TEST_NO_CANDIDATE", "No healthy account supports this model in the group")

// iqTestCandidates reuses scheduling predicates and group ordering without
// invoking gateway selection, which can write health and session state.
func (s *GatewayService) iqTestCandidates(ctx context.Context, groupID int64, model string, thresholds map[string]int) ([]*Account, string, error) {
	ctx, group, platform, model, err := s.iqTestGroupModel(ctx, groupID, model)
	if err != nil {
		return nil, "", err
	}
	mixed := platform == PlatformAnthropic || platform == PlatformGemini
	platforms := []string{platform}
	if mixed {
		platforms = append(platforms, PlatformAntigravity)
	}
	accounts, err := s.accountRepo.ListSchedulableByGroupIDAndPlatforms(ctx, groupID, platforms)
	if err != nil {
		return nil, "", err
	}
	var routedIDs []int64
	if modelRoutingAppliesToPlatform(platform, group.Platform) {
		routedIDs = group.GetRoutingAccountIDs(model)
	}
	candidates := make([]*Account, 0, len(accounts))
	now := time.Now().UTC()
	for i := range accounts {
		account := &accounts[i]
		if account.IsIQQuarantinedForGroup(groupID) || isPlatformFilteredForSelection(account, platform, mixed) ||
			group.RequirePrivacySet && !account.IsPrivacySet() ||
			group.RequireOAuthOnly && account.Type == AccountTypeAPIKey ||
			!s.isModelSupportedByAccountWithContext(ctx, account, model) ||
			!s.isAccountSchedulableForModelSelection(ctx, account, model) ||
			!s.isAccountSchedulableForQuota(account) ||
			!s.isAccountSchedulableForRPM(ctx, account, false) ||
			s.isUpstreamModelRestrictedByChannel(ctx, groupID, account, model) ||
			EvaluateAccountSchedulingThreshold(account, thresholds, now).ShouldPause ||
			isAnthropicFableModel(model) && evaluateAnthropicFableSchedulingThreshold(account, thresholds, now).ShouldPause {
			continue
		}
		if !s.iqTestHasQuota(ctx, account) {
			continue
		}
		candidates = append(candidates, account)
	}
	if len(candidates) == 0 {
		return nil, "", errIQNoCandidate
	}
	sortAccountsByPriorityAndLastUsedForGroup(candidates, &groupID, platform == PlatformGemini)
	sort.SliceStable(candidates, func(i, j int) bool {
		return containsInt64(routedIDs, candidates[i].ID) && !containsInt64(routedIDs, candidates[j].ID)
	})
	return candidates, model, nil
}

func (s *GatewayService) iqTestGroupModel(ctx context.Context, groupID int64, model string) (context.Context, *Group, string, string, error) {
	group, err := s.groupRepo.GetByIDLite(ctx, groupID)
	if err != nil {
		return ctx, nil, "", "", err
	}
	if !group.IsActive() {
		return ctx, nil, "", "", errIQNoCandidate
	}
	platform := group.Platform
	if platform == PlatformComposite {
		decision, matched, err := s.resolveCompositeRouteDecision(ctx, group, model, CompositeRouteEndpointAny)
		if err != nil {
			return ctx, nil, "", "", err
		}
		if !matched {
			return ctx, nil, "", "", errIQNoCandidate
		}
		ctx = WithCompositeRouteDecision(ctx, decision)
		platform, model = decision.TargetPlatform, decision.UpstreamModel
	}
	if s.checkChannelPricingRestriction(ctx, &groupID, model) {
		return ctx, nil, "", "", errIQNoCandidate
	}
	return ctx, group, platform, model, nil
}

func (s *GatewayService) iqTestHasQuota(ctx context.Context, account *Account) bool {
	if s.usageLogRepo == nil {
		return true
	}
	if account.IsAnthropicOAuthOrSetupToken() && account.GetWindowCostLimit() > 0 {
		stats, err := s.usageLogRepo.GetAccountWindowStats(ctx, account.ID, account.GetCurrentWindowStartTime())
		if err == nil && stats != nil && account.CheckWindowCostSchedulability(stats.StandardCost) != WindowCostSchedulable {
			return false
		}
	}
	return true
}
