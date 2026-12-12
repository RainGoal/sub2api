package handler

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestIQPublicAPI(t *testing.T) {
	flags := service.IQTestSettings{PublicRequireAuth: true}
	var readErr error
	var allowed int64
	var filter service.IQPublicFilter
	h := IQPublicHandler{
		settings: func(context.Context) (service.IQTestSettings, error) { return flags, readErr },
		active: func(context.Context) ([]service.Group, error) {
			return []service.Group{
				{ID: 1, Status: "active", SubscriptionType: service.SubscriptionTypeStandard},
				{ID: 2, Status: "active", SubscriptionType: service.SubscriptionTypeSubscription},
				{ID: 3, Status: "active", IsExclusive: true, SubscriptionType: service.SubscriptionTypeStandard},
				{ID: 4, Status: "inactive", SubscriptionType: service.SubscriptionTypeStandard},
			}, nil
		},
		available: func(_ context.Context, id int64) ([]service.Group, error) {
			require.EqualValues(t, 23, id)
			return []service.Group{{ID: 3, Status: "active", IsExclusive: true}}, nil
		},
		results: func(_ context.Context, groups []service.Group, f service.IQPublicFilter, lang string) ([]service.IQPublicSample, error) {
			require.Len(t, groups, 1)
			allowed = groups[0].ID
			filter = f
			if f.RunID == 88 || f.GroupID > 0 && f.GroupID != allowed {
				return []service.IQPublicSample{}, nil
			}
			return []service.IQPublicSample{{ID: 10, GroupID: allowed, Verdict: "suspected", Protection: "isolated"}}, nil
		},
	}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		if c.GetHeader("X-Test-User") != "" {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 23})
		}
	})
	router.GET("/overview", h.Overview)
	router.GET("/groups/:id/history", h.History)
	router.GET("/runs/:id", h.Detail)
	call := func(path string, authed bool, status int) string {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", path, nil)
		if authed {
			req.Header.Set("X-Test-User", "yes")
		}
		router.ServeHTTP(rec, req)
		require.Equal(t, status, rec.Code, rec.Body.String())
		if status == 200 {
			require.Contains(t, rec.Header().Get("Cache-Control"), "no-store")
		}
		return rec.Body.String()
	}
	call("/overview", true, 404)
	flags.Enabled = true
	call("/overview", true, 404)
	flags.PublicEnabled = true
	call("/overview", false, 401)
	call("/runs/10", false, 401)
	require.Zero(t, allowed)
	flags.PublicRequireAuth = false
	call("/overview", false, 200)
	require.EqualValues(t, 1, allowed)
	call("/groups/3/history?model=m&prompt_id=6", true, 200)
	require.EqualValues(t, 3, allowed)
	require.Equal(t, service.IQPublicFilter{GroupID: 3, PromptID: 6, Model: "m", Limit: 24}, filter)
	require.Contains(t, call("/groups/1/history?model=m&prompt_id=6", true, 200), `"data":[]`)
	call("/runs/88", true, 404)
	body := call("/runs/10", true, 200)
	require.Contains(t, body, `"protection":"isolated"`)
	for _, key := range []string{"score", "account_id", "baseline", "judge", "rule_details", "quarantine_id", "admin_note", "response_text"} {
		require.NotContains(t, body, key)
	}
	for _, path := range []string{"/runs/0", "/groups/1/history", "/groups/1/history?model=m&prompt_id=-1", "/groups/0/history?model=m&prompt_id=2", "/groups/1/history?model=m&prompt_id=2&limit=25", "/groups/1/history?model=m&prompt_id=2222222222222222222222"} {
		call(path, true, 400)
	}
	readErr = errors.New("private source error")
	require.NotContains(t, call("/overview", true, 503), "private source")
}
