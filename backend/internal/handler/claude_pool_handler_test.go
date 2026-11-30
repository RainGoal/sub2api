//go:build unit

package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/claudepool"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type stubClaudePoolHandlerBackend struct {
	claudePoolBackend
	accessErr    error
	accessChecks int
	queryErr     error
	query        claudepool.LogQuery
}

func (s *stubClaudePoolHandlerBackend) AccessStatus(context.Context) error {
	s.accessChecks++
	return s.accessErr
}

func (s *stubClaudePoolHandlerBackend) Pool(_ context.Context, balance bool) (service.ClaudePoolResponse, error) {
	res := service.ClaudePoolResponse{
		Data:     service.ClaudePoolData{Nodes: []json.RawMessage{}},
		Meta:     service.ClaudePoolMeta{Mode: "live", FetchedAt: "2026-11-30T00:00:00Z", ExpiresAt: "2026-11-30T00:00:30Z"},
		Warnings: []service.ClaudePoolWarning{},
	}
	if balance {
		res.Data.Balance = json.RawMessage(`{"balance":"1.25"}`)
	}
	return res, nil
}

func (s *stubClaudePoolHandlerBackend) QueryRequests(_ context.Context, query claudepool.LogQuery) (service.ClaudePoolQueryResponse, error) {
	s.query = query
	return service.ClaudePoolQueryResponse{Data: json.RawMessage(`{"items":[],"next":""}`)}, s.queryErr
}

func (s *stubClaudePoolHandlerBackend) QueryBans(context.Context, string) (service.ClaudePoolQueryResponse, error) {
	return service.ClaudePoolQueryResponse{Data: json.RawMessage(`{"session_id":"s","details_restricted":false,"session_bans":[],"device_bans":[]}`)}, s.queryErr
}

func newClaudePoolTestRouter(t *testing.T, user *service.User, pool *stubClaudePoolHandlerBackend) (*gin.Engine, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	cfg := &config.Config{}
	cfg.JWT.Secret = "unit-test-token-signing-key"
	cfg.JWT.AccessTokenExpireMinutes = 60
	user.LastActiveAt = new(time.Now())
	repo := &userHandlerRepoStub{user: user}
	auth := service.NewAuthService(nil, repo, nil, &userHandlerRefreshTokenCacheStub{}, cfg, nil, nil, nil, nil, nil, nil, nil, nil)
	users := service.NewUserService(repo, nil, nil, nil)
	token, err := auth.GenerateToken(context.Background(), user)
	require.NoError(t, err)
	handler := &ClaudePoolHandler{pool: pool}
	authHandler := &AuthHandler{cfg: cfg, authService: auth, userService: users, claudePool: pool}
	router := gin.New()
	v1 := router.Group("/api/v1", gin.HandlerFunc(middleware.NewJWTAuthMiddleware(auth, users, nil, nil)))
	v1.GET("/auth/me", authHandler.GetCurrentUser)
	v1.POST("/test-auth-token-pair", func(c *gin.Context) {
		authHandler.respondWithTokenPair(c, middleware.GetAuthenticatedUser(c))
	})
	v1.GET("/claude-pool/pool", handler.RequirePermission(domain.PermClaudePoolNodes), handler.Pool)
	v1.POST("/claude-pool/requests/query", handler.RequirePermission(domain.PermClaudePoolRequests), handler.QueryRequests)
	v1.POST("/claude-pool/bans/query", handler.RequirePermission(domain.PermClaudePoolBans), handler.QueryBans)
	return router, token
}

func callClaudePoolTestRoute(router http.Handler, token, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	out := httptest.NewRecorder()
	router.ServeHTTP(out, req)
	return out
}

func TestClaudePoolPermissionMiddlewareReadsCurrentUserAndRedactsBalance(t *testing.T) {
	user := &service.User{ID: 11, Email: "user@example.com", Role: service.RoleUser, Status: service.StatusActive}
	pool := &stubClaudePoolHandlerBackend{}
	router, token := newClaudePoolTestRouter(t, user, pool)
	call := func() *httptest.ResponseRecorder {
		return callClaudePoolTestRoute(router, token, http.MethodGet, "/claude-pool/pool", "")
	}
	out := call()
	require.Equal(t, http.StatusForbidden, out.Code)
	require.JSONEq(t, `{"code":403,"message":"Permission denied","reason":"PERMISSION_DENIED"}`, out.Body.String())

	user.Permissions = []string{domain.PermClaudePoolNodes}
	out = call()
	require.Equal(t, http.StatusOK, out.Code)
	require.JSONEq(t, `{"code":0,"message":"success","data":{"data":{"nodes":[],"total":0,"balance":null},"meta":{"mode":"live","stale":false,"fetched_at":"2026-11-30T00:00:00Z","expires_at":"2026-11-30T00:00:30Z"},"warnings":[]}}`, out.Body.String())
	t.Log(out.Body.String())

	user.Permissions = nil
	require.Equal(t, http.StatusForbidden, call().Code)

	user.Role = service.RoleAdmin
	out = call()
	require.Equal(t, http.StatusOK, out.Code)
	require.Contains(t, out.Body.String(), `"balance":{"balance":"1.25"}`)

	for _, code := range []string{"CLAUDE_POOL_DISABLED", "CLAUDE_POOL_UNAVAILABLE"} {
		pool.accessErr = claudepool.Failure(code, "Pool unavailable", http.StatusServiceUnavailable)
		user.Role = service.RoleUser
		user.Permissions = nil
		previousChecks := pool.accessChecks
		out = call()
		require.Equal(t, http.StatusForbidden, out.Code)
		require.Contains(t, out.Body.String(), "PERMISSION_DENIED")
		require.Equal(t, previousChecks, pool.accessChecks)

		user.Permissions = []string{domain.PermClaudePoolNodes}
		out = call()
		require.Equal(t, http.StatusServiceUnavailable, out.Code)
		require.Contains(t, out.Body.String(), code)

		user.Role = service.RoleAdmin
		user.Permissions = nil
		out = call()
		require.Equal(t, http.StatusServiceUnavailable, out.Code)
		require.Contains(t, out.Body.String(), code)
	}
}

