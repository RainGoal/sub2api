package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type failingProbeTraceCache struct{}

func (failingProbeTraceCache) SetProbeTrace(context.Context, string, []byte, time.Duration) error {
	return errors.New("cache unavailable")
}

func (failingProbeTraceCache) GetProbeTrace(context.Context, string) ([]byte, error) {
	return nil, errors.New("cache unavailable")
}

func TestMonitorTraceUnauthenticatedAndLegacyRequests(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
	original := c.Request
	store := NewProbeTraceStore(nil)
	allocs := testing.AllocsPerRun(100, func() { BeginChannelMonitorProbe(c, "key", store) })
	require.Zero(t, allocs)
	require.Same(t, original, c.Request)
	require.Nil(t, ProbeTraceFromContext(c.Request.Context()))

	key := "test-probe-key"
	c.Request.Header.Set(ChannelMonitorProbeHeaderName, BuildChannelMonitorProbeHeaderWithID(key, time.Now(), uuid.NewString()))
	require.Nil(t, BeginChannelMonitorProbe(c, "different-key", store))
	require.False(t, IsChannelMonitorProbe(c.Request.Context()))
	c.Request.Header.Set(ChannelMonitorProbeHeaderName, BuildChannelMonitorProbeHeader(key, time.Now()))
	require.Nil(t, BeginChannelMonitorProbe(c, key, store))
	require.True(t, IsChannelMonitorProbe(c.Request.Context()))
	require.Nil(t, ProbeTraceFromContext(c.Request.Context()))
}

func TestMonitorTraceCapturesFailoverWithoutErrorSecrets(t *testing.T) {
	const key = "test-probe-key"
	store := NewProbeTraceStore(failingProbeTraceCache{})
	probeID := uuid.NewString()
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
	c.Request.Header.Set(ChannelMonitorProbeHeaderName, SignChannelMonitorProbeV3(key, probeID, time.Now(),
		MonitorProbePolicy{AttemptTimeout: 17 * time.Second, MaxAccountSwitches: 4}))
	finish := BeginChannelMonitorProbe(c, key, store)
	require.NotNil(t, finish)
	collector := ProbeTraceFromContext(c.Request.Context())
	require.NotNil(t, collector)
	collector.SetPool(7, MonitorProbePoolSnapshot{
		EligibleAccounts: 2, FilteredDisabled: make([]MonitorProbeAccount, MonitorProbeAccountLimit+1),
	})
	primary := &Account{ID: 100, Name: "Primary", Credentials: map[string]any{"api_key": "private-key-for-test"}}
	secondary := &Account{ID: 200, Name: "Backup"}
	start := time.Now().Add(-time.Second)
	collector.RecordAttempt(primary, 7, start, http.StatusGatewayTimeout, MonitorProbeOutcomeTimeout, "Authorization: Bearer token-for-test", false)
	partial := store.get(probeID)
	require.NotNil(t, partial)
	require.Len(t, partial.Attempts, 1)
	collector.RecordAttempt(secondary, 7, start, http.StatusOK, MonitorProbeOutcomeSuccess, "", false)
	c.Status(http.StatusOK)
	finish()

	trace := store.get(probeID)
	require.NotNil(t, trace)
	require.Equal(t, http.StatusOK, trace.FinalHTTPStatus)
	require.EqualValues(t, 7, trace.GroupID)
	require.Len(t, trace.PoolSnapshot.FilteredDisabled, MonitorProbeAccountLimit)
	require.Len(t, trace.Attempts, 2)
	require.True(t, trace.Attempts[0].FailoverTriggered)
	require.Equal(t, "monitor_probe_timeout", trace.Attempts[0].ErrorType)
	require.Equal(t, "The account exceeded the 17-second probe deadline.", trace.Attempts[0].ErrorMessage)
	require.Equal(t, 2, trace.Attempts[1].Seq)
	wire, err := json.Marshal(trace)
	require.NoError(t, err)
	require.NotContains(t, string(wire), key)
	require.NotContains(t, string(wire), "private-key-for-test")
	require.NotContains(t, string(wire), "Authorization")
	require.NotContains(t, string(wire), "token-for-test")
	require.Empty(t, recorder.Header())
}

func TestMonitorTraceMemoryExpiryAndInvalidCachePayload(t *testing.T) {
	store := NewProbeTraceStore(nil)
	store.memory.Store("expired", &probeTraceCacheEntry{data: []byte("{}"), expiresAt: time.Now().Add(-time.Minute)})
	store.memory.Store("invalid", &probeTraceCacheEntry{data: []byte("invalid"), expiresAt: time.Now().Add(time.Minute)})
	require.Nil(t, store.get("expired"))
	require.Nil(t, store.get("invalid"))
}

func TestBuildProbeDiagnostic(t *testing.T) {
	tests := []struct {
		name         string
		status       string
		checkerCause string
		trace        *probeTrace
	}{
		{name: "operational", status: MonitorStatusOperational},
		{name: "degraded_by_slow_upstream", status: MonitorStatusDegraded},
		{name: "degraded_by_failover", status: MonitorStatusDegraded, trace: &probeTrace{Attempts: []domain.MonitorProbeAttempt{
			{AccountID: 1, Outcome: MonitorProbeOutcomeTimeout, FailoverTriggered: true},
			{AccountID: 2, Outcome: MonitorProbeOutcomeSuccess},
		}}},
		{name: "error_model_coverage_gap", status: MonitorStatusError, trace: &probeTrace{PoolSnapshot: &MonitorProbePoolSnapshot{
			SchedulableAccounts: 1, FilteredModelUnsupported: []MonitorProbeAccount{{AccountID: 1}},
		}}},
		{name: "error_no_schedulable_accounts", status: MonitorStatusError, trace: &probeTrace{PoolSnapshot: &MonitorProbePoolSnapshot{
			ModelSupportedAccounts: 1, FilteredCooldown: []MonitorProbeAccount{{AccountID: 1}},
		}}},
		{name: "error_all_candidates_failed", status: MonitorStatusError, trace: &probeTrace{
			PoolSnapshot: &MonitorProbePoolSnapshot{EligibleAccounts: 2},
			Attempts: []domain.MonitorProbeAttempt{
				{AccountID: 1, Outcome: MonitorProbeOutcomeTimeout},
				{AccountID: 2, Outcome: MonitorProbeOutcomeUpstreamError},
			},
		}},
		{name: "error_upstream_non_2xx", status: MonitorStatusError, trace: &probeTrace{
			PoolSnapshot: &MonitorProbePoolSnapshot{EligibleAccounts: 2},
			Attempts: []domain.MonitorProbeAttempt{
				{AccountID: 1, Outcome: MonitorProbeOutcomeUpstreamError},
				{AccountID: 1, Outcome: MonitorProbeOutcomeTimeout},
			},
		}},
		{name: "error_empty_response", status: MonitorStatusFailed, checkerCause: "error_empty_response"},
		{name: "error_challenge_mismatch", status: MonitorStatusFailed, checkerCause: "error_challenge_mismatch"},
		{name: "error_probe_network", status: MonitorStatusError, checkerCause: "error_probe_network"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := BuildProbeDiagnostic("probe", test.status, test.checkerCause, 13000, http.StatusBadGateway, test.trace, 17*time.Second, 9*time.Second)
			require.Equal(t, test.name, got.CauseCode)
			require.NotEmpty(t, got.CauseSummary)
			require.Equal(t, test.trace == nil, got.ExternalEndpoint)
			require.Equal(t, 9000, got.DegradedThresholdMs)
			require.Equal(t, 17000, got.AttemptTimeoutMs)
		})
	}
}
