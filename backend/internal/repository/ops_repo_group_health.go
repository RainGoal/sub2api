package repository

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

const opsGroupHealthColumns = `group_id, platform, success_count, error_count_total,
	business_limited_count, error_count_sla, upstream_error_count_excl_429_529,
	upstream_429_count, upstream_529_count`

func (r *opsRepository) GetDashboardGroupHealth(ctx context.Context, filter *service.OpsDashboardFilter) ([]service.OpsGroupHealthCounts, error) {
	if r == nil || r.db == nil || filter == nil {
		return nil, fmt.Errorf("ops repository and filter are required")
	}
	start, end := filter.StartTime.UTC(), filter.EndTime.UTC()
	fullStart := utcCeilToHour(start)
	fullEnd := utcFloorToHour(preaggSafeEnd(end))
	if !filter.QueryMode.IsValid() || filter.QueryMode == service.OpsQueryModeRaw || !fullStart.Before(fullEnd) {
		return r.queryRawGroupHealth(ctx, filter, start, end)
	}

	if err := r.requireOpsHourlyCoverage(ctx, filter, fullStart, fullEnd); err != nil {
		if errors.Is(err, service.ErrOpsPreaggregatedNotPopulated) && filter.QueryMode == service.OpsQueryModeAuto {
			return r.queryRawGroupHealth(ctx, filter, start, end)
		}
		return nil, err
	}

	hourly, err := r.queryHourlyGroupHealth(ctx, filter, fullStart, fullEnd)
	if err != nil {
		return nil, err
	}

	if !hasOpsGroupFilter(filter) {
		successCount, _, err := r.queryUngroupedUsageCounts(ctx, filter, fullStart, fullEnd)
		if err != nil {
			return nil, err
		}
		if successCount > 0 {
			hourly = append(hourly, service.OpsGroupHealthCounts{SuccessCount: successCount})
		}
	}

	head, err := r.queryRawGroupHealth(ctx, filter, start, fullStart)
	if err != nil {
		return nil, err
	}
	tail, err := r.queryRawGroupHealth(ctx, filter, fullEnd, end)
	if err != nil {
		return nil, err
	}
	return mergeOpsGroupHealth(hourly, head, tail), nil
}

func (r *opsRepository) queryRawGroupHealth(ctx context.Context, filter *service.OpsDashboardFilter, start, end time.Time) ([]service.OpsGroupHealthCounts, error) {
	if !start.Before(end) {
		return nil, nil
	}
	usageJoin, usageWhere, usageArgs, next := buildUsageWhere(filter, start, end, 1)
	errorWhere, errorArgs, _ := buildErrorWhere(filter, start, end, next)
	source := `
	SELECT ul.group_id, NULL::text, COUNT(*), 0, 0, 0, 0, 0, 0
	FROM usage_logs ul ` + usageJoin + ` ` + usageWhere + `
	GROUP BY ul.group_id
	UNION ALL
	SELECT group_id, MAX(platform), 0, ` + opsErrorCountColumns + `
	FROM ops_error_logs ` + errorWhere + `
	GROUP BY group_id`
	return r.queryGroupHealthRows(ctx, source, append(usageArgs, errorArgs...)...)
}