func TestClaudePoolQueryValidationAndUpstreamError(t *testing.T) {
	user := &service.User{
		ID: 11, Role: service.RoleUser, Status: service.StatusActive,
		Permissions: []string{domain.PermClaudePoolRequests, domain.PermClaudePoolBans},
	}
	pool := &stubClaudePoolHandlerBackend{}
	router, token := newClaudePoolTestRouter(t, user, pool)
	for _, body := range []string{
		`null`, `{}`, `{"request_id":"bad-id"}`, `{"session_id":"s","extra":true}`,
		`{"session_id":"s","page_size":51}`, `{"session_id":"s","from":5,"to":5}`,
		`{"session_id":"s"} {}`, `{"session_id":"` + strings.Repeat("a", 257) + `"}`,
	} {
		out := callClaudePoolTestRoute(router, token, http.MethodPost, "/claude-pool/requests/query", body)
		require.Equal(t, http.StatusBadRequest, out.Code, body)
	}
	for _, body := range []string{`{}`, `{"session_id":"s","extra":true}`, `{"session_id":"a\nb"}`, `{"session_id":"` + strings.Repeat("a", 257) + `"}`} {
		out := callClaudePoolTestRoute(router, token, http.MethodPost, "/claude-pool/bans/query", body)
		require.Equal(t, http.StatusBadRequest, out.Code, body)
	}
	pool.queryErr = &claudepool.Error{Code: "RATE_LIMITED", Message: "Slow down", RequestID: "req-demo", RetryAfter: 12, Status: 429}
	out := callClaudePoolTestRoute(router, token, http.MethodPost, "/claude-pool/requests/query", `{"session_id":"s"}`)
	require.Equal(t, http.StatusTooManyRequests, out.Code)
	require.Equal(t, "12", out.Header().Get("Retry-After"))
	require.Equal(t, 20, pool.query.PageSize)
	require.JSONEq(t, `{"code":429,"message":"Slow down","reason":"RATE_LIMITED","metadata":{"request_id":"req-demo","retry_after":"12"}}`, out.Body.String())
	t.Log(out.Body.String())
}

func TestAuthMeAndTokenPairUseEffectiveClaudePoolPermissions(t *testing.T) {
	user := &service.User{
		ID: 11, Email: "user@example.com", Role: service.RoleUser, Status: service.StatusActive,
		Permissions: []string{domain.PermClaudePoolNodes, "unknown"},
	}
	pool := &stubClaudePoolHandlerBackend{}
	router, token := newClaudePoolTestRouter(t, user, pool)
	assertPermissions := func(expected []string) {
		t.Helper()
		me := callClaudePoolTestRoute(router, token, http.MethodGet, "/auth/me", "")
		require.Equal(t, http.StatusOK, me.Code, me.Body.String())
		var profile struct {
			Data struct{ Permissions []string } `json:"data"`
		}
		require.NoError(t, json.Unmarshal(me.Body.Bytes(), &profile))
		require.Equal(t, expected, profile.Data.Permissions)

		login := callClaudePoolTestRoute(router, token, http.MethodPost, "/test-auth-token-pair", "")
		require.Equal(t, http.StatusOK, login.Code, login.Body.String())
		var session struct {
			Data struct {
				RefreshToken string                         `json:"refresh_token"`
				User         struct{ Permissions []string } `json:"user"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(login.Body.Bytes(), &session))
		require.NotEmpty(t, session.Data.RefreshToken)
		require.Equal(t, expected, session.Data.User.Permissions)
	}
	assertPermissions([]string{domain.PermClaudePoolNodes})
	user.Permissions = []string{domain.PermClaudePoolBalance}
	assertPermissions([]string{})
	user.Role = service.RoleAdmin
	assertPermissions([]string{domain.PermClaudePoolBalance, domain.PermClaudePoolBans, domain.PermClaudePoolNodes, domain.PermClaudePoolRequests})
	pool.accessErr = claudepool.Failure("CLAUDE_POOL_DISABLED", "Pool disabled", http.StatusServiceUnavailable)
	assertPermissions([]string{})
	pool.accessErr = claudepool.Failure("CLAUDE_POOL_UNAVAILABLE", "Pool unavailable", http.StatusServiceUnavailable)
	assertPermissions([]string{})
}
