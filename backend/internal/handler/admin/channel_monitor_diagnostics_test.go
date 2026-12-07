package admin

import (
	"encoding/json"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestChannelMonitorRunDiagnosticProjection(t *testing.T) {
	legacy, err := json.Marshal(checkResultToResponse(&service.CheckResult{Model: "gpt-5"}))
	require.NoError(t, err)
	require.NotContains(t, string(legacy), `"diagnostic":`)

	trace, err := json.Marshal(checkResultToResponse(&service.CheckResult{
		Model: "gpt-5",
		Diagnostic: &domain.MonitorProbeDiagnostic{
			ProbeID:  "test-probe-id",
			Attempts: []domain.MonitorProbeAttempt{{AccountID: 42, DurationMs: 500, Outcome: domain.MonitorProbeOutcomeSuccess}},
		},
	}))
	require.NoError(t, err)
	require.Contains(t, string(trace), `"diagnostic":`)
	require.Contains(t, string(trace), `"account_id":42`)
}
