package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type timeoutAdminStub struct {
	timeoutAdmin
	saved []service.TimeoutPolicy
	actor int64
}

func (s *timeoutAdminStub) SavePolicy(_ context.Context, p service.TimeoutPolicy, actor int64) (service.TimeoutPolicy, error) {
	if p.Revision != 1 {
		return service.TimeoutPolicy{}, service.ErrTimeoutConflict
	}
	s.actor = actor
	s.saved = append(s.saved, p)
	p.Revision++
	return p, nil
}
func TestTimeoutIsolationAdminPolicy(t *testing.T) {
	stub := &timeoutAdminStub{}
	h := &TimeoutIsolationHandler{svc: stub}
	r := gin.New()
	r.PUT("/groups/:id", func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 19})
		h.SavePolicy(c)
	})
	p := service.DefaultTimeoutPolicy(8)
	p.Enabled = true
	p.MaxSwitches = 0
	p.Overrides[10] = "deny"
	put := func(id string, p service.TimeoutPolicy) *httptest.ResponseRecorder {
		body, err := json.Marshal(p)
		require.NoError(t, err)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/groups/"+id, bytes.NewReader(body)))
		return w
	}
	require.Equal(t, 400, put("7", p).Code)
	require.Equal(t, 409, put("8", p).Code)
	require.Empty(t, stub.saved)
	p.Revision = 1
	w := put("8", p)
	require.Equal(t, 200, w.Code)
	require.Contains(t, w.Body.String(), "\"revision\":2")
	require.Equal(t, int64(19), stub.actor)
	require.Equal(t, []service.TimeoutPolicy{p}, stub.saved)
}
func TestTimeoutIsolationRejectsInvalidInputs(t *testing.T) {
	h := &TimeoutIsolationHandler{}
	r := gin.New()
	r.GET("/cases", h.List)
	r.GET("/cases/:id", h.Detail)
	r.POST("/cases/:id/:action", h.Change)
	for _, path := range []string{"/cases/0", "/cases?group_id=-1", "/cases?account_id=bad", "/cases?status=unknown"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, 400, w.Code, path)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/cases/33/release", nil))
	require.Equal(t, 401, w.Code)
}
