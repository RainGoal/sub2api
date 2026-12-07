//go:build integration

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestChannelMonitorDiagnosticHistoryRoundTrip(t *testing.T) {
	ctx := context.Background()
	repo := NewChannelMonitorRepository(integrationEntClient, integrationDB)
	monitor := &service.ChannelMonitor{
		Name: "diagnostic-history-roundtrip", Provider: service.MonitorProviderOpenAI,
		Endpoint: "https://api.openai.com", APIKey: "encrypted", PrimaryModel: "gpt-test",
		Enabled: true, IntervalSeconds: 60,
	}
	require.NoError(t, repo.Create(ctx, monitor))
	t.Cleanup(func() { _ = repo.Delete(ctx, monitor.ID) })

	now := time.Now().UTC().Truncate(time.Microsecond)
	diagnostic := &domain.MonitorProbeDiagnostic{
		Version: 1, ProbeID: "roundtrip-test", CauseCode: "error_all_candidates_failed", DegradedThresholdMs: 12000,
		Attempts: []domain.MonitorProbeAttempt{{AccountID: 42, StatusCode: 504, Outcome: domain.MonitorProbeOutcomeTimeout}},
	}
	require.NoError(t, repo.InsertHistoryBatch(ctx, []*service.ChannelMonitorHistoryRow{
		{MonitorID: monitor.ID, Model: "gpt-test", Status: "operational", CheckedAt: now.Add(-time.Minute)},
		{MonitorID: monitor.ID, Model: "gpt-test", Status: "error", CheckedAt: now, Diagnostic: diagnostic},
		{MonitorID: monitor.ID, Model: "gpt-extra", Status: "degraded", CheckedAt: now.Add(-time.Minute), Diagnostic: diagnostic},
	}))

	query := service.MonitorDiagnosticQuery{MonitorID: monitor.ID, Model: "gpt-test", Limit: 10, Since: now.Add(-time.Hour), Until: now}
	items, err := repo.ListMonitorDiagnosticItems(ctx, query)
	require.NoError(t, err)
	require.Len(t, items, 2)
	require.Equal(t, diagnostic, items[0].Diagnostic)
	require.Nil(t, items[1].Diagnostic)
	query.Status = "error"
	items, err = repo.ListMonitorDiagnosticItems(ctx, query)
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, diagnostic, items[0].Diagnostic)
	var checks []service.MonitorDiagnosticCheck
	require.NoError(t, repo.VisitMonitorDiagnosticChecks(ctx, query, func(check service.MonitorDiagnosticCheck) {
		checks = append(checks, check)
	}))
	require.Len(t, checks, 2, "single-monitor aggregate includes all statuses regardless of timeline filter")
	query.MonitorID = 0
	checks = nil
	require.NoError(t, repo.VisitMonitorDiagnosticChecks(ctx, query, func(check service.MonitorDiagnosticCheck) {
		if check.MonitorID == monitor.ID {
			checks = append(checks, check)
		}
	}))
	require.Len(t, checks, 2, "global aggregate includes all models but only abnormal traced checks")
	require.Equal(t, monitor.Name, checks[0].MonitorName)
	require.Equal(t, diagnostic.Attempts, checks[0].Attempts)
}
