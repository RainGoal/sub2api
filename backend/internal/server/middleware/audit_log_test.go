package middleware

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestDeriveAuditAction(t *testing.T) {
	cases := []struct {
		method string
		path   string
		want   string
	}{
		{"PUT", "/api/v1/admin/accounts/:id", "admin.accounts.update"},
		{"POST", "/api/v1/admin/accounts", "admin.accounts.create"},
		{"DELETE", "/api/v1/admin/backups/:id", "admin.backups.delete"},
		{"GET", "/api/v1/admin/users/:id/api-keys", "admin.users.api_keys.read"},
		{"POST", "/api/v1/admin/redeem-codes/batch", "admin.redeem_codes.batch.create"},
	}
	for _, tc := range cases {
		if got := deriveAuditAction(tc.method, tc.path); got != tc.want {
			t.Fatalf("deriveAuditAction(%q, %q) = %q, want %q", tc.method, tc.path, got, tc.want)
		}
	}
}

func TestInvoiceAuditRetainsActionsWithoutPrivateBodies(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repository := &auditCaptureRepository{}
	auditService := service.NewAuditLogService(repository, nil)
	auditService.Start()
	defer auditService.Stop()
	router := gin.New()
	router.Use(gin.HandlerFunc(NewAuditLogMiddleware(auditService)))

	const body = `{"secret_access_key":"storage-secret","external_url":"https://example.com/private","tax_id":"123456789012345"}`
	handler := func(c *gin.Context) {
		c.Set(string(ContextKeyUser), AuthSubject{UserID: 77})
		if c.Request.Method == http.MethodPost {
			var payload map[string]string
			require.NoError(t, c.ShouldBindJSON(&payload))
			require.Equal(t, "storage-secret", payload["secret_access_key"])
		}
		c.Status(http.StatusOK)
	}
	router.POST("/api/v1/admin/invoices/applications/:id/issue", handler)
	router.GET("/api/v1/invoices/applications/:id/download", handler)
	router.GET("/api/v1/admin/invoices/applications", handler)
	router.GET("/api/v1/admin/invoices/applications/:id/download", handler)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/invoices/applications/31/issue", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(httptest.NewRecorder(), req)
	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/invoices/applications/31/download", nil))
	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/admin/invoices/applications?user_email=user%40example.com&title_keyword=private", nil))
	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/admin/invoices/applications/31/download", nil))
	auditService.Stop()

	require.Len(t, repository.logs, 4)
	entry := repository.logs[0]
	require.Equal(t, "admin.invoices.applications.issue.create", entry.Action)
	require.Equal(t, "<invoice body omitted>", entry.RequestBody)
	require.Equal(t, int64(77), *entry.ActorUserID)
	params, ok := entry.Extra["params"].(map[string]string)
	require.True(t, ok)
	require.Equal(t, "31", params["id"])
	require.Equal(t, "invoices.applications.download", repository.logs[1].Action)
	require.Empty(t, repository.logs[1].RequestBody)
	require.Equal(t, "admin.invoices.applications.list", repository.logs[2].Action)
	require.Empty(t, repository.logs[2].Extra)
	require.Equal(t, "admin.invoices.applications.download", repository.logs[3].Action)
}

