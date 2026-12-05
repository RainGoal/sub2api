package server_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/enttest"
	"github.com/Wei-Shaw/sub2api/ent/usersubscription"
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/handler/dto"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

type redeemFulfillmentIdempotencyRepo struct {
	service.IdempotencyRepository
	records []service.IdempotencyRecord
}

func (r *redeemFulfillmentIdempotencyRepo) CreateProcessing(ctx context.Context, record *service.IdempotencyRecord) (bool, error) {
	existing, _ := r.GetByScopeAndKeyHash(ctx, record.Scope, record.IdempotencyKeyHash)
	if existing != nil {
		return false, nil
	}
	record.ID = int64(len(r.records) + 1)
	r.records = append(r.records, *record)
	return true, nil
}

func (r *redeemFulfillmentIdempotencyRepo) GetByScopeAndKeyHash(_ context.Context, scope, hash string) (*service.IdempotencyRecord, error) {
	for _, record := range r.records {
		if record.Scope == scope && record.IdempotencyKeyHash == hash {
			return &record, nil
		}
	}
	return nil, nil
}

func (r *redeemFulfillmentIdempotencyRepo) MarkSucceeded(_ context.Context, id int64, status int, body string, expiresAt time.Time) error {
	record := &r.records[id-1]
	record.Status = service.IdempotencyStatusSucceeded
	record.ResponseStatus = &status
	record.ResponseBody = &body
	record.LockedUntil = nil
	record.ExpiresAt = expiresAt
	return nil
}

func (r *redeemFulfillmentIdempotencyRepo) MarkFailedRetryable(_ context.Context, id int64, reason string, lockedUntil, expiresAt time.Time) error {
	record := &r.records[id-1]
	record.Status = service.IdempotencyStatusFailedRetryable
	record.ErrorReason = &reason
	record.LockedUntil = &lockedUntil
	record.ExpiresAt = expiresAt
	return nil
}

func newRedeemFulfillmentTestRouter(t *testing.T, restricted bool) (*gin.Engine, *dbent.Client) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := sql.Open("sqlite", "file:redeem-fulfillment-test?mode=memory&cache=shared&_pragma=foreign_keys(1)")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	client := enttest.NewClient(t, enttest.WithOptions(dbent.Driver(entsql.OpenDB(dialect.SQLite, db))))
	t.Cleanup(func() { _ = client.Close() })

	subs := service.NewSubscriptionService(repository.NewGroupRepository(client, db), repository.NewUserSubscriptionRepository(client), nil, client, nil)
	t.Cleanup(subs.Stop)
	redeem := service.NewRedeemService(repository.NewRedeemCodeRepository(client), repository.NewUserRepository(client, db), subs, nil, nil, client, nil, nil)
	prior := service.DefaultIdempotencyCoordinator()
	t.Cleanup(func() { service.SetDefaultIdempotencyCoordinator(prior) })
	service.SetDefaultIdempotencyCoordinator(service.NewIdempotencyCoordinator(&redeemFulfillmentIdempotencyRepo{}, service.DefaultIdempotencyConfig()))

	router := gin.New()
	if restricted {
		router.Use(func(c *gin.Context) {
			principal := &adminaccess.Principal{KeyID: "test-key", Policy: adminaccess.Policy{GlobalPermissions: []string{"redeem.fulfill"}}}
			c.Request = c.Request.WithContext(adminaccess.WithPrincipal(c.Request.Context(), principal))
		})
	}
	router.POST("/api/v1/admin/redeem-codes/create-and-redeem", admin.NewRedeemHandler(nil, redeem).CreateAndRedeem)
	return router, client
}

func postRedeemFulfillment(t *testing.T, router *gin.Engine, key string, payload map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(payload)
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/redeem-codes/create-and-redeem", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", key)
	resp := httptest.NewRecorder()
	router.ServeHTTP(resp, req)
	return resp
}