func (r *opsRepository) queryHourlyGroupHealth(ctx context.Context, filter *service.OpsDashboardFilter, start, end time.Time) ([]service.OpsGroupHealthCounts, error) {
	args := []any{start, end}
	platform := strings.ToLower(strings.TrimSpace(filter.Platform))
	condition, arg := opsGroupCondition("group_id", len(args)+1, filter.GroupID, filter.GroupIDs)
	selected := condition
	if selected == "" {
		selected = "group_id IS NOT NULL"
	} else {
		args = append(args, arg)
	}
	rollup := "platform IS NULL"
	platformWhere := ""
	if platform != "" {
		rollup = fmt.Sprintf("platform = $%d", len(args)+1)
		platformWhere = " AND " + rollup
		args = append(args, platform)
	}

	source := `SELECT ` + opsGroupHealthColumns + `
	FROM ops_metrics_hourly
	WHERE bucket_start >= $1 AND bucket_start < $2 AND ` + selected + platformWhere
	if condition == "" {
		// The matching rollup includes unattributed traffic. Its difference
		// from the group rows is returned as an ungrouped total.
		source += ` UNION ALL SELECT ` + opsGroupHealthColumns + `
		FROM ops_metrics_hourly
		WHERE bucket_start >= $1 AND bucket_start < $2 AND group_id IS NULL AND ` + rollup
	}
	counts, err := r.queryGroupHealthRows(ctx, source, args...)
	if err != nil {
		return nil, err
	}
	if condition == "" && len(counts) > 0 {
		var rollupCounts *service.OpsGroupHealthCounts
		for i := range counts {
			if counts[i].GroupID == nil {
				rollupCounts = &counts[i]
				break
			}
		}
		if rollupCounts == nil {
			return nil, service.ErrOpsPreaggregatedNotPopulated
		}
		for _, group := range counts {
			if group.GroupID == nil {
				continue
			}
			rollupCounts.SuccessCount -= group.SuccessCount
			rollupCounts.ErrorCountTotal -= group.ErrorCountTotal
			rollupCounts.BusinessLimitedCount -= group.BusinessLimitedCount
			rollupCounts.ErrorCountSLA -= group.ErrorCountSLA
			rollupCounts.UpstreamErrorCountExcl429529 -= group.UpstreamErrorCountExcl429529
			rollupCounts.Upstream429Count -= group.Upstream429Count
			rollupCounts.Upstream529Count -= group.Upstream529Count
		}
	}
	return counts, nil
}

func (r *opsRepository) queryGroupHealthRows(ctx context.Context, source string, args ...any) ([]service.OpsGroupHealthCounts, error) {
	query := `
	WITH metrics(` + opsGroupHealthColumns + `) AS (` + source + `)
	SELECT m.group_id, COALESCE(g.name, ''), COALESCE(NULLIF(g.platform, ''), MAX(m.platform), ''),
		SUM(m.success_count), SUM(m.error_count_total), SUM(m.business_limited_count),
		SUM(m.error_count_sla), SUM(m.upstream_error_count_excl_429_529),
		SUM(m.upstream_429_count), SUM(m.upstream_529_count)
	FROM metrics m
	LEFT JOIN groups g ON g.id = m.group_id
	GROUP BY m.group_id, g.name, g.platform`
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var counts []service.OpsGroupHealthCounts
	for rows.Next() {
		var row service.OpsGroupHealthCounts
		if err := rows.Scan(&row.GroupID, &row.GroupName, &row.Platform,
			&row.SuccessCount, &row.ErrorCountTotal, &row.BusinessLimitedCount, &row.ErrorCountSLA,
			&row.UpstreamErrorCountExcl429529, &row.Upstream429Count, &row.Upstream529Count); err != nil {
			return nil, err
		}
		counts = append(counts, row)
	}
	return counts, rows.Err()
}

func mergeOpsGroupHealth(segments ...[]service.OpsGroupHealthCounts) []service.OpsGroupHealthCounts {
	byGroup := make(map[int64]service.OpsGroupHealthCounts)
	for _, segment := range segments {
		for _, part := range segment {
			id := int64(0)
			if part.GroupID != nil {
				id = *part.GroupID
			}
			total := byGroup[id]
			total.GroupID = part.GroupID
			total.GroupName = part.GroupName
			total.Platform = max(total.Platform, part.Platform)
			total.SuccessCount += part.SuccessCount
			total.ErrorCountTotal += part.ErrorCountTotal
			total.BusinessLimitedCount += part.BusinessLimitedCount
			total.ErrorCountSLA += part.ErrorCountSLA
			total.UpstreamErrorCountExcl429529 += part.UpstreamErrorCountExcl429529
			total.Upstream429Count += part.Upstream429Count
			total.Upstream529Count += part.Upstream529Count
			byGroup[id] = total
		}
	}
	ids := make([]int64, 0, len(byGroup))
	for id := range byGroup {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	result := make([]service.OpsGroupHealthCounts, 0, len(ids))
	for _, id := range ids {
		result = append(result, byGroup[id])
	}
	return result
}
