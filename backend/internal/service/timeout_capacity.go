package service

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
)

var errTimeoutCapacityUnavailable = errors.New("cannot verify timeout capacity")

// Prepare model coverage once, outside of the transaction that serializes
// decisions. Use fresh group bindings, not a caller's selection or sticky pool.
func (s *TimeoutService) timeoutCapacity(ctx context.Context, e TimeoutEvent) (*TimeoutCapacity, error) {
	if s.gateway == nil || s.gateway.groupRepo == nil || s.accounts == nil {
		return nil, errTimeoutCapacityUnavailable
	}
	group, err := s.gateway.groupRepo.GetByIDLite(ctx, e.GroupID)
	if err != nil || group == nil || !group.IsActive() {
		return nil, errTimeoutCapacityUnavailable
	}
	monitors, err := s.store.MonitorScopes(ctx, e.GroupID)
	if err != nil {
		return nil, err
	}
	accounts, err := s.timeoutGroupAccounts(ctx, e.GroupID)
	if err != nil {
		return nil, err
	}
	var channel *channelLookup
	if s.gateway.channelService != nil {
		if channel, err = s.gateway.channelService.lookupGroupChannel(ctx, e.GroupID); err != nil {
			return nil, err
		}
	}
	// Include channel aliases even if account mappings only list upstream names.
	scopes := slices.Clone(monitors)
	if channel != nil {
		for model := range channel.channel.ModelMapping[group.Platform] {
			scopes = append(scopes, TimeoutScope{Model: model, Endpoint: e.Endpoint})
		}
	}
	var thresholds map[string]int
	if s.settings != nil {
		thresholds = s.settings.GetAccountSchedulingThresholds(ctx)
		ctx = withOpenAIQuotaAutoPauseSettings(ctx, s.settings.GetOpenAIQuotaAutoPauseSettings(ctx))
	}
	capacity, err := s.prepareTimeoutCapacity(ctx, e, group, scopes, accounts, thresholds)
	if err != nil {
		return nil, err
	}
	capacity.Monitors = monitors
	if channel != nil {
		capacity.ChannelID = channel.channel.ID
		capacity.ChannelVersion = channel.channel.UpdatedAt
	}
	return capacity, nil
}

// Coalesce only overlapping database reads. Distinct bindings still compute
// their own coverage and recheck committed restrictions under the policy lock.
func (s *TimeoutService) timeoutGroupAccounts(ctx context.Context, groupID int64) ([]Account, error) {
	key := "accounts/" + strconv.FormatInt(groupID, 10)
	value, err, shared := s.capacity.scans.Do(key, func() (any, error) {
		return s.accounts.ListAllWithFilters(ctx, "", "", "", "", groupID, "")
	})
	if err != nil {
		return nil, err
	}
	accounts, ok := value.([]Account)
	if !ok {
		return nil, errTimeoutCapacityUnavailable
	}
	if shared {
		// GetModelMapping writes lazy cache fields on the Account struct.
		accounts = slices.Clone(accounts)
	}
	return accounts, ctx.Err()
}

func timeoutMapping(a *Account) map[string]string {
	if a.IsOpenAIPassthroughEnabled() && !a.IsOpenAIPassthroughModelFilterEnabled() {
		return nil
	}
	return a.GetModelMapping()
}

// Isolating a binding affects every model it serves. Like IQ isolation,
// unrestricted mappings require an unrestricted replacement; a concrete
// match alone cannot establish coverage of a wildcard.
func timeoutScopes(g *Group, target *Account, trigger TimeoutScope, monitors []TimeoutScope) (map[TimeoutScope]bool, []string, bool) {
	scopes := map[TimeoutScope]bool{trigger: true}
	add := func(scope TimeoutScope) {
		if scope.Model != "" && !strings.Contains(scope.Model, "*") && g.ModelAllowlist.Allows(scope.Model) {
			scopes[scope] = true
		}
	}
	for _, m := range monitors {
		add(m)
	}
	open := !g.ModelAllowlist.Enabled
	if !open {
		for _, model := range g.ModelAllowlist.Models {
			open = open || strings.Contains(model, "*")
			add(TimeoutScope{Model: model, Endpoint: trigger.Endpoint})
		}
	}
	if g.ModelRoutingEnabled {
		for model, ids := range g.ModelRouting {
			if slices.Contains(ids, target.ID) {
				add(TimeoutScope{Model: model, Endpoint: trigger.Endpoint})
			}
		}
	}
	mapping := timeoutMapping(target)
	var patterns []string
	for model := range mapping {
		add(TimeoutScope{Model: model, Endpoint: trigger.Endpoint})
		if open && strings.Contains(model, "*") {
			patterns = append(patterns, model)
		}
	}
	// A binding can be the only native Responses provider even when a chat
	// request triggered the timeout. Check both entry points it serves.
	if target.IsOpenAICompatible() && trigger.Endpoint != "" {
		for scope := range scopes {
			for _, endpoint := range []OpenAIEndpointCapability{OpenAIEndpointCapabilityChatCompletions, OpenAIEndpointCapabilityResponses} {
				if target.SupportsOpenAIEndpointCapability(endpoint) {
					scopes[TimeoutScope{Model: scope.Model, Endpoint: endpoint}] = true
				}
			}
		}
	}
	return scopes, patterns, open && len(mapping) == 0
}

