//go:build unit

package routes

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/handler/dto"
	"github.com/Wei-Shaw/sub2api/internal/marketing"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestMarketingRouteContract(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	v1 := r.Group("/api/v1")
	h := &handler.Handlers{Admin: &handler.AdminHandlers{}, Marketing: handler.NewMarketingHandler(marketing.NewService(nil))}
	auth := func(c *gin.Context) {
		role := c.GetHeader("X-Test-Role")
		if role == "" {
			c.AbortWithStatus(401)
			return
		}
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 1})
		c.Set(string(middleware.ContextKeyUserRole), role)
		c.Next()
	}
	audit := middleware.AuditLogMiddleware(func(c *gin.Context) { c.Header("X-Audit", c.FullPath()); c.Next() })
	RegisterUserRoutes(v1, h, middleware.JWTAuthMiddleware(auth), audit, nil, nil)
	RegisterAdminRoutes(v1, h, middleware.AdminAuthMiddleware(auth), audit, nil, nil, nil)
	send := func(method, path, role, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/api/v1/"+path, strings.NewReader(body))
		req.Header.Set("X-Test-Role", role)
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		return w
	}
	for _, route := range []string{"GET campaigns", "POST campaigns", "GET campaigns/1", "PUT campaigns/1", "POST campaigns/1/status", "POST campaigns/1/copy", "GET campaigns/1/stats", "GET opt-outs", "PUT opt-outs", "POST simulate", "POST resolve-users", "POST assets", "GET assets/1"} {
		method, path, _ := strings.Cut(route, " ")
		require.Equal(t, 401, send(method, "admin/marketing/"+path, "", "").Code, route)
		require.Equal(t, 403, send(method, "admin/marketing/"+path, "user", "").Code, route)
	}
	for _, path := range []string{"resolve", "center", "claim", "events"} {
		require.Equal(t, 401, send("POST", "marketing/"+path, "", "{}").Code)
		for _, body := range []string{`{"user_id":1}`, `{"sid":"fake"}`, `{"at":"2000"}`, `{"audience":{}}`, `{}{}`} {
			w := send("POST", "marketing/"+path, "user", body)
			require.Equal(t, 400, w.Code)
			require.Contains(t, w.Body.String(), "MARKETING_INVALID")
		}
	}
	require.Equal(t, 401, send("GET", "marketing/assets/1", "", "").Code)
	require.Equal(t, 404, send("GET", "marketing/assets/1", "user", "").Code)
	w := send("POST", "marketing/resolve", "user", `{"path":"/dashboard","login":true}`)
	require.Equal(t, "/api/v1/marketing/resolve", w.Header().Get("X-Audit"))
	require.JSONEq(t, `{"code":0,"message":"success","data":{"candidate":null}}`, w.Body.String())
	w = send("POST", "marketing/center", "user", `{"path":"/dashboard","login":true}`)
	require.Equal(t, "/api/v1/marketing/center", w.Header().Get("X-Audit"))
	require.JSONEq(t, `{"code":0,"message":"success","data":{"enabled":false,"items":[]}}`, w.Body.String())
	w = send("POST", "marketing/claim", "user", `{"path":"/dashboard","login":false}`)
	require.JSONEq(t, `{"code":0,"message":"success","data":{"delivery_id":null,"expires_at":null}}`, w.Body.String())
	w = send("PUT", "admin/marketing/opt-outs", "admin", `{"user_ids":[1]}`)
	require.Equal(t, 400, w.Code)
	require.Contains(t, w.Body.String(), "marketing_opt_out")
	require.Equal(t, "/api/v1/admin/marketing/opt-outs", w.Header().Get("X-Audit"))
	raw, err := json.Marshal(dto.AdminUser{})
	require.NoError(t, err)
	require.Contains(t, string(raw), `"marketing_opt_out":false`)
	raw, err = json.Marshal(dto.User{})
	require.NoError(t, err)
	require.NotContains(t, string(raw), "marketing")
}

func TestMarketingRestrictedKey(t *testing.T) {
	settings := service.NewSettingService(nil, nil)
	settings.SetScopedAdminKeyRepository(&scopedRouteKeys{})
	key, _, err := settings.CreateScopedAdminKey(context.Background(), service.ScopedAdminKeyInput{
		Name: "read users", Enabled: true, Policy: adminaccess.Policy{GlobalPermissions: []string{"users.read"}},
	}, 9)
	require.NoError(t, err)
	auth := middleware.NewAdminAuthMiddleware(nil, service.NewUserService(&scopedRouteUsers{}, nil, nil, nil), settings, nil)
	r := gin.New()
	h := &handler.Handlers{Admin: &handler.AdminHandlers{}, Marketing: handler.NewMarketingHandler(marketing.NewService(nil))}
	RegisterAdminRoutes(r.Group("/api/v1"), h, auth, func(c *gin.Context) { c.Next() }, nil, nil, nil)
	for _, path := range []string{"campaigns", "opt-outs", "assets/1"} {
		req := httptest.NewRequest("GET", "/api/v1/admin/marketing/"+path, nil)
		req.Header.Set("x-api-key", key)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, 403, w.Code)
	}
}
