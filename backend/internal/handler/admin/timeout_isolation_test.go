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
func (s *timeoutAdminStub) BaseAvailable(context.Context, int64) (int, error) { return 0, nil }
func (s *timeoutAdminStub) Policy(_ context.Context, id int64) (service.TimeoutPolicy, error) {
	p := service.DefaultTimeoutPolicy(id)
	p.Revision = 1
	p.MinAvailable = 2
	p.LargeRequestReplayMode = service.TimeoutReplayObserve
	return p, nil
}
func (s *timeoutAdminStub) ProtectionEvents(_ context.Context, f service.TimeoutFilter, reason string) ([]service.TimeoutProtectionEvent, int64, error) {
	return []service.TimeoutProtectionEvent{{GroupID: f.GroupID, AccountID: f.AccountID, Reason: reason, TimeoutProtectionDetail: service.TimeoutProtectionDetail{Minimum: 2, Remaining: new(0)}}}, 1, nil
}

func TestTimeoutProtectionAPI(t *testing.T) {
	stub := &timeoutAdminStub{}
	h := &TimeoutIsolationHandler{svc: stub}
	r := gin.New()
	r.PUT("/groups/:id", func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 19})
		h.SavePolicy(c)
	})
	r.GET("/protection-events", h.ProtectionEvents)
	r.GET("/groups/:id", h.ReadPolicy)
	send := func(method, path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(method, path, bytes.NewBufferString(body)))
		return w
	}
	put := func(field string) int { return send("PUT", "/groups/8", `{"group_id":8,"revision":1`+field+`}`).Code }
	response := send("GET", "/groups/8", "")
	require.Equal(t, 200, response.Code)
	require.Contains(t, response.Body.String(), `"base_available":0`)
	require.Contains(t, response.Body.String(), `"min_available":2`)
	require.Equal(t, 200, put(""))
	require.Equal(t, 2, stub.saved[0].MinAvailable)
	require.Equal(t, service.TimeoutReplayObserve, stub.saved[0].LargeRequestReplayMode)
	require.Equal(t, 200, put(`,"min_available":0`))
	require.Zero(t, stub.saved[1].MinAvailable)
	require.Equal(t, service.TimeoutReplayObserve, stub.saved[1].LargeRequestReplayMode)
	require.Contains(t, response.Body.String(), `"large_request_replay_mode":"observe"`)
	for _, mode := range []string{"legacy", "observe", "enabled"} {
		require.Equal(t, 200, put(`,"large_request_replay_mode":"`+mode+`"`))
		got := stub.saved[len(stub.saved)-1]
		require.Equal(t, mode, got.LargeRequestReplayMode)
		require.Equal(t, 2, got.MinAvailable)
	}
	for _, bad := range []string{"null", `""`, `"ENABLED"`, "true", "1"} {
		require.Equal(t, 400, put(`,"large_request_replay_mode":`+bad))
	}
	require.Equal(t, 409, send("PUT", "/groups/8", `{"group_id":8,"revision":0,"min_available":0}`).Code)
	for _, bad := range []string{"null", "-1", "100001", "1.2", `"3"`} {
		require.Equal(t, 400, put(`,"min_available":`+bad))
	}
	require.Equal(t, 400, put(`,"unrecognized":1`))
	require.Equal(t, 400, send("GET", "/protection-events?reason=bad", "").Code)
	require.Equal(t, 400, send("GET", "/protection-events?account_id=0", "").Code)
	w := send("GET", "/protection-events?reason=min_available&group_id=7&account_id=10&page_size=15", "")
	require.Equal(t, 200, w.Code)
	for _, v := range []string{`"group_id":7`, `"account_id":10`, `"remaining":0`, `"page_size":15`, `"reason":"min_available"`} {
		require.Contains(t, w.Body.String(), v)
	}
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