func requireFulfilledRedeemCode(t *testing.T, resp *httptest.ResponseRecorder) dto.AdminRedeemCode {
	t.Helper()
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	var result struct {
		Data struct {
			RedeemCode dto.AdminRedeemCode `json:"redeem_code"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &result))
	require.Equal(t, service.StatusUsed, result.Data.RedeemCode.Status)
	return result.Data.RedeemCode
}

func TestCreateAndRedeem_SubscriptionValueOptionalAndReplay(t *testing.T) {
	for _, explicitZero := range []bool{false, true} {
		name := "omitted"
		if explicitZero {
			name = "zero"
		}
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			router, client := newRedeemFulfillmentTestRouter(t, true)
			user := client.User.Create().SetEmail("target@example.com").SetPasswordHash("hash").SaveX(ctx)
			group := client.Group.Create().SetName("test-subs").SetSubscriptionType(service.SubscriptionTypeSubscription).SaveX(ctx)
			payload := map[string]any{
				"code": "subscription-reward", "type": service.RedeemTypeSubscription, "user_id": user.ID,
				"group_id": group.ID, "validity_days": 14, "notes": "internal note",
			}
			if explicitZero {
				payload["value"] = 0
			}

			first := postRedeemFulfillment(t, router, "initial-order", payload)
			code := requireFulfilledRedeemCode(t, first)
			require.Equal(t, service.RedeemTypeSubscription, code.Type)
			require.Zero(t, code.Value)
			require.Equal(t, &group.ID, code.GroupID)
			require.Equal(t, &user.ID, code.UsedBy)
			require.NotContains(t, first.Body.String(), `"notes"`)

			subscription := client.UserSubscription.Query().Where(usersubscription.UserIDEQ(user.ID), usersubscription.GroupIDEQ(group.ID)).OnlyX(ctx)
			require.Equal(t, subscription.StartsAt.AddDate(0, 0, 14), subscription.ExpiresAt)
			if explicitZero {
				delete(payload, "value")
			} else {
				payload["value"] = 0
			}
			cached := postRedeemFulfillment(t, router, "initial-order", payload)
			require.Equal(t, "true", cached.Header().Get("X-Idempotency-Replayed"))
			cachedCode := requireFulfilledRedeemCode(t, cached)
			require.Equal(t, "***", cachedCode.Code)
			cachedCode.Code = code.Code
			require.Equal(t, code, cachedCode)
			require.NotContains(t, cached.Body.String(), `"notes"`)
			retried := postRedeemFulfillment(t, router, "retry-order", payload)
			require.Empty(t, retried.Header().Get("X-Idempotency-Replayed"))
			require.JSONEq(t, first.Body.String(), retried.Body.String())
			require.Equal(t, subscription.ExpiresAt, client.UserSubscription.GetX(ctx, subscription.ID).ExpiresAt)
			require.Equal(t, 1, client.RedeemCode.Query().CountX(ctx))
		})
	}
}

func TestCreateAndRedeem_LegacyBalanceAndRequiredValue(t *testing.T) {
	ctx := t.Context()
	router, client := newRedeemFulfillmentTestRouter(t, false)
	user := client.User.Create().SetEmail("target@example.com").SetPasswordHash("hash").SaveX(ctx)
	payload := map[string]any{"code": "legacy-order", "value": 10.25, "user_id": user.ID, "notes": "order reference"}
	for _, key := range []string{"first", "retry"} {
		code := requireFulfilledRedeemCode(t, postRedeemFulfillment(t, router, key, payload))
		require.Equal(t, service.RedeemTypeBalance, code.Type)
		require.Equal(t, 10.25, code.Value)
		require.Equal(t, "order reference", code.Notes)
	}
	require.Equal(t, 10.25, client.User.GetX(ctx, user.ID).Balance)

	for _, codeType := range []string{"", service.RedeemTypeBalance, service.RedeemTypeConcurrency, service.RedeemTypeInvitation} {
		payload := map[string]any{"code": "missing-value", "type": codeType, "user_id": user.ID}
		require.Equal(t, http.StatusBadRequest, postRedeemFulfillment(t, router, "missing-value", payload).Code)
		payload["value"] = 0
		require.Equal(t, http.StatusBadRequest, postRedeemFulfillment(t, router, "zero-value", payload).Code)
	}
	require.Equal(t, 1, client.RedeemCode.Query().CountX(ctx))
}

func TestCreateAndRedeem_ScopedCodeReuseChecksFulfillmentTerms(t *testing.T) {
	ctx := t.Context()
	router, client := newRedeemFulfillmentTestRouter(t, true)
	user := client.User.Create().SetEmail("target@example.com").SetPasswordHash("hash").SaveX(ctx)
	group := client.Group.Create().SetName("test-subs").SetSubscriptionType(service.SubscriptionTypeSubscription).SaveX(ctx)
	subCode := client.RedeemCode.Create().SetCode("existing-sub").SetType(service.RedeemTypeSubscription).
		SetGroupID(group.ID).SetValidityDays(14).SetNotes("internal note").SaveX(ctx)
	balanceCode := client.RedeemCode.Create().SetCode("existing-balance").SetValue(10.12345679).SaveX(ctx)

	for name, payload := range map[string]map[string]any{
		"wrong-type":  {"code": subCode.Code, "value": 10},
		"wrong-value": {"code": balanceCode.Code, "value": 11},
		"wrong-group": {"code": subCode.Code, "type": service.RedeemTypeSubscription, "group_id": group.ID + 1, "validity_days": 14},
		"wrong-days":  {"code": subCode.Code, "type": service.RedeemTypeSubscription, "group_id": group.ID, "validity_days": 7},
	} {
		t.Run(name, func(t *testing.T) {
			payload["user_id"] = user.ID
			resp := postRedeemFulfillment(t, router, name, payload)
			require.Equal(t, http.StatusConflict, resp.Code, resp.Body.String())
			require.Contains(t, resp.Body.String(), `"reason":"REDEEM_CODE_CONFLICT"`)
		})
	}
	require.Equal(t, service.StatusUnused, client.RedeemCode.GetX(ctx, subCode.ID).Status)
	require.Equal(t, service.StatusUnused, client.RedeemCode.GetX(ctx, balanceCode.ID).Status)

	matchesStoredBalance := map[string]any{"code": balanceCode.Code, "value": 10.123456789, "user_id": user.ID}
	code := requireFulfilledRedeemCode(t, postRedeemFulfillment(t, router, "matching-balance", matchesStoredBalance))
	require.Equal(t, balanceCode.Value, code.Value)
	matchesStoredBalance["user_id"] = user.ID + 1
	conflict := postRedeemFulfillment(t, router, "different-user", matchesStoredBalance)
	require.Equal(t, http.StatusConflict, conflict.Code, conflict.Body.String())
	require.Contains(t, conflict.Body.String(), `"reason":"REDEEM_CODE_CONFLICT"`)

	invitation := map[string]any{"code": "new-invitation", "type": service.RedeemTypeInvitation, "value": 1, "user_id": user.ID}
	resp := postRedeemFulfillment(t, router, "invitation", invitation)
	require.Equal(t, http.StatusBadRequest, resp.Code, resp.Body.String())
	require.Contains(t, resp.Body.String(), `"reason":"REDEEM_CODE_UNSUPPORTED_TYPE"`)
	require.Equal(t, 2, client.RedeemCode.Query().CountX(ctx))
}
