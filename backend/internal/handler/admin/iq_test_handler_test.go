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

type iqHandlerJudgeRepo struct{ service.IQTestRepository }

func (iqHandlerJudgeRepo) QueueJudge(_ context.Context, id int64) (*domain.IQTestRun, error) {
	switch id {
	case 1:
		return &domain.IQTestRun{ID: id, Status: domain.IQTestStatusSuccess, JudgeStatus: domain.IQTestJudgePending}, nil
	case 2:
		return nil, domain.ErrIQTestConflict
	case 3:
		return nil, domain.ErrIQTestNotSuccessful
	default:
		return nil, domain.ErrIQTestNotFound
	}
}

func (iqHandlerJudgeRepo) StartJudge(context.Context, int64) error { return domain.ErrIQTestConflict }

func (iqHandlerJudgeRepo) FinishJudge(context.Context, *domain.IQTestRun) error { return nil }

type iqHandlerJudgeAccounts struct{ service.AccountRepository }

type iqHandlerPromptRepo struct {
	service.IQTestRepository
	prompt domain.IQTestPrompt
}

func (r *iqHandlerPromptRepo) GetPrompt(context.Context, int64) (*domain.IQTestPrompt, error) {
	return &r.prompt, nil
}

func (r *iqHandlerPromptRepo) CreatePrompt(_ context.Context, prompt *domain.IQTestPrompt) error {
	r.prompt = *prompt
	return nil
}

func (r *iqHandlerPromptRepo) UpdatePrompt(_ context.Context, prompt *domain.IQTestPrompt) error {
	r.prompt = *prompt
	return nil
}

func (iqHandlerJudgeAccounts) ExistsByID(_ context.Context, id int64) (bool, error) {
	return id == 7, nil
}

func (r *iqHandlerPhaseTwoRepo) ListSchedules(_ context.Context, filter domain.IQTestScheduleFilter) ([]domain.IQTestSchedule, error) {
	r.scheduleFilter = filter
	return []domain.IQTestSchedule{}, nil
}

func (r *iqHandlerPhaseTwoRepo) ListRuns(_ context.Context, filter domain.IQTestRunFilter) ([]domain.IQTestRun, int64, error) {
	r.runFilter = filter
	return []domain.IQTestRun{}, 0, nil
}

func (*iqHandlerPhaseTwoRepo) ListOverviewRuns(context.Context) ([]domain.IQTestOverviewRun, error) {
	return nil, nil
}

