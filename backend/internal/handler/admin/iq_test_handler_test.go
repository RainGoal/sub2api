package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type iqHandlerSettings struct {
	service.SettingRepository
	values map[string]string
}

type iqHandlerPhaseTwoRepo struct {
	service.IQTestRepository
	scheduleFilter domain.IQTestScheduleFilter
	runFilter      domain.IQTestRunFilter
}

func (r *iqHandlerPhaseTwoRepo) ListSchedules(_ context.Context, filter domain.IQTestScheduleFilter) ([]domain.IQTestSchedule, error) {
	r.scheduleFilter = filter
	return []domain.IQTestSchedule{}, nil
}

func (r *iqHandlerPhaseTwoRepo) ListRuns(_ context.Context, filter domain.IQTestRunFilter) ([]domain.IQTestRun, int64, error) {
	r.runFilter = filter
	return []domain.IQTestRun{}, 0, nil
}

func TestIQTestHandlerPhaseTwoFiltersAndRetentionValidation(t *testing.T) {
	repo := &iqHandlerPhaseTwoRepo{}
	h := NewIQTestHandler(service.NewIQTestService(repo, nil, nil, nil, nil, nil), nil)
	router := gin.New()
	router.GET("/schedules", h.ListSchedules)
	router.POST("/schedules", h.CreateSchedule)
	router.GET("/runs", h.ListRuns)
	call := func(method, path, body string, status int) {
		t.Helper()
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		require.Equal(t, status, rec.Code, rec.Body.String())
	}
	call(http.MethodGet, "/schedules?group_id=17&enabled=false", "", http.StatusOK)
	require.Equal(t, int64(17), repo.scheduleFilter.GroupID)
	require.NotNil(t, repo.scheduleFilter.Enabled)
	require.False(t, *repo.scheduleFilter.Enabled)
	call(http.MethodGet, "/schedules?enabled=maybe", "", http.StatusBadRequest)
	call(http.MethodGet, "/schedules?group_id=-1", "", http.StatusBadRequest)
	call(http.MethodPost, "/schedules", `{"max_results":0}`, http.StatusBadRequest)
	call(http.MethodPost, "/schedules", `{"max_results":201}`, http.StatusBadRequest)
	call(http.MethodGet, "/runs?schedule_id=7&batch_id=batch-7", "", http.StatusOK)
	require.Equal(t, int64(7), repo.runFilter.ScheduleID)
	require.Equal(t, "batch-7", repo.runFilter.BatchID)
	call(http.MethodGet, "/runs?schedule_id=invalid", "", http.StatusBadRequest)
}

func (s *iqHandlerSettings) GetMultiple(context.Context, []string) (map[string]string, error) {
	return s.values, nil
}

func (s *iqHandlerSettings) SetMultiple(_ context.Context, values map[string]string) error {
	s.values = values
	return nil
}

func TestIQTestHandlerSettingsAndFailClosedRun(t *testing.T) {
	repo := &iqHandlerSettings{}
	settings := service.NewSettingService(repo, nil)
	handler := NewIQTestHandler(service.NewIQTestService(nil, nil, nil, settings, nil, nil), settings)
	router := gin.New()
	router.GET("/settings", handler.GetSettings)
	router.PUT("/settings", handler.UpdateSettings)
	router.POST("/run/account", handler.RunAccount)
	call := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rec
	}
	r := call(http.MethodGet, "/settings", "")
	require.Equal(t, http.StatusOK, r.Code)
	require.Contains(t, r.Body.String(), `"iq_test_enabled":false`)
	require.Contains(t, r.Body.String(), `"iq_test_public_require_auth":true`)
	r = call(http.MethodPost, "/run/account", `{"account_id":1,"model_id":"model","prompt_id":2}`)
	require.Equal(t, http.StatusForbidden, r.Code)
	require.Contains(t, r.Body.String(), "IQ_TEST_DISABLED")
	r = call(http.MethodPut, "/settings", `{"iq_test_enabled":true}`)
	require.Equal(t, http.StatusBadRequest, r.Code)
	r = call(http.MethodPut, "/settings", `{"iq_test_enabled":true,"iq_test_public_enabled":false,"iq_test_public_require_auth":false}`)
	require.Equal(t, http.StatusOK, r.Code)
	require.Equal(t, "false", repo.values[service.SettingKeyIQTestPublicRequireAuth])
}

func TestIQTestHandlerRejectsInvalidRunOverrides(t *testing.T) {
	settings := service.NewSettingService(&iqHandlerSettings{values: map[string]string{service.SettingKeyIQTestEnabled: "true"}}, nil)
	handler := NewIQTestHandler(service.NewIQTestService(nil, nil, nil, settings, nil, nil), settings)
	router := gin.New()
	router.POST("/run/account", handler.RunAccount)
	router.POST("/run/group", handler.RunGroup)
	router.POST("/run/group-batch", handler.RunGroupBatch)
	for path, target := range map[string]string{
		"/run/account": `"account_id":1`, "/run/group": `"group_id":1`, "/run/group-batch": `"group_id":1,"top_n":2`,
	} {
		for _, override := range []string{`"reasoning_effort":"extreme"`, `"max_tokens":0`, `"max_tokens":32769`, `"timeout_seconds":0`, `"timeout_seconds":601`} {
			body := `{` + target + `,"model_id":"model","prompt_id":2,` + override + `}`
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			require.Contains(t, rec.Body.String(), "IQ_TEST_INVALID_INPUT")
		}
	}
}
