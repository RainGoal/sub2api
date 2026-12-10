package repository

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func groupHealthTestRows() *sqlmock.Rows {
	return sqlmock.NewRows([]string{"group_id", "group_name", "platform", "success_count", "error_count_total",
		"business_limited_count", "error_count_sla", "upstream_error_count_excl_429_529", "upstream_429_count", "upstream_529_count"})
}

func TestOpsGroupHealthRawMultiGroup(t *testing.T) {
	db, mock := newSQLMock(t)
	start := time.Date(2025, 1, 1, 9, 15, 0, 0, time.UTC)
	end := start.Add(2 * time.Hour)
	mock.ExpectQuery(`ul\.group_id = ANY\(\$3\).*is_count_tokens = FALSE AND group_id = ANY\(\$7\)`).
		WithArgs(start, end, "{2,5}", "openai", start, end, "{2,5}", "openai").
		WillReturnRows(groupHealthTestRows().
			AddRow(2, "core", "openai", 100, 9, 3, 6, 1, 2, 1).
			AddRow(5, "edge", "openai", 20, 7, 0, 7, 3, 0, 0))

	got, err := (&opsRepository{db: db}).GetDashboardGroupHealth(context.Background(), &service.OpsDashboardFilter{
		StartTime: start, EndTime: end, GroupIDs: []int64{2, 5}, Platform: "openai", QueryMode: service.OpsQueryModeRaw,
	})
	require.NoError(t, err)
	require.Len(t, got, 2)
	require.EqualValues(t, 2, *got[0].GroupID)
	require.EqualValues(t, 100, got[0].SuccessCount)
	require.EqualValues(t, 3, got[0].BusinessLimitedCount)
	require.EqualValues(t, 6, got[0].ErrorCountSLA)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestOpsGroupHealthPreaggMultiGroupRawFragments(t *testing.T) {
	db, mock := newSQLMock(t)
	start := time.Date(2025, 1, 1, 9, 15, 0, 0, time.UTC)
	end := time.Date(2025, 1, 1, 12, 20, 0, 0, time.UTC)
	fullStart, fullEnd := utcCeilToHour(start), utcFloorToHour(end)
	args := "{2,5}"
	mock.ExpectQuery(`WITH missing_hours.*hourly.bucket_start = bucket.bucket_start AND group_id = ANY\(\$3\)`).
		WithArgs(fullStart, fullEnd, args, fullStart, fullEnd, args).
		WillReturnRows(sqlmock.NewRows([]string{"missing"}).AddRow(false))
	mock.ExpectQuery(`FROM ops_metrics_hourly WHERE bucket_start >= \$1 AND bucket_start < \$2 AND group_id = ANY\(\$3\)\) SELECT`).
		WithArgs(fullStart, fullEnd, args).
		WillReturnRows(groupHealthTestRows().
			AddRow(2, "core", "openai", 100, 9, 3, 6, 1, 2, 1).
			AddRow(5, "edge", "openai", 20, 7, 0, 7, 3, 0, 0))
	mock.ExpectQuery(`ul\.group_id = ANY\(\$3\).*group_id = ANY\(\$6\)`).
		WithArgs(start, fullStart, args, start, fullStart, args).
		WillReturnRows(groupHealthTestRows().
			AddRow(2, "core", "openai", 10, 1, 0, 1, 0, 0, 1))
	mock.ExpectQuery(`ul\.group_id = ANY\(\$3\).*group_id = ANY\(\$6\)`).
		WithArgs(fullEnd, end, args, fullEnd, end, args).
		WillReturnRows(groupHealthTestRows().
			AddRow(5, "edge", "openai", 3, 2, 2, 0, 0, 0, 0))

	got, err := (&opsRepository{db: db}).GetDashboardGroupHealth(context.Background(), &service.OpsDashboardFilter{
		StartTime: start, EndTime: end, GroupIDs: []int64{2, 5}, QueryMode: service.OpsQueryModePreagg,
	})
	require.NoError(t, err)
	require.Len(t, got, 2)
	require.EqualValues(t, 2, *got[0].GroupID)
	require.EqualValues(t, 110, got[0].SuccessCount)
	require.EqualValues(t, 7, got[0].ErrorCountSLA)
	require.EqualValues(t, 2, got[0].Upstream529Count)
	require.EqualValues(t, 5, *got[1].GroupID)
	require.EqualValues(t, 23, got[1].SuccessCount)
	require.EqualValues(t, 2, got[1].BusinessLimitedCount)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestOpsGroupHealthPreaggRetainsUngroupedVolume(t *testing.T) {
	db, mock := newSQLMock(t)
	start := time.Date(2025, 1, 1, 9, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	mock.ExpectQuery("WITH missing_hours").WithArgs(start, end, start, end).
		WillReturnRows(sqlmock.NewRows([]string{"missing"}).AddRow(false))
	mock.ExpectQuery("group_id IS NOT NULL.*UNION ALL.*group_id IS NULL AND platform IS NULL").
		WithArgs(start, end).
		WillReturnRows(groupHealthTestRows().
			AddRow(nil, "", "", 100, 12, 4, 8, 3, 2, 1).
			AddRow(2, "core", "openai", 100, 9, 3, 6, 1, 2, 1))
	mock.ExpectQuery(`FROM usage_logs ul WHERE ul\.created_at >= \$1 AND ul\.created_at < \$2 AND ul\.group_id IS NULL`).
		WithArgs(start, end).
		WillReturnRows(sqlmock.NewRows([]string{"success_count", "token_consumed"}).AddRow(11, 100))

	got, err := (&opsRepository{db: db}).GetDashboardGroupHealth(context.Background(), &service.OpsDashboardFilter{
		StartTime: start, EndTime: end, QueryMode: service.OpsQueryModePreagg,
	})
	require.NoError(t, err)
	require.Len(t, got, 2)
	require.Nil(t, got[0].GroupID)
	require.EqualValues(t, 11, got[0].SuccessCount)
	require.EqualValues(t, 2, got[0].ErrorCountSLA)
	require.EqualValues(t, 100, got[1].SuccessCount)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestOpsGroupHealthIncompleteHourlyCoverage(t *testing.T) {
	start := time.Date(2025, 1, 1, 9, 0, 0, 0, time.UTC)
	end := start.Add(2 * time.Hour)
	for _, mode := range []service.OpsQueryMode{service.OpsQueryModeAuto, service.OpsQueryModePreagg} {
		t.Run(string(mode), func(t *testing.T) {
			db, mock := newSQLMock(t)
			mock.ExpectQuery("WITH missing_hours").
				WithArgs(start, end, "{2,5}", start, end, "{2,5}").
				WillReturnRows(sqlmock.NewRows([]string{"missing"}).AddRow(true))
			if mode == service.OpsQueryModeAuto {
				mock.ExpectQuery(`ul\.group_id = ANY\(\$3\).*group_id = ANY\(\$6\)`).
					WithArgs(start, end, "{2,5}", start, end, "{2,5}").
					WillReturnRows(groupHealthTestRows().AddRow(2, "core", "openai", 100, 9, 3, 6, 1, 2, 1))
			}
			got, err := (&opsRepository{db: db}).GetDashboardGroupHealth(context.Background(), &service.OpsDashboardFilter{
				StartTime: start, EndTime: end, GroupIDs: []int64{2, 5}, QueryMode: mode,
			})
			if mode == service.OpsQueryModePreagg {
				require.ErrorIs(t, err, service.ErrOpsPreaggregatedNotPopulated)
			} else {
				require.NoError(t, err)
				require.Len(t, got, 1)
			}
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestOpsDashboardHourlyRowsUseMultiGroupPredicate(t *testing.T) {
	db, mock := newSQLMock(t)
	start := time.Date(2025, 1, 1, 9, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	mock.ExpectQuery(`FROM ops_metrics_hourly WHERE bucket_start >= \$1 AND bucket_start < \$2 AND group_id = ANY\(\$3\) AND platform = \$4 ORDER BY`).
		WithArgs(start, end, "{2,5}", "openai").
		WillReturnRows(sqlmock.NewRows([]string{"bucket_start"}))

	_, err := (&opsRepository{db: db}).listHourlyMetricsRows(context.Background(), &service.OpsDashboardFilter{
		GroupIDs: []int64{2, 5}, Platform: "openai",
	}, start, end)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}
