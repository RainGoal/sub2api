package service

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestMonitorDiagnosticAttribution(t *testing.T) {
	now := time.Now().UTC()
	timeout := domain.MonitorProbeAttempt{
		AccountID: 1, AccountName: "Primary", Priority: 1, DurationMs: 10000, StatusCode: 504,
		Outcome: domain.MonitorProbeOutcomeTimeout, FailoverTriggered: true,
	}
	fallback := domain.MonitorProbeAttempt{
		AccountID: 2, AccountName: "Fallback", Priority: 2, DurationMs: 2500, StatusCode: 200,
		Outcome: domain.MonitorProbeOutcomeSuccess,
	}
	upstream := domain.MonitorProbeAttempt{
		AccountID: 1, AccountName: "Primary", Priority: 1, StatusCode: 503,
		Outcome: domain.MonitorProbeOutcomeUpstreamError, FailoverTriggered: true,
	}
	slow := domain.MonitorProbeAttempt{
		AccountID: 3, AccountName: "Slow", Priority: 3, DurationMs: 8000, StatusCode: 200,
		Outcome: domain.MonitorProbeOutcomeSuccess,
	}
	checks := []MonitorDiagnosticCheck{
		{MonitorID: 7, MonitorName: "Chat", Status: MonitorStatusDegraded, CauseCode: "degraded_by_failover", CheckedAt: now.Add(-time.Minute), Attempts: []domain.MonitorProbeAttempt{timeout, timeout, fallback}},
		{MonitorID: 9, MonitorName: "Responses", Status: MonitorStatusFailed, CauseCode: "error_all_candidates_failed", CheckedAt: now, Attempts: []domain.MonitorProbeAttempt{upstream}},
		{MonitorID: 9, MonitorName: "Responses", Status: MonitorStatusDegraded, CauseCode: "degraded_by_slow_upstream", CheckedAt: now, ThresholdMs: 7000, Attempts: []domain.MonitorProbeAttempt{slow}},
		{MonitorID: 7, MonitorName: "Chat", Status: MonitorStatusOperational, CheckedAt: now},
	}

	single := newMonitorDiagnosticAggregation(false)
	for _, check := range checks {
		single.add(check)
	}
	require.Equal(t, MonitorDiagnosticSummary{TotalChecks: 4, OperationalCount: 1, DegradedCount: 2, ErrorCount: 1,
		CauseCodeCounts: map[string]int{"degraded_by_failover": 1, "degraded_by_slow_upstream": 1, "error_all_candidates_failed": 1}}, single.summary)
	attribution := single.accounts()
	require.Len(t, attribution, 3)
	require.Equal(t, int64(1), attribution[0].AccountID)
	require.Equal(t, 1, attribution[0].ErrorImpactCount)
	require.Equal(t, 1, attribution[0].DegradedImpactCount)
	require.Equal(t, 0.25, attribution[0].DegradedImpactRate)
	require.Equal(t, 0.25, attribution[0].ErrorImpactRate)
	require.Equal(t, 2, attribution[0].ProbeTimeoutCount)
	require.Equal(t, 1, attribution[0].UpstreamErrorCount)
	require.Equal(t, map[int]int{503: 1}, attribution[0].StatusCodeCounts)
	require.Equal(t, now, *attribution[0].LastIssueAt)
	require.Equal(t, int64(3), attribution[1].AccountID)
	require.Equal(t, 1, attribution[1].DegradedImpactCount)
	require.Equal(t, int64(2), attribution[2].AccountID)
	require.Zero(t, attribution[2].DegradedImpactCount)
	require.Zero(t, attribution[2].ErrorImpactCount)
	require.Equal(t, 1, attribution[2].FinalSuccessCount)
	require.Equal(t, 2500.0, *attribution[2].FinalSuccessAvgMs)
	require.Nil(t, attribution[2].LastIssueAt)

	global := newMonitorDiagnosticAggregation(true)
	for _, check := range checks[:3] {
		global.add(check)
	}
	unstable := global.accounts()
	require.Len(t, unstable, 2)
	require.Equal(t, int64(1), unstable[0].AccountID)
	require.Equal(t, []MonitorDiagnosticAffectedMonitor{{ID: 7, Name: "Chat"}, {ID: 9, Name: "Responses"}}, unstable[0].AffectedMonitors)
}

type diagnosticCoverageRepo struct {
	ChannelMonitorRepository
	accounts []Account
}

func (r diagnosticCoverageRepo) ListMonitorDiagnosticAccounts(context.Context, int64) ([]Account, error) {
	return r.accounts, nil
}

func TestMonitorDiagnosticCoverage(t *testing.T) {
	groupID := int64(44)
	until := time.Now().Add(time.Minute)
	base := Account{Status: StatusActive, Schedulable: true, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
	covered, disabled, unsupported, cooldown := base, base, base, base
	covered.ID = 1
	covered.AccountGroups = []AccountGroup{{GroupID: groupID, Priority: 5}}
	disabled.ID, disabled.Schedulable = 2, false
	unsupported.ID, unsupported.Credentials = 3, map[string]any{"model_mapping": map[string]any{"gpt-5": "gpt-5"}}
	cooldown.ID, cooldown.RateLimitResetAt = 4, &until
	svc := NewChannelMonitorService(diagnosticCoverageRepo{accounts: []Account{covered, disabled, unsupported, cooldown}}, nil)
	monitor := &ChannelMonitor{GroupID: &groupID, GroupName: "Chat"}
	out, err := svc.monitorDiagnosticCoverage(context.Background(), monitor, "gpt-4")
	require.NoError(t, err)
	require.Equal(t, 4, out.TotalAccounts)
	require.Equal(t, 2, out.SchedulableAccounts)
	require.Equal(t, 1, out.ModelSupportedAccounts)
	require.True(t, out.SinglePointRisk)
	require.Equal(t, 5, out.CoveredAccounts[0].Priority)
	require.Equal(t, "disabled", out.ExcludedAccounts[0].Reason)
	require.Equal(t, "model_unsupported", out.ExcludedAccounts[1].Reason)
	require.Equal(t, "cooldown", out.ExcludedAccounts[2].Reason)
}
