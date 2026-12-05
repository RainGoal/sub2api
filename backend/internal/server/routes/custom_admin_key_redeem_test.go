//go:build unit

package routes

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	adminhandler "github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type scopedFulfillmentCodes struct {
	service.RedeemCodeRepository
	reads int
}

func (r *scopedFulfillmentCodes) GetByCode(_ context.Context, code string) (*service.RedeemCode, error) {
	r.reads++
	userID, groupID := int64(7), int64(3)
	return &service.RedeemCode{
		ID: 11, Code: code, Type: service.RedeemTypeSubscription, Status: service.StatusUsed,
		UsedBy: &userID, GroupID: &groupID, ValidityDays: 30, Notes: "private-record-note",
	}, nil
}

type scopedFulfillmentAudit struct {
	service.AuditLogRepository
	logs []*service.AuditLog
}

func (r *scopedFulfillmentAudit) BatchInsert(_ context.Context, logs []*service.AuditLog) (int64, error) {
	r.logs = append(r.logs, logs...)
	return int64(len(logs)), nil
}

func TestScopedAdminRedeemFulfillmentRouteAndAudit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const path = "/api/v1/admin/redeem-codes/create-and-redeem"
	const body = `{"code":"subscription-code","type":"subscription","user_id":7,"group_id":3,"validity_days":30,"notes":"private-request-note"}`
	for _, tc := range []struct {
		permission string
		status     int
	}{
		{"redeem.fulfill", http.StatusOK},
		{"payment.fulfill", http.StatusForbidden},
	} {
		t.Run(tc.permission, func(t *testing.T) {
			settings := service.NewSettingService(nil, nil)
			settings.SetScopedAdminKeyRepository(&scopedRouteKeys{})
			key, item, err := settings.CreateScopedAdminKey(context.Background(), service.ScopedAdminKeyInput{
				Name: "兑换交付", Enabled: true, Policy: adminaccess.Policy{GlobalPermissions: []string{tc.permission}},
			}, 9)
			require.NoError(t, err)
			require.True(t, strings.HasPrefix(key, "adm_sc_"))

			codes := &scopedFulfillmentCodes{}
			auditRepo := &scopedFulfillmentAudit{}
			audit := service.NewAuditLogService(auditRepo, nil)
			audit.Start()
			t.Cleanup(audit.Stop)
			auth := middleware.NewAdminAuthMiddleware(nil, service.NewUserService(&scopedRouteUsers{}, nil, nil, nil), settings, audit)
			r := gin.New()
			RegisterAdminRoutes(r.Group("/api/v1"), &handler.Handlers{Admin: &handler.AdminHandlers{
				Account: &adminhandler.AccountHandler{},
				Redeem:  adminhandler.NewRedeemHandler(nil, service.NewRedeemService(codes, nil, nil, nil, nil, nil, nil, nil)),
			}}, auth, middleware.AuditLogMiddleware(func(c *gin.Context) { c.Next() }), middleware.StepUpAuthMiddleware(func(c *gin.Context) { c.Next() }), nil, nil)

			req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
			req.Header.Set("x-api-key", key)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Idempotency-Key", "private-idempotency-key")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			require.Equal(t, tc.status, w.Code, w.Body.String())
			if tc.status == http.StatusOK {
				require.Equal(t, 1, codes.reads)
				require.JSONEq(t, `{"code":0,"message":"success","data":{"redeem_code":{"id":11,"code":"subscription-code","type":"subscription","value":0,"status":"used","used_by":7,"used_at":null,"created_at":"0001-01-01T00:00:00Z","group_id":3,"validity_days":30}}}`, w.Body.String())
			} else {
				require.Zero(t, codes.reads)
				require.Contains(t, w.Body.String(), "FORBIDDEN")
			}

			audit.Stop()
			require.Len(t, auditRepo.logs, 1)
			entry := auditRepo.logs[0]
			require.Equal(t, "admin.api_key.request", entry.Action)
			require.Equal(t, path, entry.Path)
			require.Equal(t, http.MethodPost, entry.Method)
			require.Equal(t, tc.status, entry.StatusCode)
			require.Equal(t, item.ID, entry.Extra["admin_key_id"])
			require.NotNil(t, entry.ActorUserID)
			require.Equal(t, int64(9), *entry.ActorUserID)
			if tc.status == http.StatusForbidden {
				require.Equal(t, "permission_denied", entry.Extra["denial_reason"])
			}
			record, err := json.Marshal(entry)
			require.NoError(t, err)
			for _, secret := range []string{key, "subscription-code", "private-idempotency-key", "private-request-note", "private-record-note"} {
				require.NotContains(t, string(record), secret)
			}
		})
	}
}
