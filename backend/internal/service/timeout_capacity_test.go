package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func timeoutTestAccount(id int64, models ...string) Account {
	mapping := map[string]any{}
	for _, m := range models {
		mapping[m] = m
	}
	return Account{ID: id, Platform: PlatformOpenAI, Status: StatusActive, Schedulable: true, Type: AccountTypeAPIKey, Credentials: map[string]any{"model_mapping": mapping}}
}

func TestTimeoutCapacityModelCoverage(t *testing.T) {
	s := &TimeoutService{gateway: &GatewayService{}}
	g := &Group{ID: 7, Platform: PlatformOpenAI, Status: StatusActive}
	e := TimeoutEvent{GroupID: 7, AccountID: 1, Model: "astra", Endpoint: OpenAIEndpointCapabilityChatCompletions}
	accounts := []Account{timeoutTestAccount(1, "astra", "sol"), timeoutTestAccount(2, "astra"), timeoutTestAccount(3, "astra")}
	sol := TimeoutScope{Model: "sol", Endpoint: e.Endpoint}
	astra := TimeoutScope{Model: "astra", Endpoint: e.Endpoint}
	spare, err := s.prepareTimeoutCapacity(t.Context(), e, g, nil, accounts, nil)
	require.NoError(t, err)
	require.ElementsMatch(t, []int64{2, 3}, spare.Candidates[astra])
	require.Contains(t, spare.Candidates, sol)
	require.Empty(t, spare.Candidates[sol])
	accounts = append(accounts, timeoutTestAccount(4, "sol"))
	spare, err = s.prepareTimeoutCapacity(t.Context(), e, g, nil, accounts, nil)
	require.NoError(t, err)
	require.Equal(t, []int64{4}, spare.Candidates[sol])
	g.ModelRoutingEnabled = true
	g.ModelRouting = map[string][]int64{"sol": {1}}
	spare, err = s.prepareTimeoutCapacity(t.Context(), e, g, nil, accounts, nil)
	require.NoError(t, err)
	require.Empty(t, spare.Candidates[sol])
}

func TestTimeoutCapacityBindingsAndLimits(t *testing.T) {
	s := &TimeoutService{gateway: &GatewayService{}}
	g := &Group{ID: 7, Platform: PlatformOpenAI, Status: StatusActive}
	e := TimeoutEvent{GroupID: 7, AccountID: 1, Model: "astra", Endpoint: OpenAIEndpointCapabilityChatCompletions}
	accounts := make([]Account, 9)
	for i := range accounts {
		accounts[i] = timeoutTestAccount(int64(i + 1))
	}
	accounts[1].Schedulable = false
	accounts[2].IQQuarantined = true
	accounts[3].IQQuarantinedGroupIDs = []int64{7}
	accounts[4].IQQuarantinedGroupIDs = []int64{8}
	reset := time.Now().Add(time.Hour)
	accounts[5].RateLimitResetAt = &reset
	accounts[6].ProxyID = new(int64(55))
	accounts[7] = timeoutTestAccount(8, "astra")
	accounts[8].TempUnschedulableUntil = &reset
	monitor := TimeoutScope{Model: "sol", Endpoint: OpenAIEndpointCapabilityResponses}
	spare, err := s.prepareTimeoutCapacity(t.Context(), e, g, []TimeoutScope{monitor}, accounts, nil)
	require.NoError(t, err)
	require.Len(t, spare.Candidates, 4)
	for _, ids := range spare.Candidates {
		require.Equal(t, []int64{5}, ids)
	}
}

func TestTimeoutCapacityCompositeAlias(t *testing.T) {
	route := CompositeModelRoute{ID: 12, GroupID: 7, Enabled: true, MatchType: CompositeRouteMatchExact, Endpoint: CompositeRouteEndpointAny, PublicModel: "alias", TargetPlatform: PlatformOpenAI, UpstreamModel: "gpt-5"}
	g := &Group{ID: 7, Platform: PlatformComposite, Status: StatusActive}
	s := &TimeoutService{gateway: &GatewayService{compositeResolver: NewCompositeRouteResolver(compositeRouteRepoStub{routes: []CompositeModelRoute{route}})}}
	e := TimeoutEvent{GroupID: 7, AccountID: 1, PublicModel: "alias", Model: "gpt-5", Endpoint: OpenAIEndpointCapabilityChatCompletions}
	accounts := []Account{timeoutTestAccount(1, "gpt-5"), timeoutTestAccount(2, "gpt-5"), timeoutTestAccount(3, "alias")}
	accounts[1].Extra = map[string]any{"openai_responses_supported": false}
	c, err := s.prepareTimeoutCapacity(t.Context(), e, g, nil, accounts, nil)
	require.NoError(t, err)
	require.Contains(t, c.RouteVersions, route.ID)
	require.Equal(t, []int64{2}, c.Candidates[TimeoutScope{Model: "alias", Endpoint: e.Endpoint}])
	require.Contains(t, c.Candidates, TimeoutScope{Model: "alias", Endpoint: OpenAIEndpointCapabilityResponses})
	require.Empty(t, c.Candidates[TimeoutScope{Model: "alias", Endpoint: OpenAIEndpointCapabilityResponses}])
}

