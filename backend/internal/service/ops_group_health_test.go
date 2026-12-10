package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestCalculateOpsGroupHealth(t *testing.T) {
	bad, good := int64(1), int64(2)
	counts := []OpsGroupHealthCounts{
		{GroupID: &bad, SuccessCount: 30, ErrorCountSLA: 20, ErrorCountTotal: 24, BusinessLimitedCount: 4, UpstreamErrorCountExcl429529: 12, Upstream429Count: 3, Upstream529Count: 5},
		{GroupID: &good, SuccessCount: 100, ErrorCountSLA: 5, ErrorCountTotal: 5},
		{SuccessCount: 40, ErrorCountSLA: 5},
	}
	got := calculateOpsGroupHealth(&OpsDashboardFilter{}, counts)
	require.EqualValues(t, 170, got.TotalSuccessCount)
	require.EqualValues(t, 30, got.TotalErrorCountSLA)
	require.EqualValues(t, 200, got.TotalRequestCountSLA)
	require.InDelta(t, .85, got.OverallSLA, 1e-12)
	require.Len(t, got.Items, 2)
	item := got.Items[0]
	require.EqualValues(t, 54, item.RequestCountTotal)
	require.EqualValues(t, 50, item.RequestCountSLA)
	require.EqualValues(t, 4, item.BusinessLimitedCount)
	require.InDelta(t, .6, item.SLA, 1e-12)
	require.InDelta(t, .4, item.ErrorRate, 1e-12)
	require.InDelta(t, .24, item.UpstreamErrorRate, 1e-12)
	require.InDelta(t, 20.0/30, item.ErrorShare, 1e-12)
	require.InDelta(t, 140.0/150-.85, item.SLADrag, 1e-12)
	require.Negative(t, got.Items[1].SLADrag)

	sole := calculateOpsGroupHealth(&OpsDashboardFilter{GroupID: &good}, []OpsGroupHealthCounts{{GroupID: &good, SuccessCount: 100, UpstreamErrorCountExcl429529: 101}})
	require.Equal(t, []int64{good}, sole.GroupIDs)
	require.Zero(t, sole.Items[0].ErrorShare)
	require.Zero(t, sole.Items[0].SLADrag)
	require.Equal(t, 1.0, sole.OverallSLA)
	require.Equal(t, 1.0, sole.Items[0].UpstreamErrorRate)
	require.EqualValues(t, 101, sole.Items[0].UpstreamErrorCountExcl429529)
	empty := calculateOpsGroupHealth(&OpsDashboardFilter{}, nil)
	require.Zero(t, empty.OverallSLA)
	require.Equal(t, []OpsGroupHealthItem{}, empty.Items)
}

type groupHealthRepoStub struct {
	OpsRepository
	modes []OpsQueryMode
}

func (r *groupHealthRepoStub) GetDashboardGroupHealth(_ context.Context, filter *OpsDashboardFilter) ([]OpsGroupHealthCounts, error) {
	r.modes = append(r.modes, filter.QueryMode)
	if filter.QueryMode != OpsQueryModeRaw {
		return nil, ErrOpsPreaggregatedNotPopulated
	}
	return nil, nil
}

func TestGetDashboardGroupHealthQueryModes(t *testing.T) {
	repo := &groupHealthRepoStub{}
	svc := &OpsService{opsRepo: repo}
	start := time.Now()
	filter := &OpsDashboardFilter{StartTime: start, EndTime: start.Add(time.Hour), QueryMode: OpsQueryModeAuto}
	_, err := svc.GetDashboardGroupHealth(context.Background(), filter)
	require.NoError(t, err)
	require.Equal(t, []OpsQueryMode{OpsQueryModeAuto, OpsQueryModeRaw}, repo.modes)

	repo.modes = nil
	filter.QueryMode = OpsQueryModePreagg
	_, err = svc.GetDashboardGroupHealth(context.Background(), filter)
	require.ErrorContains(t, err, "not populated yet")
	require.Equal(t, []OpsQueryMode{OpsQueryModePreagg}, repo.modes)
}
