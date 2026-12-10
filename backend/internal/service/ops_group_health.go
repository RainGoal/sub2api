package service

import (
	"context"
	"errors"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// OpsGroupHealthCounts holds the additive metrics for a group. A nil GroupID
// represents activity without a group and contributes to the overview totals.
type OpsGroupHealthCounts struct {
	GroupID                      *int64 `json:"group_id"`
	GroupName                    string `json:"group_name"`
	Platform                     string `json:"platform"`
	SuccessCount                 int64  `json:"success_count"`
	ErrorCountTotal              int64  `json:"error_count_total"`
	ErrorCountSLA                int64  `json:"error_count_sla"`
	BusinessLimitedCount         int64  `json:"business_limited_count"`
	UpstreamErrorCountExcl429529 int64  `json:"upstream_error_count_excl_429_529"`
	Upstream429Count             int64  `json:"upstream_429_count"`
	Upstream529Count             int64  `json:"upstream_529_count"`
}

type OpsGroupHealthItem struct {
	OpsGroupHealthCounts
	RequestCountTotal int64   `json:"request_count_total"`
	RequestCountSLA   int64   `json:"request_count_sla"`
	SLA               float64 `json:"sla"`
	ErrorRate         float64 `json:"error_rate"`
	UpstreamErrorRate float64 `json:"upstream_error_rate"`
	ErrorShare        float64 `json:"error_share"`
	SLADrag           float64 `json:"sla_drag"`
}

type OpsGroupHealthResponse struct {
	StartTime            time.Time            `json:"start_time"`
	EndTime              time.Time            `json:"end_time"`
	Platform             string               `json:"platform"`
	GroupIDs             []int64              `json:"group_ids,omitempty"`
	TotalSuccessCount    int64                `json:"total_success_count"`
	TotalErrorCountSLA   int64                `json:"total_error_count_sla"`
	TotalRequestCountSLA int64                `json:"total_request_count_sla"`
	OverallSLA           float64              `json:"overall_sla"`
	Items                []OpsGroupHealthItem `json:"items"`
}

func (s *OpsService) GetDashboardGroupHealth(ctx context.Context, filter *OpsDashboardFilter) (*OpsGroupHealthResponse, error) {
	if err := s.RequireMonitoringEnabled(ctx); err != nil {
		return nil, err
	}
	if s.opsRepo == nil {
		return nil, infraerrors.ServiceUnavailable("OPS_REPO_UNAVAILABLE", "Ops repository not available")
	}
	if filter == nil || filter.StartTime.IsZero() || filter.EndTime.IsZero() || filter.StartTime.After(filter.EndTime) {
		return nil, infraerrors.BadRequest("OPS_TIME_RANGE_INVALID", "A valid start_time/end_time range is required")
	}
	filter = cloneOpsFilterWithMode(filter, s.resolveOpsQueryMode(ctx, filter.QueryMode))
	counts, err := s.opsRepo.GetDashboardGroupHealth(ctx, filter)
	if shouldFallbackOpsPreagg(filter, err) {
		counts, err = s.opsRepo.GetDashboardGroupHealth(ctx, cloneOpsFilterWithMode(filter, OpsQueryModeRaw))
	}
	if errors.Is(err, ErrOpsPreaggregatedNotPopulated) {
		return nil, infraerrors.Conflict("OPS_PREAGG_NOT_READY", "Pre-aggregated ops metrics are not populated yet")
	}
	if err != nil {
		return nil, err
	}
	return calculateOpsGroupHealth(filter, counts), nil
}

func calculateOpsGroupHealth(filter *OpsDashboardFilter, counts []OpsGroupHealthCounts) *OpsGroupHealthResponse {
	result := &OpsGroupHealthResponse{
		StartTime: filter.StartTime,
		EndTime:   filter.EndTime,
		Platform:  filter.Platform,
		GroupIDs:  filter.GroupIDs,
		Items:     make([]OpsGroupHealthItem, 0, len(counts)),
	}
	if len(result.GroupIDs) == 0 && filter.GroupID != nil {
		result.GroupIDs = []int64{*filter.GroupID}
	}
	for _, group := range counts {
		result.TotalSuccessCount += group.SuccessCount
		result.TotalErrorCountSLA += group.ErrorCountSLA
	}
	result.TotalRequestCountSLA = result.TotalSuccessCount + result.TotalErrorCountSLA
	result.OverallSLA = opsHealthRatio(result.TotalSuccessCount, result.TotalRequestCountSLA)
	for _, group := range counts {
		if group.GroupID == nil {
			continue
		}
		requestsSLA := group.SuccessCount + group.ErrorCountSLA
		item := OpsGroupHealthItem{
			OpsGroupHealthCounts: group,
			RequestCountTotal:    group.SuccessCount + group.ErrorCountTotal,
			RequestCountSLA:      requestsSLA,
			SLA:                  opsHealthRatio(group.SuccessCount, requestsSLA),
			ErrorRate:            opsHealthRatio(group.ErrorCountSLA, requestsSLA),
			// Recovered upstream failures can outnumber SLA requests in a short window.
			UpstreamErrorRate: min(1, opsHealthRatio(group.UpstreamErrorCountExcl429529, requestsSLA)),
			ErrorShare:        opsHealthRatio(group.ErrorCountSLA, result.TotalErrorCountSLA),
		}
		if remaining := result.TotalRequestCountSLA - requestsSLA; remaining > 0 {
			item.SLADrag = opsHealthRatio(result.TotalSuccessCount-group.SuccessCount, remaining) - result.OverallSLA
		}
		result.Items = append(result.Items, item)
	}
	return result
}

func opsHealthRatio(numerator, denominator int64) float64 {
	if denominator <= 0 {
		return 0
	}
	return float64(numerator) / float64(denominator)
}
