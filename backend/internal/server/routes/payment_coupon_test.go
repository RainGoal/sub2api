//go:build unit

package routes

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	adminhandler "github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/testutil"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestPaymentCouponRouteRegistrationAndMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	coupons := service.NewPaymentCouponService(testutil.OpenPaymentCouponTestDB(t))
	handlers := &handler.Handlers{
		PaymentCoupon: handler.NewPaymentCouponHandler(coupons),
		Admin:         &handler.AdminHandlers{PaymentCoupon: adminhandler.NewPaymentCouponHandler(coupons)},
	}
	router := gin.New()
	v1 := router.Group("/api/v1")
	auth := func(c *gin.Context) {
		role := c.GetHeader("X-Test-Role")
		if role == "" {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 7})
		c.Set(string(middleware.ContextKeyUserRole), role)
		c.Next()
	}
	audit := middleware.AuditLogMiddleware(func(c *gin.Context) {
		c.Header("X-Audited-Route", c.FullPath())
		c.Next()
	})
	RegisterUserRoutes(v1, handlers, middleware.JWTAuthMiddleware(auth), audit, nil, nil)
	RegisterAdminRoutes(v1, handlers, middleware.AdminAuthMiddleware(auth), audit, nil, nil, nil)
	user := "/api/v1/payment/coupons"
	admin := "/api/v1/admin/payment/coupons"
	expected := map[string]bool{
		"GET " + user + "/my":                         true,
		"GET " + user + "/unnotified":                 true,
		"POST " + user + "/ack-notified":              true,
		"GET " + admin:                                true,
		"POST " + admin:                               true,
		"GET " + admin + "/:id":                       true,
		"PUT " + admin + "/:id":                       true,
		"DELETE " + admin + "/:id":                    true,
		"POST " + admin + "/:id/status":               true,
		"GET " + admin + "/:id/issue/candidates":      true,
		"POST " + admin + "/:id/issue/preview":        true,
		"POST " + admin + "/:id/issue":                true,
		"GET " + admin + "/:id/batches":               true,
		"POST " + admin + "/batches/:batch_id/revoke": true,
		"GET " + admin + "/:id/grants":                true,
		"POST " + admin + "/grants/:grant_id/revoke":  true,
	}
	actual := make(map[string]bool)
	for _, route := range router.Routes() {
		if strings.HasPrefix(route.Path, user) || strings.HasPrefix(route.Path, admin) {
			actual[route.Method+" "+route.Path] = true
		}
	}
	require.Equal(t, expected, actual)
	send := func(method, path, role, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("X-Test-Role", role)
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(w, req)
		return w
	}
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, user + "/my"},
		{http.MethodGet, user + "/unnotified"},
		{http.MethodPost, user + "/ack-notified"},
		{http.MethodGet, admin},
		{http.MethodGet, admin + "/3/issue/candidates"},
		{http.MethodPost, admin + "/3/issue"},
		{http.MethodDelete, admin + "/3"},
	} {
		w := send(tc.method, tc.path, "", "")
		require.Equal(t, http.StatusUnauthorized, w.Code)
		require.Empty(t, w.Header().Get("X-Audited-Route"))
	}
	require.Equal(t, http.StatusForbidden, send(http.MethodGet, admin, service.RoleUser, "").Code)
	require.Equal(t, http.StatusForbidden, send(http.MethodGet, admin+"/3/issue/candidates", service.RoleUser, "").Code)
	require.Equal(t, http.StatusForbidden, send(http.MethodDelete, admin+"/3", service.RoleUser, "").Code)
	w := send(http.MethodPost, user+"/ack-notified", service.RoleUser, `{"coupon_ids":[3]}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Equal(t, user+"/ack-notified", w.Header().Get("X-Audited-Route"))
	w = send(http.MethodPost, admin, service.RoleAdmin, `{"name":"Test","scope":"all","discount_type":"percent","discount_value":10}`)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	require.Equal(t, admin, w.Header().Get("X-Audited-Route"))
	var created struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &created))
	w = send(http.MethodGet, fmt.Sprintf("%s/%d/issue/candidates", admin, created.Data.ID), service.RoleAdmin, "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Equal(t, admin+"/:id/issue/candidates", w.Header().Get("X-Audited-Route"))
	w = send(http.MethodDelete, fmt.Sprintf("%s/%d", admin, created.Data.ID), service.RoleAdmin, "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Equal(t, admin+"/:id", w.Header().Get("X-Audited-Route"))
}

func TestPaymentCouponRoutesRespectAdminKeyScopes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	coupons := service.NewPaymentCouponService(testutil.OpenPaymentCouponTestDB(t))
	template, err := coupons.CreateTemplate(context.Background(), 9, service.CouponTemplateInput{
		Name: "Scoped coupon", Scope: "all", DiscountType: "percent", DiscountValue: 10,
	})
	require.NoError(t, err)
	for _, tc := range []struct {
		name   string
		policy adminaccess.Policy
		want   int
	}{
		{"scoped payment read", adminaccess.Policy{GlobalPermissions: []string{"payment.read"}}, http.StatusForbidden},
		{"full access", adminaccess.Policy{FullAccess: true}, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings := service.NewSettingService(nil, nil)
			settings.SetScopedAdminKeyRepository(&scopedRouteKeys{})
			key, _, err := settings.CreateScopedAdminKey(context.Background(), service.ScopedAdminKeyInput{
				Name: tc.name, Enabled: true, Policy: tc.policy, ConfirmFullAccess: tc.policy.FullAccess,
			}, 9)
			require.NoError(t, err)
			auth := middleware.NewAdminAuthMiddleware(nil, service.NewUserService(&scopedRouteUsers{}, nil, nil, nil), settings, nil)
			r := gin.New()
			RegisterAdminRoutes(r.Group("/api/v1"), &handler.Handlers{
				Admin: &handler.AdminHandlers{PaymentCoupon: adminhandler.NewPaymentCouponHandler(coupons)},
			}, auth, middleware.AuditLogMiddleware(func(c *gin.Context) { c.Next() }), nil, nil, nil)
			for _, route := range []struct{ method, path string }{
				{http.MethodGet, "/api/v1/admin/payment/coupons"},
				{http.MethodGet, fmt.Sprintf("/api/v1/admin/payment/coupons/%d/issue/candidates", template.ID)},
				{http.MethodDelete, fmt.Sprintf("/api/v1/admin/payment/coupons/%d", template.ID)},
			} {
				req := httptest.NewRequest(route.method, route.path, nil)
				req.Header.Set("x-api-key", key)
				w := httptest.NewRecorder()
				r.ServeHTTP(w, req)
				require.Equal(t, tc.want, w.Code, w.Body.String())
			}
		})
	}
}

func TestPaymentCouponRoutesEnforceComplianceAndPanelRateLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	coupons := service.NewPaymentCouponService(testutil.OpenPaymentCouponTestDB(t))
	handlers := &handler.Handlers{
		PaymentCoupon: handler.NewPaymentCouponHandler(coupons),
		Admin:         &handler.AdminHandlers{PaymentCoupon: adminhandler.NewPaymentCouponHandler(coupons)},
	}
	auth := func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 11})
		c.Set(string(middleware.ContextKeyUserRole), service.RoleAdmin)
		c.Next()
	}
	audit := middleware.AuditLogMiddleware(func(c *gin.Context) { c.Next() })
	settings := service.NewSettingService(nil, nil)
	r := gin.New()
	RegisterAdminRoutes(r.Group("/api/v1"), handlers, middleware.AdminAuthMiddleware(auth), audit, nil, settings, nil)
	for _, route := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/admin/payment/coupons"},
		{http.MethodGet, "/api/v1/admin/payment/coupons/1/issue/candidates"},
		{http.MethodDelete, "/api/v1/admin/payment/coupons/1"},
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(route.method, route.path, nil))
		require.Equal(t, http.StatusLocked, w.Code, w.Body.String())
		require.Contains(t, w.Body.String(), "ADMIN_COMPLIANCE_ACK_REQUIRED")
	}

	redisServer := miniredis.RunT(t)
	redisClient := redis.NewClient(&redis.Options{Addr: redisServer.Addr()})
	t.Cleanup(func() { require.NoError(t, redisClient.Close()) })
	rateSettings := service.NewSettingService(couponRouteRateSettings{}, nil)
	limiter := middleware.NewPanelRateLimiter(redisClient, rateSettings)
	RegisterUserRoutes(r.Group("/api/v1"), handlers, middleware.JWTAuthMiddleware(auth), audit, nil, limiter)
	for _, want := range []int{http.StatusOK, http.StatusTooManyRequests} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/payment/coupons/my", nil))
		require.Equal(t, want, w.Code, w.Body.String())
	}

	adminRouter := gin.New()
	RegisterAdminRoutes(adminRouter.Group("/api/v1"), handlers, middleware.AdminAuthMiddleware(auth), audit, nil, nil, limiter)
	w := httptest.NewRecorder()
	adminRouter.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/api/v1/admin/payment/coupons/1", nil))
	require.Equal(t, http.StatusTooManyRequests, w.Code, w.Body.String())
}

type couponRouteRateSettings struct{ service.SettingRepository }

func (couponRouteRateSettings) GetValue(_ context.Context, key string) (string, error) {
	if key == service.SettingKeyPanelRateLimitSettings {
		return `{"enabled":true,"user_rpm":1,"heavy_rpm":1,"exempt_admin":false}`, nil
	}
	return "", service.ErrSettingNotFound
}
