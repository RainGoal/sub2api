package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type iqHandlerSettings struct {
	service.SettingRepository
	values map[string]string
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
	handler := NewIQTestHandler(service.NewIQTestService(nil, nil, nil, settings, nil), settings)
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
