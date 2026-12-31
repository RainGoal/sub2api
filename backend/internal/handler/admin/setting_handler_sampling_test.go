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
	"github.com/tidwall/gjson"
)

type samplingSettingsRepo struct{ settingHandlerRepoStub }

func (r *samplingSettingsRepo) Set(ctx context.Context, key, value string) error {
	return r.SetMultiple(ctx, map[string]string{key: value})
}

func TestRectifierSamplingSettings(t *testing.T) {
	svc := service.NewSettingService(&samplingSettingsRepo{}, nil)
	handler := NewSettingHandler(svc, nil, nil, nil, nil, nil, nil)
	call := func(payload string, status int) gjson.Result {
		t.Helper()
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		const path = "/api/v1/admin/settings/rectifier"
		if payload == "" {
			c.Request = httptest.NewRequest(http.MethodGet, path, nil)
			handler.GetRectifierSettings(c)
		} else {
			c.Request = httptest.NewRequest(http.MethodPut, path, strings.NewReader(payload))
			handler.UpdateRectifierSettings(c)
		}
		require.Equal(t, status, rec.Code, rec.Body.String())
		return gjson.Get(rec.Body.String(), "data")
	}
	defaults := call("", 200)
	require.False(t, defaults.Get("sampling_enabled").Bool())
	require.Equal(t, "[]", defaults.Get("sampling_rules").Raw)
	saved := call(`{"enabled":true,"sampling_enabled":true,"sampling_rules":[{"model":" claude-opus-* ","group_ids":[7],"remove":["temperature"]}]}`, 200)
	require.Equal(t, "claude-opus-*", saved.Get("sampling_rules.0.model").Str)
	require.Equal(t, saved.Raw, call("", 200).Raw)
	legacy := call(`{"enabled":true,"thinking_budget_enabled":true}`, 200)
	require.True(t, legacy.Get("sampling_enabled").Bool())
	require.Equal(t, saved.Get("sampling_rules").Raw, legacy.Get("sampling_rules").Raw)
	for _, rule := range []string{
		`{"model":"","remove":["temperature"]}`,
		`{"model":"cl*de","remove":["temperature"]}`,
		`{"model":"*","remove":["messages"]}`,
		`{"model":"*","remove":[]}`,
		`{"model":"*","remove":["top_k","top_k"]}`,
		`{"model":"*","group_ids":[0],"remove":["top_p"]}`,
	} {
		call(`{"enabled":true,"sampling_enabled":true,"sampling_rules":[`+rule+`]}`, 400)
	}
	require.Equal(t, legacy.Raw, call("", 200).Raw)
	require.Equal(t, "[]", call(`{"enabled":true,"sampling_enabled":false,"sampling_rules":[]}`, 200).Get("sampling_rules").Raw)
}
