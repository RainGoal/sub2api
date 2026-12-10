package repository

import (
	"context"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *opsRepository) requireOpsHourlyCoverage(ctx context.Context, filter *service.OpsDashboardFilter, start, end time.Time) error {
	usageJoin, usageWhere, usageArgs, next := buildUsageWhere(filter, start, end, 1)
	errorWhere, errorArgs, _ := buildErrorWhere(filter, start, end, next)
	// Ungrouped successes are always read from raw logs even for covered hours.
	usageWhere += " AND ul.group_id IS NOT NULL"
	scope, _ := opsHourlyScope(filter, 3)
	// The hourly writer emits all dimensions atomically.
	// Probe raw logs only for hours without a matching row to distinguish idle
	// hours from gaps in the pre-aggregation job's coverage.
	query := `
	WITH missing_hours AS MATERIALIZED (
		SELECT bucket_start
		FROM generate_series($1::timestamptz, $2::timestamptz - INTERVAL '1 hour', INTERVAL '1 hour') AS bucket(bucket_start)
		WHERE NOT EXISTS (
			SELECT 1 FROM ops_metrics_hourly AS hourly
			WHERE hourly.bucket_start = bucket.bucket_start AND ` + scope + `
		)
	)
	SELECT EXISTS (
		SELECT 1 FROM missing_hours
		WHERE EXISTS (
			SELECT 1 FROM usage_logs ul ` + usageJoin + ` ` + usageWhere + `
		AND ul.created_at >= missing_hours.bucket_start AND ul.created_at < missing_hours.bucket_start + INTERVAL '1 hour'
		) OR EXISTS (
			SELECT 1 FROM ops_error_logs ` + errorWhere + `
		AND created_at >= missing_hours.bucket_start AND created_at < missing_hours.bucket_start + INTERVAL '1 hour'
		)
	)`
	var missing bool
	if err := r.db.QueryRowContext(ctx, query, append(usageArgs, errorArgs...)...).Scan(&missing); err != nil {
		return err
	}
	if missing {
		return service.ErrOpsPreaggregatedNotPopulated
	}
	return nil
}