func TestCouponAuditOmitsGrantContentAndRecipientSearch(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repository := &auditCaptureRepository{}
	auditService := service.NewAuditLogService(repository, nil)
	auditService.Start()
	defer auditService.Stop()

	router := gin.New()
	router.Use(gin.HandlerFunc(NewAuditLogMiddleware(auditService)))
	router.POST("/api/v1/admin/payment/coupons/:id/issue", func(c *gin.Context) {
		var body map[string]string
		require.NoError(t, c.ShouldBindJSON(&body))
		require.Equal(t, "private gift", body["grant_note"])
		c.Status(http.StatusOK)
	})
	router.GET("/api/v1/admin/payment/coupons/:id/grants", func(c *gin.Context) {
		c.Status(http.StatusOK)
	})
	router.GET("/api/v1/admin/payment/coupons/:id/issue/candidates", func(c *gin.Context) {
		require.Equal(t, "recipient@example.com", c.Query("keyword"))
		c.Status(http.StatusOK)
	})
	router.DELETE("/api/v1/admin/payment/coupons/:id", func(c *gin.Context) {
		c.Set(string(ContextKeyUser), AuthSubject{UserID: 42})
		var body map[string]string
		require.NoError(t, c.ShouldBindJSON(&body))
		require.Equal(t, "private reason", body["reason"])
		c.Status(http.StatusOK)
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/payment/coupons/1/issue", strings.NewReader(`{"grant_note":"private gift","remark":"internal note"}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(httptest.NewRecorder(), req)
	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/admin/payment/coupons/1/grants?user_email=user%40example.com&keyword=private", nil))
	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/admin/payment/coupons/1/issue/candidates?keyword=recipient%40example.com", nil))
	deleteReq := httptest.NewRequest(http.MethodDelete, "/api/v1/admin/payment/coupons/1", strings.NewReader(`{"reason":"private reason"}`))
	deleteReq.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(httptest.NewRecorder(), deleteReq)
	auditService.Stop()

	require.Len(t, repository.logs, 4)
	require.Equal(t, "<coupon body omitted>", repository.logs[0].RequestBody)
	require.Equal(t, "admin.payment.coupons.grants.list", repository.logs[1].Action)
	require.NotContains(t, repository.logs[1].Extra, "query")
	require.Equal(t, "admin.payment.coupons.issue.candidates.list", repository.logs[2].Action)
	require.Equal(t, map[string]string{"id": "1"}, repository.logs[2].Extra["params"])
	require.NotContains(t, repository.logs[2].Extra, "query")
	deleted := repository.logs[3]
	require.Equal(t, "admin.payment.coupons.delete", deleted.Action)
	require.Equal(t, http.MethodDelete, deleted.Method)
	require.Equal(t, http.StatusOK, deleted.StatusCode)
	require.Equal(t, int64(42), *deleted.ActorUserID)
	require.Equal(t, map[string]string{"id": "1"}, deleted.Extra["params"])
	require.Equal(t, "<coupon body omitted>", deleted.RequestBody)
}

func TestDeviceBanMutationsRecordStableActionsAndSafeDetails(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repository := &auditCaptureRepository{}
	auditService := service.NewAuditLogService(repository, nil)
	auditService.Start()
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set(string(ContextKeyUser), AuthSubject{UserID: 77})
		c.Set(string(ContextKeyUserRole), "admin")
	})
	router.Use(gin.HandlerFunc(NewAuditLogMiddleware(auditService)))
	for _, path := range []string{"/api/v1/admin/device-bans", "/api/v1/admin/device-bans/:id/revoke"} {
		router.POST(path, func(c *gin.Context) {
			SetAuditExtra(c, map[string]any{"audit_id": "audit-1", "ban_id": "ban-1", "device_ban_enabled": true, "device_id": "untrusted-device-id"})
			c.Status(http.StatusOK)
		})
	}
	for _, path := range []string{"/api/v1/admin/device-bans", "/api/v1/admin/device-bans/ban-1/revoke"} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, nil))
		require.Equal(t, http.StatusOK, w.Code)
	}
	auditService.Stop()
	require.Len(t, repository.logs, 2)
	byAction := make(map[string]*service.AuditLog, 2)
	for _, entry := range repository.logs {
		byAction[entry.Action] = entry
		require.Equal(t, int64(77), *entry.ActorUserID)
		require.Equal(t, "audit-1", entry.Extra["audit_id"])
		require.Equal(t, "ban-1", entry.Extra["ban_id"])
		require.Equal(t, true, entry.Extra["device_ban_enabled"])
		require.NotContains(t, entry.Extra, "device_id")
	}
	require.Contains(t, byAction, "admin.device_ban.create")
	require.Contains(t, byAction, "admin.device_ban.revoke")
}

func TestRequestAuditDownloadAbortStillRecordsAdminAccess(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repository := &auditCaptureRepository{}
	auditService := service.NewAuditLogService(repository, nil)
	auditService.Start()
	router := gin.New()
	router.Use(gin.HandlerFunc(NewAuditLogMiddleware(auditService)))
	router.GET("/api/v1/admin/request-audits/:id/payload", func(c *gin.Context) {
		c.Set(string(ContextKeyUser), AuthSubject{UserID: 77})
		c.Set(string(ContextKeyUserRole), "admin")
		SetAuditExtra(c, map[string]any{"audit_id": "audit-1", "part": "body", "result": "stream_failed", "raw_body": "private-content"})
		c.Status(http.StatusOK)
		c.Writer.WriteHeaderNow()
		panic(http.ErrAbortHandler)
	})
	require.PanicsWithValue(t, http.ErrAbortHandler, func() {
		router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/v1/admin/request-audits/audit-1/payload?mode=raw", nil))
	})
	auditService.Stop()
	require.Len(t, repository.logs, 1)
	entry := repository.logs[0]
	require.Equal(t, "admin.request_audit.payload.read", entry.Action)
	require.Equal(t, int64(77), *entry.ActorUserID)
	require.Equal(t, "stream_failed", entry.Extra["result"])
	require.NotContains(t, entry.Extra, "raw_body")
	require.Empty(t, entry.RequestBody)
}

