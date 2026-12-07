package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type monitorProbePoolRepo struct {
	AccountRepository
	accounts []Account
	groupID  int64
	calls    int
}

func (r *monitorProbePoolRepo) ListAllWithFilters(_ context.Context, _, _, _, _ string, groupID int64, _ string) ([]Account, error) {
	r.groupID = groupID
	r.calls++
	return r.accounts, nil
}

func TestGatewayMonitorPoolRecordsSchedulingFilters(t *testing.T) {
	resetAt := time.Now().Add(time.Hour)
	groupID := int64(29)
	repo := &monitorProbePoolRepo{accounts: []Account{
		{ID: 1, Name: "Ready", Platform: PlatformAnthropic, Status: StatusActive, Schedulable: true},
		{ID: 2, Name: "Disabled", Platform: PlatformAnthropic, Status: StatusActive},
		{ID: 3, Name: "Unsupported", Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true,
			Priority: 10, AccountGroups: []AccountGroup{{GroupID: groupID, Priority: 3}},
			Credentials: map[string]any{"model_mapping": map[string]any{"other-model": "other-model"}}},
		{ID: 4, Name: "Cooldown", Platform: PlatformAnthropic, Status: StatusActive, Schedulable: true, RateLimitResetAt: &resetAt},
		{ID: 5, Name: "Other platform", Platform: PlatformOpenAI, Status: StatusActive, Schedulable: true},
		{ID: 6, Name: "Inactive", Platform: PlatformAnthropic, Status: StatusDisabled, Schedulable: true},
	}}
	gateway := &GatewayService{accountRepo: repo}
	group := &Group{ID: groupID, Platform: PlatformAnthropic}
	gateway.captureMonitorProbePool(context.Background(), &groupID, group, "test-model")
	require.Zero(t, repo.calls)

	store := NewProbeTraceStore(nil)
	collector := &ProbeTraceCollector{probeID: "pool-test", store: store}
	ctx := context.WithValue(WithChannelMonitorProbe(context.Background()), probeTraceContextKey{}, collector)
	gateway.captureMonitorProbePool(ctx, &groupID, group, "test-model")
	gateway.captureMonitorProbePool(ctx, &groupID, group, "test-model")
	require.Equal(t, 1, repo.calls)
	require.Equal(t, groupID, repo.groupID)
	recorded := store.get("pool-test")
	require.NotNil(t, recorded)
	require.Equal(t, groupID, recorded.GroupID)
	pool := recorded.PoolSnapshot
	require.NotNil(t, pool)
	require.Equal(t, 5, pool.TotalAccounts)
	require.Equal(t, 2, pool.SchedulableAccounts)
	require.Equal(t, 2, pool.ModelSupportedAccounts)
	require.Equal(t, 1, pool.EligibleAccounts)
	require.Len(t, pool.FilteredDisabled, 2)
	require.Equal(t, MonitorProbeAccount{AccountID: 3, AccountName: "Unsupported", Priority: 3, Reason: "model_unsupported"}, pool.FilteredModelUnsupported[0])
	require.Equal(t, MonitorProbeAccount{AccountID: 4, AccountName: "Cooldown", Reason: "cooldown"}, pool.FilteredCooldown[0])
}
