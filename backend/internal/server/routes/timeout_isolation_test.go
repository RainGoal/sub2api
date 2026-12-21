package routes

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestTimeoutIsolationRejectsRestrictedPrincipal(t *testing.T) {
	r := gin.New()
	registerTimeoutIsolationRoutes(r.Group("/admin"), admin.NewTimeoutIsolationHandler(nil))
	for _, p := range []struct{ method, path string }{
		{"GET", "/groups/4"}, {"PUT", "/groups/4"}, {"GET", "/cases"}, {"GET", "/protection-events"}, {"GET", "/cases/1"}, {"POST", "/cases/1/release"},
	} {
		req := httptest.NewRequest(p.method, "/admin/timeout-isolation"+p.path, nil)
		req = req.WithContext(adminaccess.WithPrincipal(req.Context(), &adminaccess.Principal{KeyID: "restricted"}))
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, http.StatusForbidden, w.Code, p.path)
	}
}
