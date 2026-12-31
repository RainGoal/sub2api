//go:build unit

package middleware

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestSamplingRectifierHTTPIngress(t *testing.T) {
	settings := service.NewSettingService(fakeSettingRepo{values: map[string]string{
		service.SettingKeyRectifierSettings: `{"enabled":true,"sampling_enabled":true,"sampling_rules":[{"model":"claude-opus-*","group_ids":[4],"remove":["temperature"]}]}`,
	}}, nil)
	const body = `{"model":"claude-opus-5-6","temperature":0.4,"messages":[]}`
	const filtered = `{"model":"claude-opus-5-6","messages":[]}`
	for _, route := range []string{"/v1/messages", "/v1/messages/count_tokens", "/v1/chat/completions", "/v1/responses", "/chat/completions", "/responses", "/backend-api/codex/responses", "/antigravity/v1/messages", "/v1/images/generations"} {
		t.Run(route, func(t *testing.T) {
			router := gin.New()
			router.Use(func(c *gin.Context) {
				id := int64(4)
				c.Set(string(ContextKeyAPIKey), &service.APIKey{GroupID: &id})
			}, RejectConflictingRequestFields(), RectifySampling(settings))
			router.POST(route, func(c *gin.Context) {
				raw, err := io.ReadAll(c.Request.Body)
				require.NoError(t, err)
				require.Equal(t, int64(len(raw)), c.Request.ContentLength)
				c.Data(200, "application/json", raw)
			})
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, route, strings.NewReader(body)))
			require.Equal(t, 200, rec.Code)
			if route == "/v1/images/generations" {
				require.Equal(t, body, rec.Body.String())
			} else {
				require.Equal(t, filtered, rec.Body.String())
			}
			rec = httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, route, strings.NewReader(`{"model":"claude-opus-5-6","temperature":1,"temperature":0}`)))
			require.Equal(t, 400, rec.Code)
		})
	}
}