type auditCaptureRepository struct {
	mu   sync.Mutex
	logs []*service.AuditLog
}

func (r *auditCaptureRepository) BatchInsert(_ context.Context, logs []*service.AuditLog) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.logs = append(r.logs, logs...)
	return int64(len(logs)), nil
}
func (r *auditCaptureRepository) Insert(_ context.Context, log *service.AuditLog) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.logs = append(r.logs, log)
	return nil
}
func (r *auditCaptureRepository) List(context.Context, *service.AuditLogFilter) (*service.AuditLogList, error) {
	return &service.AuditLogList{}, nil
}
func (r *auditCaptureRepository) GetByID(context.Context, int64) (*service.AuditLog, error) {
	return nil, service.ErrAuditLogNotFound
}
func (r *auditCaptureRepository) Count(context.Context) (int64, error) { return 0, nil }
func (r *auditCaptureRepository) TruncateAll(context.Context) error    { return nil }
func (r *auditCaptureRepository) DeleteBefore(context.Context, time.Time, int) (int64, error) {
	return 0, nil
}

func TestPromptAuditAdminOperationsUseOmittedBodiesAndAllowlistedDetails(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repository := &auditCaptureRepository{}
	auditService := service.NewAuditLogService(repository, nil)
	auditService.Start()

	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set(string(ContextKeyUser), AuthSubject{UserID: 77})
		c.Set(string(ContextKeyUserRole), "admin")
		c.Next()
	})
	router.Use(gin.HandlerFunc(NewAuditLogMiddleware(auditService)))
	router.PUT("/api/v1/admin/prompt-audit/config", func(c *gin.Context) {
		SetAuditExtra(c, map[string]any{
			"result": "failed", "error_code": "prompt_audit_config_conflict", "config_version": int64(9),
			"token": "audit-canary-secret", "raw_prompt": "audit-canary-prompt", "nested": map[string]any{"unsafe": true},
		})
		c.JSON(http.StatusConflict, gin.H{"ok": false})
	})
	router.POST("/api/v1/admin/prompt-audit/endpoints/probe", func(c *gin.Context) {
		SetAuditExtra(c, map[string]any{
			"result": "success", "guard_endpoint_id": "guard-1", "http_status": 200,
			"latency_ms": 12, "token_applied": true,
		})
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})

	for _, request := range []*http.Request{
		httptest.NewRequest(http.MethodPut, "/api/v1/admin/prompt-audit/config", bytes.NewBufferString(`{"expected_config_version":8,"token":"audit-canary-secret"}`)),
		httptest.NewRequest(http.MethodPost, "/api/v1/admin/prompt-audit/endpoints/probe", bytes.NewBufferString(`{"endpoint":{"token":"audit-canary-secret"}}`)),
	} {
		request.Header.Set("Content-Type", "application/json")
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
	}
	auditService.Stop()

	repository.mu.Lock()
	logs := append([]*service.AuditLog(nil), repository.logs...)
	repository.mu.Unlock()
	require.Len(t, logs, 2)

	byAction := make(map[string]*service.AuditLog, len(logs))
	for _, entry := range logs {
		byAction[entry.Action] = entry
		require.Equal(t, "<credential-bearing body omitted>", entry.RequestBody)
		require.NotContains(t, entry.RequestBody, "audit-canary")
		require.NotContains(t, entry.Extra, "token")
		require.NotContains(t, entry.Extra, "raw_prompt")
		require.NotContains(t, entry.Extra, "nested")
	}

	config := byAction["admin.prompt_audit.config.update"]
	require.NotNil(t, config)
	require.Equal(t, http.StatusConflict, config.StatusCode)
	require.Equal(t, "failed", config.Extra["result"])
	require.Equal(t, "prompt_audit_config_conflict", config.Extra["error_code"])
	require.EqualValues(t, 9, config.Extra["config_version"])

	probe := byAction["admin.prompt_audit.endpoint.probe"]
	require.NotNil(t, probe)
	require.Equal(t, http.StatusOK, probe.StatusCode)
	require.Equal(t, "success", probe.Extra["result"])
	require.Equal(t, "guard-1", probe.Extra["guard_endpoint_id"])
	require.Equal(t, true, probe.Extra["token_applied"])
}