func TestTimeoutCapacityWildcardAndProtocol(t *testing.T) {
	s := &TimeoutService{gateway: &GatewayService{}}
	g := &Group{ID: 7, Platform: PlatformOpenAI, Status: StatusActive}
	e := TimeoutEvent{GroupID: 7, AccountID: 1, PublicModel: "astra-1", Model: "private", Endpoint: OpenAIEndpointCapabilityChatCompletions}
	accounts := []Account{timeoutTestAccount(1, "astra-*"), timeoutTestAccount(2, "astra-1"), timeoutTestAccount(3, "astra-*"), timeoutTestAccount(4)}
	accounts[2].Extra = map[string]any{"openai_responses_supported": false}
	scope := TimeoutScope{Model: e.PublicModel, Endpoint: OpenAIEndpointCapabilityResponses}
	c, err := s.prepareTimeoutCapacity(t.Context(), e, g, []TimeoutScope{scope}, accounts, nil)
	require.NoError(t, err)
	require.ElementsMatch(t, []int64{3, 4}, c.Candidates[TimeoutScope{Model: e.PublicModel, Endpoint: e.Endpoint}])
	require.Equal(t, []int64{4}, c.Candidates[scope])
}

type timeoutReviewStore struct {
	TimeoutStore
	calls      []*TimeoutCapacity
	monitorErr error
	stale      int
}

func (s *timeoutReviewStore) Record(_ context.Context, e TimeoutEvent) (*TimeoutRecord, error) {
	return &TimeoutRecord{Review: &TimeoutReview{Event: e, EventID: 17}}, nil
}
func (s *timeoutReviewStore) MonitorScopes(context.Context, int64) ([]TimeoutScope, error) {
	return nil, s.monitorErr
}
func (s *timeoutReviewStore) DecideIsolation(_ context.Context, _ TimeoutReview, snapshot *TimeoutCapacity) (*TimeoutCase, error) {
	s.calls = append(s.calls, snapshot)
	if snapshot != nil && len(s.calls) <= s.stale {
		return nil, ErrTimeoutCapacityChanged
	}
	return nil, nil
}

func TestTimeoutRecordReviewRechecksOnce(t *testing.T) {
	e := TimeoutEvent{GroupID: 7, AccountID: 1, Model: "astra", Kind: "timeout", RequestID: "first"}
	group := &Group{ID: 7, Platform: PlatformOpenAI, Status: StatusActive}
	for _, tc := range []struct {
		name       string
		stale      int
		monitorErr error
		scans      int
		unknown    bool
	}{
		{"success", 0, nil, 1, false},
		{"refresh", 1, nil, 2, false},
		{"changes twice", 2, nil, 2, true},
		{"monitor read failed", 0, errTimeoutCapacityUnavailable, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &timeoutReviewStore{stale: tc.stale, monitorErr: tc.monitorErr}
			accounts := &monitorProbePoolRepo{accounts: []Account{timeoutTestAccount(1), timeoutTestAccount(2)}}
			s := &TimeoutService{store: store, gateway: &GatewayService{groupRepo: iqSelectionGroupRepo{group: group}}, accounts: accounts, capacity: newTimeoutCapacityChecks()}
			require.NoError(t, s.Record(t.Context(), e))
			require.Equal(t, tc.scans, accounts.calls)
			require.NotEmpty(t, store.calls)
			last := store.calls[len(store.calls)-1]
			if tc.unknown {
				require.Nil(t, last)
			} else {
				require.NotNil(t, last)
				require.Equal(t, []int64{2}, last.Candidates[TimeoutScope{Model: "astra"}])
			}
		})
	}
}

func TestTimeoutCapacityValidation(t *testing.T) {
	p := DefaultTimeoutPolicy(7)
	require.Zero(t, p.MinAvailable)
	for _, bad := range []int{-1, 100001} {
		p.MinAvailable = bad
		require.ErrorIs(t, p.validate(time.UTC), ErrTimeoutInvalid)
	}
	p.MinAvailable = 2
	require.NoError(t, p.validate(time.UTC))
}

func TestTimeoutDiagnosticUsesFirstFilter(t *testing.T) {
	s, store := newDispatchTimeout()
	group := int64(7)
	accounts := []Account{timeoutTestAccount(1), timeoutTestAccount(2)}
	repo := &monitorProbePoolRepo{accounts: accounts}
	gw := &OpenAIGatewayService{accountRepo: repo}
	for _, n := range []int{0, 1, 2} {
		trace := &ProbeTraceCollector{probeID: "filter", store: NewProbeTraceStore(nil)}
		ctx := context.WithValue(t.Context(), probeTraceContextKey{}, trace)
		gw.captureMonitorProbePool(ctx, &group, PlatformOpenAI, "astra", false)
		store.blocked = map[int64]bool{1: n >= 1, 2: n >= 2}
		require.Len(t, filterTimeoutAccounts(ctx, s, &group, accounts), 2-n)
		store.blocked = nil
		filterTimeoutAccounts(ctx, s, &group, accounts)
		saved := trace.store.get("filter")
		pool := saved.PoolSnapshot
		require.True(t, *pool.TimeoutChecked)
		require.Equal(t, 2, pool.EligibleAccounts)
		require.Equal(t, 2-n, *pool.AfterTimeout)
		require.Len(t, pool.FilteredTimeout, n)
		d := BuildProbeDiagnostic("filter", MonitorStatusError, "", 20, 503, saved, time.Second, time.Second)
		require.Equal(t, n == 2, d.CauseCode == "error_timeout_isolation")
		if n == 2 {
			require.Equal(t, "timeout_isolation", pool.FilteredTimeout[0].Reason)
			require.False(t, probeCandidatesExhausted(d))
		}
	}
}