func TestIQTestHandlerPhaseTwoFiltersAndRetentionValidation(t *testing.T) {
	repo := &iqHandlerPhaseTwoRepo{}
	h := NewIQTestHandler(service.NewIQTestService(repo, nil, nil, nil, nil, nil), nil)
	router := gin.New()
	router.GET("/schedules", h.ListSchedules)
	router.POST("/schedules", h.CreateSchedule)
	router.GET("/runs", h.ListRuns)
	router.GET("/overview", h.GetOverview)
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
	call(http.MethodGet, "/runs?admin_verdict=normal&auto_verdict=degraded", "", http.StatusOK)
	require.Equal(t, "normal", repo.runFilter.AdminVerdict)
	require.Equal(t, "degraded", repo.runFilter.AutoVerdict)
	call(http.MethodGet, "/runs?auto_verdict=unknown", "", http.StatusBadRequest)
	call(http.MethodGet, "/overview", "", http.StatusOK)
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

func TestIQTestHandlerJudgeSettingsAndRejudgeResponses(t *testing.T) {
	settings := service.NewSettingService(&iqHandlerSettings{}, nil)
	svc := service.NewIQTestService(iqHandlerJudgeRepo{}, iqHandlerJudgeAccounts{}, nil, settings, nil, nil)
	defer svc.Stop()
	h := NewIQTestHandler(svc, settings)
	router := gin.New()
	router.PUT("/settings", h.UpdateSettings)
	router.POST("/runs/:id/rejudge", h.RejudgeRun)
	call := func(method, path, body string, status int) string {
		t.Helper()
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		require.Equal(t, status, rec.Code, rec.Body.String())
		return rec.Body.String()
	}
	const prefix = `{"iq_test_enabled":true,"iq_test_public_enabled":false,"iq_test_public_require_auth":true`
	call(http.MethodPost, "/runs/1/rejudge", "", http.StatusBadRequest)
	call(http.MethodPut, "/settings", prefix+`,"iq_test_judge_enabled":true,"iq_test_judge_account_id":9,"iq_test_judge_model_id":"judge"}`, http.StatusBadRequest)
	call(http.MethodPut, "/settings", prefix+`,"iq_test_judge_timeout_seconds":0}`, http.StatusBadRequest)
	result := call(http.MethodPut, "/settings", prefix+`,"iq_test_judge_enabled":true,"iq_test_judge_account_id":7,"iq_test_judge_model_id":" judge "}`, http.StatusOK)
	require.Contains(t, result, `"iq_test_judge_model_id":"judge"`)
	require.Contains(t, result, `"iq_test_judge_timeout_seconds":60`)
	result = call(http.MethodPut, "/settings", prefix+`}`, http.StatusOK)
	require.Contains(t, result, `"iq_test_judge_enabled":true`)
	require.Contains(t, call(http.MethodPost, "/runs/1/rejudge", "", http.StatusAccepted), `"judge_status":"pending"`)
	call(http.MethodPost, "/runs/2/rejudge", "", http.StatusConflict)
	call(http.MethodPost, "/runs/3/rejudge", "", http.StatusBadRequest)
	call(http.MethodPost, "/runs/4/rejudge", "", http.StatusNotFound)
}

func TestIQTestHandlerPromptDetailConsent(t *testing.T) {
	repo := &iqHandlerPromptRepo{}
	svc := service.NewIQTestService(repo, nil, nil, nil, nil, nil)
	defer svc.Stop()
	h := NewIQTestHandler(svc, nil)
	router := gin.New()
	router.POST("/prompts", h.CreatePrompt)
	router.PUT("/prompts/:id", h.UpdatePrompt)
	send := func(create bool, extra string) {
		t.Helper()
		method, path, code := http.MethodPut, "/prompts/5", http.StatusOK
		if create {
			method, path, code = http.MethodPost, "/prompts", http.StatusCreated
		}
		const prefix = `{"name":"Check","user_prompt":"Draw","category":"custom","render_mode":"svg"`
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(prefix+extra+"}")))
		require.Equal(t, code, rec.Code, rec.Body.String())
		require.Contains(t, rec.Body.String(), `"public_show_prompt":`)
	}
	send(true, `,"allow_public":true`)
	require.False(t, repo.prompt.PublicShowResponse)
	send(false, `,"allow_public":true,"public_show_prompt":true,"public_show_response":true,"public_show_artifact":true,"public_show_explanation":true`)
	send(false, `,"allow_public":true,"public_show_response":false`)
	require.True(t, repo.prompt.PublicShowPrompt)
	require.False(t, repo.prompt.PublicShowResponse)
	require.True(t, repo.prompt.PublicShowArtifact)
	require.True(t, repo.prompt.PublicShowExplanation)
	send(false, `,"allow_public":false,"public_show_response":true`)
	require.False(t, repo.prompt.PublicShowPrompt)
	require.False(t, repo.prompt.PublicShowResponse)
	require.False(t, repo.prompt.PublicShowArtifact)
	require.False(t, repo.prompt.PublicShowExplanation)
}

func TestIQTestHandlerPromptEditsPreserveOmittedJudgeFields(t *testing.T) {
	repo := &iqHandlerPromptRepo{prompt: domain.IQTestPrompt{JudgeEnabled: true, JudgeRubric: "Original rubric", PassScore: 65, ExcellentScore: 90}}
	svc := service.NewIQTestService(repo, nil, nil, nil, nil, nil)
	defer svc.Stop()
	router := gin.New()
	router.PUT("/prompts/:id", NewIQTestHandler(svc, nil).UpdatePrompt)
	const prefix = `{"name":"Updated name","user_prompt":"question","category":"custom","render_mode":"text"`
	for _, fields := range []string{"", `,"judge_enabled":false,"pass_score":0`} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/prompts/1", strings.NewReader(prefix+fields+"}")))
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.Equal(t, "Updated name", repo.prompt.Name)
		require.Equal(t, "Original rubric", repo.prompt.JudgeRubric)
		require.EqualValues(t, 90, repo.prompt.ExcellentScore)
		if fields == "" {
			require.True(t, repo.prompt.JudgeEnabled)
			require.EqualValues(t, 65, repo.prompt.PassScore)
		}
	}
	require.False(t, repo.prompt.JudgeEnabled)
	require.Zero(t, repo.prompt.PassScore)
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