func TestPromptAuditMutationAuditRoutesHaveStableActionsAndOmitBodies(t *testing.T) {
	expected := map[string]string{
		"PUT /api/v1/admin/prompt-audit/config":                   "admin.prompt_audit.config.update",
		"POST /api/v1/admin/prompt-audit/endpoints/probe":         "admin.prompt_audit.endpoint.probe",
		"DELETE /api/v1/admin/prompt-audit/events/:id":            "admin.prompt_audit.event.delete",
		"POST /api/v1/admin/prompt-audit/events/batch-delete":     "admin.prompt_audit.events.batch_delete",
		"POST /api/v1/admin/prompt-audit/events/delete-preview":   "admin.prompt_audit.events.delete_preview",
		"POST /api/v1/admin/prompt-audit/events/delete-by-filter": "admin.prompt_audit.events.filter_delete",
	}
	for route, action := range expected {
		require.Equal(t, action, auditActionOverrides[route])
		_, omitted := auditBodyOmittedRoutes[route]
		require.Truef(t, omitted, "%s must not persist its credential or confirmation-bearing body", route)
	}
}

func TestPasskeyLoginAuditUsesCanonicalLoginActionAndOmitsCredentialBody(t *testing.T) {
	route := "POST /api/v1/auth/passkey/login/finish"
	require.Equal(t, service.AuditActionLogin, auditActionOverrides[route])
	require.Contains(t, auditBodyOmittedRoutes, route)
}

// Ollama 会话保存的请求体整体就是浏览器 Cookie 明文，键级脱敏清单曾漏掉裸键
// "session"，必须走整体不入库路径，防止会话凭证长期留存在 audit_logs。
func TestOllamaCloudUsageSessionRouteOmitsAuditBody(t *testing.T) {
	gin.SetMode(gin.TestMode)
	require.Contains(t, auditBodyOmittedRoutes, "PUT /api/v1/admin/accounts/:id/ollama-cloud-usage/session")

	repository := &auditCaptureRepository{}
	auditService := service.NewAuditLogService(repository, nil)
	auditService.Start()

	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set(string(ContextKeyUser), AuthSubject{UserID: 77})
		c.Set(string(ContextKeyUserRole), "admin")
		c.Next()
	})
	router.Use(gin.HandlerFunc(NewAuditLogMiddleware(auditService)))
	router.PUT("/api/v1/admin/accounts/:id/ollama-cloud-usage/session", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})

	request := httptest.NewRequest(http.MethodPut, "/api/v1/admin/accounts/7/ollama-cloud-usage/session",
		bytes.NewBufferString(`{"session":"wos-session=audit-canary-cookie; __Secure-authjs.session-token.0=audit-canary-shard"}`))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	require.Equal(t, http.StatusOK, recorder.Code)
	auditService.Stop()

	repository.mu.Lock()
	logs := append([]*service.AuditLog(nil), repository.logs...)
	repository.mu.Unlock()
	require.Len(t, logs, 1)
	require.Equal(t, "<credential-bearing body omitted>", logs[0].RequestBody)
	require.NotContains(t, logs[0].RequestBody, "audit-canary")
}

// MCP OAuth 是机器凭证：只读工具同样可以批量读取邮箱等数据，必须全部入审计并带上 grant。
func TestAuditRecordsEveryMCPOAuthReadWithGrant(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repository := &auditCaptureRepository{}
	auditService := service.NewAuditLogService(repository, nil)
	auditService.Start()

	for _, authMethod := range []string{service.AuditAuthMethodMCPOAuth, ""} {
		router := gin.New()
		router.Use(func(c *gin.Context) {
			c.Set(string(ContextKeyUser), AuthSubject{UserID: 77})
			c.Set(string(ContextKeyUserRole), service.RoleAdmin)
			if authMethod != "" {
				c.Set("auth_method", authMethod)
				SetAuditExtra(c, map[string]any{"mcp_grant_id": "grant-1", "mcp_tool": "admin_list_users"})
			}
			c.Next()
		})
		router.Use(gin.HandlerFunc(NewAuditLogMiddleware(auditService)))
		router.GET("/api/v1/admin/users", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"items": []any{}}) })
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/admin/users?search=a", nil))
		require.Equal(t, http.StatusOK, recorder.Code)
	}
	auditService.Stop()

	repository.mu.Lock()
	logs := append([]*service.AuditLog(nil), repository.logs...)
	repository.mu.Unlock()
	require.Len(t, logs, 1, "browser reads stay outside the audit log")
	require.Equal(t, service.AuditAuthMethodMCPOAuth, logs[0].AuthMethod)
	require.Equal(t, "admin.users.read", logs[0].Action)
	require.Equal(t, "grant-1", logs[0].Extra["mcp_grant_id"])
	require.Equal(t, "admin_list_users", logs[0].Extra["mcp_tool"])
}