func (s *TimeoutService) prepareTimeoutCapacity(ctx context.Context, e TimeoutEvent, g *Group, monitors []TimeoutScope, accounts []Account, thresholds map[string]int) (*TimeoutCapacity, error) {
	byID := make(map[int64]*Account, len(accounts))
	for i := range accounts {
		byID[accounts[i].ID] = &accounts[i]
	}
	target := byID[e.AccountID]
	trigger := TimeoutScope{Model: e.PublicModel, Endpoint: e.Endpoint}
	if trigger.Model == "" {
		trigger.Model = e.Model
	}
	if target == nil || trigger.Model == "" || !g.ModelAllowlist.Allows(trigger.Model) {
		return nil, errTimeoutCapacityUnavailable
	}
	capacity := &TimeoutCapacity{GroupVersion: g.UpdatedAt, Versions: map[int64]time.Time{target.ID: target.UpdatedAt}, Candidates: make(map[TimeoutScope][]int64)}
	var resolver *CompositeRouteResolver
	if g.Platform == PlatformComposite {
		base := s.gateway.compositeResolver
		if base == nil || base.repo == nil {
			return nil, errTimeoutCapacityUnavailable
		}
		routes, err := base.repo.ListByGroup(ctx, g.ID, false)
		if err != nil {
			return nil, err
		}
		resolver = NewCompositeRouteResolver(timeoutRoutes{routes: routes})
		resolver.SetModelOwnershipResolver(base.modelOwnershipResolver)
		capacity.RouteVersions = make(map[int64]time.Time, len(routes))
		for _, route := range routes {
			capacity.RouteVersions[route.ID] = route.UpdatedAt
			if route.TargetPlatform != target.Platform || route.MatchType != CompositeRouteMatchExact {
				continue
			}
			endpoint := trigger.Endpoint
			if route.Endpoint != CompositeRouteEndpointAny {
				endpoint = OpenAIEndpointCapability(route.Endpoint)
			}
			monitors = append(monitors, TimeoutScope{Model: route.PublicModel, Endpoint: endpoint})
		}
	}
	scopes, patterns, unrestricted := timeoutScopes(g, target, trigger, monitors)
	var peers []*Account
	for id, a := range byID {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if id == target.ID || !a.IsSchedulable() || a.IsIQQuarantinedForGroup(g.ID) ||
			g.RequirePrivacySet && !a.IsPrivacySet() || g.RequireOAuthOnly && a.Type == AccountTypeAPIKey ||
			a.ProxyID != nil && (a.Proxy == nil || a.Proxy.ID != *a.ProxyID || !a.Proxy.IsActive()) ||
			!parentHealthyForShadow(a, func(id int64) *Account { return byID[id] }) ||
			!s.gateway.isAccountSchedulableForQuota(a) || EvaluateAccountSchedulingThreshold(a, thresholds, time.Now()).ShouldPause {
			continue
		}
		if mapping := timeoutMapping(a); len(mapping) > 0 && (unrestricted || !iqCoversPatterns(mapping, patterns)) {
			continue
		}
		peers = append(peers, a)
	}
	peers, err := s.timeoutPeersWithQuota(ctx, peers, byID)
	if err != nil {
		return nil, err
	}
	for scope := range scopes {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		candidates, affected, err := s.timeoutScopePeers(ctx, g, target, peers, scope, thresholds, resolver)
		if err != nil {
			return nil, err
		}
		if !affected {
			if scope == trigger {
				return nil, errTimeoutCapacityUnavailable
			}
			continue
		}
		capacity.Candidates[scope] = candidates
		for _, id := range candidates {
			capacity.Versions[id] = byID[id].UpdatedAt
		}
	}
	return capacity, ctx.Err()
}

