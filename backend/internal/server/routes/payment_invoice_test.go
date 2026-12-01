package routes

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	adminhandler "github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestInvoiceRoutesRequireAuthenticationAndAdminRole(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	v1 := router.Group("/api/v1")
	admin := v1.Group("/admin")
	admin.Use(func(c *gin.Context) {
		if c.GetHeader("X-Test-Role") == service.RoleUser {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 42})
			c.Set(string(middleware.ContextKeyUserRole), service.RoleUser)
		}
	})
	registerUserInvoiceRoutes(v1, &handler.PaymentInvoiceHandler{})
	registerAdminInvoiceRoutes(admin, &adminhandler.PaymentInvoiceHandler{}, func(*gin.Context) {})
	userPaths := []struct{ method, path string }{
		{http.MethodGet, "/config"},
		{http.MethodGet, "/orders"},
		{http.MethodGet, "/titles"},
		{http.MethodPost, "/titles"},
		{http.MethodPut, "/titles/1"},
		{http.MethodDelete, "/titles/1"},
		{http.MethodGet, "/applications"},
		{http.MethodGet, "/applications/1"},
		{http.MethodPost, "/applications"},
		{http.MethodPut, "/applications/1"},
		{http.MethodPost, "/applications/1/cancel"},
		{http.MethodGet, "/applications/1/download"},
	}
	adminPaths := []struct{ method, path string }{
		{http.MethodGet, "/config"},
		{http.MethodPut, "/config"},
		{http.MethodPut, "/config/storage"},
		{http.MethodPost, "/config/test-storage"},
		{http.MethodGet, "/applications"},
		{http.MethodGet, "/applications/1"},
		{http.MethodGet, "/applications/1/download"},
		{http.MethodPost, "/applications/1/accept"},
		{http.MethodPost, "/applications/1/request-revision"},
		{http.MethodPost, "/applications/1/issue"},
		{http.MethodPost, "/applications/1/file"},
		{http.MethodPost, "/applications/1/cancel"},
		{http.MethodPost, "/applications/1/red-flush"},
	}
	for _, route := range userPaths {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(route.method, "/api/v1/invoices"+route.path, nil))
		require.Equal(t, http.StatusUnauthorized, rec.Code, route.method+" "+route.path)
	}
	for _, route := range adminPaths {
		for role, status := range map[string]int{"": http.StatusUnauthorized, service.RoleUser: http.StatusForbidden} {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(route.method, "/api/v1/admin/invoices"+route.path, nil)
			req.Header.Set("X-Test-Role", role)
			router.ServeHTTP(rec, req)
			require.Equal(t, status, rec.Code, route.method+" "+route.path+" "+role)
		}
	}
}

func TestInvoiceStorageConfigRoutesRequireStepUp(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	admin := router.Group("/api/v1/admin")
	admin.Use(func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 42})
		c.Set(string(middleware.ContextKeyUserRole), service.RoleAdmin)
	})
	registerAdminInvoiceRoutes(admin, &adminhandler.PaymentInvoiceHandler{}, func(c *gin.Context) {
		middleware.AbortWithError(c, http.StatusForbidden, "STEP_UP_REQUIRED", "Recent verification required")
	})
	for _, route := range []struct{ method, path string }{
		{http.MethodPut, "/config/storage"},
		{http.MethodPost, "/config/test-storage"},
	} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(route.method, "/api/v1/admin/invoices"+route.path, nil))
		require.Equal(t, http.StatusForbidden, rec.Code)
		require.Contains(t, rec.Body.String(), "STEP_UP_REQUIRED")
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/v1/admin/invoices/config", nil))
	require.Equal(t, http.StatusBadRequest, rec.Code)
}
