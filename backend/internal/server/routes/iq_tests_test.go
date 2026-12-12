package routes

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	adminhandler "github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestIQTestPhaseTwoRoutesRequireFullAdminAccess(t *testing.T) {
	router := gin.New()
	handlers := &handler.Handlers{Admin: &handler.AdminHandlers{IQTest: adminhandler.NewIQTestHandler(nil, nil)}}
	auth := middleware.AdminAuthMiddleware(func(c *gin.Context) {
		switch c.GetHeader("Authorization") {
		case "":
			c.AbortWithStatus(http.StatusUnauthorized)
		case "restricted":
			c.Request = c.Request.WithContext(adminaccess.WithPrincipal(c.Request.Context(), &adminaccess.Principal{}))
			c.Next()
		default:
			c.AbortWithStatus(http.StatusForbidden)
		}
	})
	audit := middleware.AuditLogMiddleware(func(c *gin.Context) { c.Next() })
	stepUp := middleware.StepUpAuthMiddleware(func(c *gin.Context) { c.Next() })
	RegisterAdminRoutes(router.Group("/api/v1"), handlers, auth, audit, stepUp, nil, nil)

	endpoints := []struct{ method, path string }{
		{http.MethodGet, "/schedules"},
		{http.MethodPost, "/schedules"},
		{http.MethodPut, "/schedules/1"},
		{http.MethodDelete, "/schedules/1"},
		{http.MethodPost, "/schedules/1/run"},
		{http.MethodPost, "/run/group-batch"},
		{http.MethodGet, "/batches/batch"},
		{http.MethodGet, "/runs?schedule_id=1&batch_id=batch"},
		{http.MethodGet, "/overview"},
		{http.MethodGet, "/quarantines"},
		{http.MethodPatch, "/quarantines/1"},
		{http.MethodPost, "/quarantines/1/retest"},
		{http.MethodPost, "/quarantines/1/resend"},
		{http.MethodPost, "/accounts/1/override"},
		{http.MethodPost, "/notifications/test"},
		{http.MethodPost, "/runs/1/rejudge"},
	}
	for _, endpoint := range endpoints {
		t.Run(endpoint.method+endpoint.path, func(t *testing.T) {
			for _, tc := range []struct {
				auth   string
				status int
			}{{"", http.StatusUnauthorized}, {"user", http.StatusForbidden}, {"restricted", http.StatusForbidden}} {
				recorder := httptest.NewRecorder()
				request := httptest.NewRequest(endpoint.method, "/api/v1/admin/iq-tests"+endpoint.path, nil)
				request.Header.Set("Authorization", tc.auth)
				router.ServeHTTP(recorder, request)
				require.Equal(t, tc.status, recorder.Code)
				if tc.auth == "restricted" {
					require.Contains(t, recorder.Body.String(), "IQ benchmark requires full admin access")
				}
			}
		})
	}
}