func (s *TimeoutService) timeoutPeersWithQuota(ctx context.Context, peers []*Account, byID map[int64]*Account) ([]*Account, error) {
	windows := map[time.Time][]int64{}
	var rpmIDs, grokIDs []int64
	grok, checkGrok := resolveGrokFreeQuotaGateSettings(s.gateway.cfg)
	for _, a := range peers {
		if checkGrok && isExplicitGrokFreeOAuthAccount(a) {
			grokIDs = append(grokIDs, a.ID)
		}
		if !a.IsAnthropicOAuthOrSetupToken() {
			continue
		}
		if a.GetWindowCostLimit() > 0 {
			start := a.GetCurrentWindowStartTime().UTC()
			windows[start] = append(windows[start], a.ID)
		}
		if a.GetBaseRPM() > 0 {
			rpmIDs = append(rpmIDs, a.ID)
		}
	}
	blocked := map[int64]bool{}
	if len(grokIDs) > 0 {
		stats, err := queryGrokFreeQuotaWindowStats(ctx, s.gateway.usageLogRepo, grokIDs, time.Now().UTC().Add(-grok.window))
		if err != nil {
			return nil, err
		}
		for _, id := range grokIDs {
			if stats[id] == nil {
				return nil, errTimeoutCapacityUnavailable
			}
			blocked[id] = stats[id].Tokens >= grok.gateTokens
		}
	}
	for start, ids := range windows {
		reader, ok := s.gateway.usageLogRepo.(usageLogWindowStatsBatchProvider)
		if !ok {
			return nil, errTimeoutCapacityUnavailable
		}
		stats, err := reader.GetAccountWindowStatsBatch(ctx, ids, start)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			if stats[id] == nil {
				return nil, errTimeoutCapacityUnavailable
			}
			blocked[id] = byID[id].CheckWindowCostSchedulability(stats[id].StandardCost) != WindowCostSchedulable
		}
	}
	if len(rpmIDs) > 0 {
		if s.gateway.rpmCache == nil {
			return nil, errTimeoutCapacityUnavailable
		}
		counts, err := s.gateway.rpmCache.GetRPMBatch(ctx, rpmIDs)
		if err != nil {
			return nil, err
		}
		for _, id := range rpmIDs {
			if byID[id].CheckRPMSchedulability(counts[id]) != WindowCostSchedulable {
				blocked[id] = true
			}
		}
	}
	return slices.DeleteFunc(peers, func(a *Account) bool { return blocked[a.ID] }), nil
}

// Serve every model resolution in a review from the same route list.
type timeoutRoutes struct {
	CompositeModelRouteRepository
	routes []CompositeModelRoute
}

func (r timeoutRoutes) ListByGroup(context.Context, int64, bool) ([]CompositeModelRoute, error) {
	return r.routes, nil
}

func (s *TimeoutService) timeoutScopePeers(ctx context.Context, g *Group, target *Account, peers []*Account, scope TimeoutScope, thresholds map[string]int, resolver *CompositeRouteResolver) ([]int64, bool, error) {
	gw := s.gateway
	platform, model := g.Platform, scope.Model
	if platform == PlatformComposite {
		endpoint := string(scope.Endpoint)
		if endpoint == "" {
			endpoint = CompositeRouteEndpointAny
		}
		route, err := resolver.Resolve(ctx, g.ID, model, endpoint)
		if err != nil || !route.Matched {
			return nil, false, errTimeoutCapacityUnavailable
		}
		ctx = WithCompositeRouteDecision(ctx, route)
		platform, model = route.TargetPlatform, route.UpstreamModel
		if platform == "" || platform == PlatformComposite {
			return nil, false, errTimeoutCapacityUnavailable
		}
	}
	if gw.checkChannelPricingRestriction(ctx, &g.ID, model) {
		return nil, false, nil
	}
	model = gw.ResolveChannelMapping(ctx, g.ID, model).MappedModel
	if model == "" {
		return nil, false, errTimeoutCapacityUnavailable
	}
	mixed := platform == PlatformAnthropic || platform == PlatformGemini
	routed := g.GetRoutingAccountIDs(model)
	required := scope.Endpoint
	if !target.IsOpenAICompatible() {
		required = ""
	} else if required == CompositeRouteEndpointMessages {
		required = OpenAIEndpointCapabilityChatCompletions
	}
	supports := func(a *Account) bool {
		if isPlatformFilteredForSelection(a, platform, mixed) || !a.SupportsOpenAIEndpointCapability(required) {
			return false
		}
		if a.IsOpenAICompatible() {
			return supportsOpenAIRequestModel(a, model, false)
		}
		return gw.isModelSupportedByAccountWithContext(ctx, a, model)
	}
	if !supports(target) {
		return nil, false, nil
	}
	var ids []int64
	for _, a := range peers {
		if ctx.Err() != nil {
			return nil, false, ctx.Err()
		}
		if !supports(a) || !a.IsSchedulableForModelWithContext(ctx, model) || !timeoutRouteCovers(g, routed, target.ID, a.ID) ||
			isAnthropicFableModel(model) && evaluateAnthropicFableSchedulingThreshold(a, thresholds, time.Now()).ShouldPause {
			continue
		}
		if a.IsOpenAICompatible() {
			if !isOpenAICompatibleAccountEligibleForRequestBeforeProfit(ctx, a, platform, model, false, required) {
				continue
			}
			if s.openai != nil && (s.openai.isOpenAIAccountModelRuntimeBlocked(a, model) || s.openai.isOpenAIProxyStreamQuarantined(ctx, a) ||
				s.openai.isUpstreamModelRestrictedByChannel(ctx, g.ID, a, model, false)) {
				continue
			}
		} else if gw.isUpstreamModelRestrictedByChannel(ctx, g.ID, a, model) {
			continue
		}
		ids = append(ids, a.ID)
	}
	return ids, true, nil
}

func timeoutRouteCovers(g *Group, routed []int64, target, peer int64) bool {
	if !g.ModelRoutingEnabled {
		return true
	}
	if slices.Contains(routed, target) && !slices.Contains(routed, peer) {
		return false
	}
	for model, ids := range g.ModelRouting {
		if strings.Contains(model, "*") && slices.Contains(ids, target) && !slices.Contains(ids, peer) {
			return false
		}
	}
	return true
}
