package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type opsGroupHealthCaptureRepo struct {
	service.OpsRepository
	filter *service.OpsDashboardFilter
}

func (r *opsGroupHealthCaptureRepo) GetDashboardGroupHealth(_ context.Context, filter *service.OpsDashboardFilter) ([]service.OpsGroupHealthCounts, error) {
	r.filter = filter
	id := int64(2)
	return []service.OpsGroupHealthCounts{{GroupID: &id, GroupName: "Core", Platform: "openai", SuccessCount: 9, ErrorCountSLA: 1}}, nil
}

func TestOpsDashboardGroupHealthHandler(t *testing.T) {
	repo := &opsGroupHealthCaptureRepo{}
	svc := service.NewOpsService(repo, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	router := gin.New()
	const path = "/api/v1/admin/ops/dashboard/group-health"
	router.GET(path, NewOpsHandler(svc).GetDashboardGroupHealth)
	send := func(query string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path+query, nil))
		return w
	}

	w := send("?group_id=2&group_ids=9,2&mode=raw&platform=openai&time_range=30m")
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, []int64{2, 9}, repo.filter.GroupIDs)
	require.Equal(t, service.OpsQueryModeRaw, repo.filter.QueryMode)
	require.Equal(t, 30.0, repo.filter.EndTime.Sub(repo.filter.StartTime).Minutes())
	var envelope responseEnvelope
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &envelope))
	var data service.OpsGroupHealthResponse
	require.NoError(t, json.Unmarshal(envelope.Data, &data))
	require.Equal(t, []int64{2, 9}, data.GroupIDs)
	require.Equal(t, "openai", data.Platform)
	require.EqualValues(t, 10, data.TotalRequestCountSLA)
	require.InDelta(t, .9, data.OverallSLA, 1e-12)
	require.Len(t, data.Items, 1)
	require.Equal(t, "Core", data.Items[0].GroupName)

	require.Equal(t, http.StatusBadRequest, send("?group_ids=0").Code)
	svc.SetMonitoringEnabled(false)
	w = send("")
	require.Equal(t, http.StatusNotFound, w.Code)
	require.Contains(t, w.Body.String(), "OPS_DISABLED")
}
