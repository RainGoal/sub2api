package service

import (
	"slices"
	"sort"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
)

type MonitorDiagnosticAffectedMonitor struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type MonitorAccountAttribution struct {
	AccountID           int64                              `json:"account_id"`
	AccountName         string                             `json:"account_name"`
	AccountType         string                             `json:"account_type"`
	Priority            int                                `json:"priority"`
	DegradedImpactCount int                                `json:"degraded_impact_count"`
	DegradedImpactRate  float64                            `json:"degraded_impact_rate"`
	ErrorImpactCount    int                                `json:"error_impact_count"`
	ErrorImpactRate     float64                            `json:"error_impact_rate"`
	ProbeTimeoutCount   int                                `json:"probe_timeout_count"`
	UpstreamErrorCount  int                                `json:"upstream_error_count"`
	StatusCodeCounts    map[int]int                        `json:"status_code_counts"`
	FinalSuccessCount   int                                `json:"final_success_count"`
	FinalSuccessAvgMs   *float64                           `json:"final_success_avg_ms"`
	LastIssueAt         *time.Time                         `json:"last_issue_at"`
	AffectedMonitors    []MonitorDiagnosticAffectedMonitor `json:"affected_monitors,omitempty"`
}

type monitorAccountStats struct {
	MonitorAccountAttribution
	latestAttempt     time.Time
	lastImpactedCheck int
	successDurationMs int64
	affected          map[int64]string
}

type monitorDiagnosticAggregation struct {
	summary MonitorDiagnosticSummary
	stats   map[int64]*monitorAccountStats
	global  bool
}

func newMonitorDiagnosticAggregation(global bool) *monitorDiagnosticAggregation {
	return &monitorDiagnosticAggregation{
		summary: MonitorDiagnosticSummary{CauseCodeCounts: make(map[string]int)},
		stats:   make(map[int64]*monitorAccountStats),
		global:  global,
	}
}

func (a *monitorDiagnosticAggregation) add(check MonitorDiagnosticCheck) {
	a.summary.TotalChecks++
	switch check.Status {
	case MonitorStatusOperational:
		a.summary.OperationalCount++
	case MonitorStatusDegraded:
		a.summary.DegradedCount++
	case MonitorStatusError, MonitorStatusFailed:
		a.summary.ErrorCount++
	}
	if check.CauseCode != "" {
		a.summary.CauseCodeCounts[check.CauseCode]++
	}

	for i, attempt := range check.Attempts {
		if attempt.AccountID <= 0 {
			continue
		}
		last := i == len(check.Attempts)-1
		failed := attempt.Outcome != domain.MonitorProbeOutcomeSuccess
		fallbackSuccess := last && !failed &&
			(check.Status == MonitorStatusOperational || check.Status == MonitorStatusDegraded)
		if fallbackSuccess {
			fallbackSuccess = slices.ContainsFunc(check.Attempts[:i], func(previous domain.MonitorProbeAttempt) bool {
				return previous.AccountID > 0 && previous.AccountID != attempt.AccountID &&
					previous.Outcome != domain.MonitorProbeOutcomeSuccess
			})
		}
		threshold := check.ThresholdMs
		if threshold <= 0 {
			threshold = int(monitorDegradedThreshold.Milliseconds())
		}
		yellow := check.Status == MonitorStatusDegraded && (failed || attempt.DurationMs > threshold)
		red := monitorAttemptHadErrorImpact(check, last, failed)
		if !failed && !fallbackSuccess && !yellow && !red {
			continue
		}
		stats := a.account(check, attempt)
		if fallbackSuccess {
			stats.FinalSuccessCount++
			stats.successDurationMs += int64(attempt.DurationMs)
		}
		stats.recordFailure(check, attempt, failed || yellow || red)
		if !yellow && !red || stats.lastImpactedCheck == a.summary.TotalChecks {
			continue
		}
		stats.lastImpactedCheck = a.summary.TotalChecks
		if yellow {
			stats.DegradedImpactCount++
		}
		if red {
			stats.ErrorImpactCount++
		}
		if a.global {
			stats.affected[check.MonitorID] = check.MonitorName
		}
	}
}

func monitorAttemptHadErrorImpact(check MonitorDiagnosticCheck, last, failed bool) bool {
	if check.Status != MonitorStatusError && check.Status != MonitorStatusFailed {
		return false
	}
	switch check.CauseCode {
	case "error_empty_response", "error_challenge_mismatch":
		return last
	default:
		return failed
	}
}

func (a *monitorDiagnosticAggregation) account(check MonitorDiagnosticCheck, attempt domain.MonitorProbeAttempt) *monitorAccountStats {
	stats := a.stats[attempt.AccountID]
	if stats == nil {
		stats = &monitorAccountStats{
			MonitorAccountAttribution: MonitorAccountAttribution{
				AccountID: attempt.AccountID, StatusCodeCounts: make(map[int]int),
			},
		}
		if a.global {
			stats.affected = make(map[int64]string)
		}
		a.stats[attempt.AccountID] = stats
	}
	if stats.latestAttempt.IsZero() || check.CheckedAt.After(stats.latestAttempt) {
		stats.latestAttempt = check.CheckedAt
		stats.AccountName = attempt.AccountName
		stats.AccountType = attempt.AccountType
		stats.Priority = attempt.Priority
	}
	return stats
}

func (s *monitorAccountStats) recordFailure(check MonitorDiagnosticCheck, attempt domain.MonitorProbeAttempt, issue bool) {
	switch attempt.Outcome {
	case domain.MonitorProbeOutcomeTimeout:
		s.ProbeTimeoutCount++
	case domain.MonitorProbeOutcomeUpstreamError:
		s.UpstreamErrorCount++
		if attempt.StatusCode > 0 {
			s.StatusCodeCounts[attempt.StatusCode]++
		}
	}
	if issue && (s.LastIssueAt == nil || check.CheckedAt.After(*s.LastIssueAt)) {
		checkedAt := check.CheckedAt.UTC()
		s.LastIssueAt = &checkedAt
	}
}

func (a *monitorDiagnosticAggregation) accounts() []MonitorAccountAttribution {
	out := make([]MonitorAccountAttribution, 0, len(a.stats))
	for _, stats := range a.stats {
		if a.global && len(stats.affected) == 0 {
			continue
		}
		row := stats.MonitorAccountAttribution
		row.DegradedImpactRate = float64(row.DegradedImpactCount) / float64(a.summary.TotalChecks)
		row.ErrorImpactRate = float64(row.ErrorImpactCount) / float64(a.summary.TotalChecks)
		if row.FinalSuccessCount > 0 {
			avg := float64(stats.successDurationMs) / float64(row.FinalSuccessCount)
			row.FinalSuccessAvgMs = &avg
		}
		for id, name := range stats.affected {
			row.AffectedMonitors = append(row.AffectedMonitors, MonitorDiagnosticAffectedMonitor{ID: id, Name: name})
		}
		sort.Slice(row.AffectedMonitors, func(i, j int) bool { return row.AffectedMonitors[i].ID < row.AffectedMonitors[j].ID })
		out = append(out, row)
	}
	sort.Slice(out, func(i, j int) bool {
		left, right := out[i], out[j]
		if left.ErrorImpactCount != right.ErrorImpactCount {
			return left.ErrorImpactCount > right.ErrorImpactCount
		}
		if left.DegradedImpactCount != right.DegradedImpactCount {
			return left.DegradedImpactCount > right.DegradedImpactCount
		}
		return left.AccountID < right.AccountID
	})
	return out
}
