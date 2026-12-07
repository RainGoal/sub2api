//go:build unit

package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/testutil"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestPaymentCouponAdminEndpoints(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	db := testutil.OpenPaymentCouponTestDB(t)
	coupons := service.NewPaymentCouponService(db)
	payments := service.NewPaymentService(db, payment.NewRegistry(), payment.NewDefaultLoadBalancer(db, nil), nil, nil, nil, nil, nil, nil)
	payments.SetCouponService(coupons)
	h := NewPaymentCouponHandler(coupons)
	orderHandler := NewPaymentHandler(payments, nil)
	r := gin.New()
	group := r.Group("/api/v1/admin/payment", func(c *gin.Context) {
		if role := c.GetHeader("X-Test-Role"); role != "" {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 42})
			c.Set(string(middleware.ContextKeyUserRole), role)
		}
	})
	group.GET("/coupons", h.ListTemplates)
	group.POST("/coupons", h.CreateTemplate)
	group.GET("/coupons/:id", h.GetTemplate)
	group.PUT("/coupons/:id", h.UpdateTemplate)
	group.DELETE("/coupons/:id", h.DeleteTemplate)
	group.POST("/coupons/:id/status", h.SetTemplateStatus)
	group.POST("/coupons/:id/issue/preview", h.PreviewIssue)
	group.POST("/coupons/:id/issue", h.Issue)
	group.GET("/coupons/:id/batches", h.ListBatches)
	group.POST("/coupons/batches/:batch_id/revoke", h.RevokeBatch)
	group.GET("/coupons/:id/grants", h.ListGrants)
	group.POST("/coupons/grants/:grant_id/revoke", h.RevokeGrant)
	group.GET("/orders", orderHandler.ListOrders)
	group.GET("/orders/:id", orderHandler.GetOrderDetail)
	group.POST("/orders/:id/refund", orderHandler.ProcessRefund)

	send := func(method, path, raw, role string, status int) string {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/api/v1/admin/payment"+path, strings.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Test-Role", role)
		r.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, w.Body.String())
		return w.Body.String()
	}
	request := func(method, path, raw string, status int) string {
		t.Helper()
		return send(method, path, raw, service.RoleAdmin, status)
	}
	makeUser := func(email string) *dbent.User {
		t.Helper()
		u, err := db.User.Create().SetEmail(email).SetPasswordHash("test").Save(ctx)
		require.NoError(t, err)
		return u
	}
	alice, bob := makeUser("alice@example.com"), makeUser("bob@example.com")
	plan, err := db.SubscriptionPlan.Create().SetGroupID(1).SetName("Gold").SetPrice(100).Save(ctx)
	require.NoError(t, err)
	templateJSON := fmt.Sprintf(`{"code":"GOLD-10","name":"Gold deal","scope":"subscription","plan_ids":[%d],"discount_type":"fixed_amount","discount_value":10,"max_per_user":2}`, plan.ID)
	send(http.MethodGet, "/coupons", "", "", http.StatusUnauthorized)
	send(http.MethodPost, "/coupons", templateJSON, service.RoleUser, http.StatusForbidden)
	request(http.MethodPost, "/coupons", `{"name":"bad","scope":"all","discount_type":"fixed_amount","discount_value":5,"currency":"ANY"}`, http.StatusBadRequest)
	created := request(http.MethodPost, "/coupons", templateJSON, http.StatusCreated)
	require.Contains(t, created, `"created_by":42`)
	require.Contains(t, created, `"has_order_history":false`)
	require.Contains(t, created, `"unexpired_available_count":0`)
	templateID := couponAdminResponseID(t, created, "id")
	path := "/coupons/" + strconv.FormatInt(templateID, 10)
	require.Contains(t, request(http.MethodGet, path, "", http.StatusOK), `"plan_names":["Gold"]`)
	request(http.MethodGet, "/coupons/-1", "", http.StatusBadRequest)
	request(http.MethodGet, "/coupons?scope=invalid", "", http.StatusBadRequest)
	filtered := request(http.MethodGet, "/coupons?status=active&scope=subscription&keyword=goLD-10", "", http.StatusOK)
	require.Contains(t, filtered, `"total":1`)
	require.Contains(t, filtered, `"active_template_count":1`)
	require.Contains(t, filtered, `"total_discount_by_currency":{}`)
	require.Contains(t, request(http.MethodGet, "/coupons?keyword=%25", "", http.StatusOK), `"total":0`)
	request(http.MethodPut, path, strings.Replace(templateJSON, "Gold deal", "Gold renamed", 1), http.StatusOK)
	request(http.MethodPost, path+"/status", `{"status":"unknown"}`, http.StatusBadRequest)
	require.Contains(t, request(http.MethodPost, path+"/status", `{"status":"disabled"}`, http.StatusOK), `"status":"disabled"`)
	require.Contains(t, request(http.MethodGet, "/coupons?status=disabled", "", http.StatusOK), `"active_template_count":0`)
	request(http.MethodPost, path+"/status", `{"status":"active"}`, http.StatusOK)

	issue := fmt.Sprintf(`{"target_type":"specific_users","user_ids":[%d,%d],"identifiers":["ALICE@example.com","missing@example.com"],"grant_note":"Gift note","remark":"Internal remark"}`, alice.ID, bob.ID)
	preview := request(http.MethodPost, path+"/issue/preview", issue, http.StatusOK)
	require.Contains(t, preview, `"issued_count":2`)
	require.Contains(t, preview, `"skipped_count":1`)
	require.Contains(t, preview, "missing@example.com")
	oversize := strings.Replace(issue, "Gift note", strings.Repeat("券", 201), 1)
	request(http.MethodPost, path+"/issue", oversize, http.StatusBadRequest)
	batchID := couponAdminResponseID(t, request(http.MethodPost, path+"/issue", issue, http.StatusOK), "batch_id")
	require.Contains(t, request(http.MethodGet, path, "", http.StatusOK), `"unexpired_available_count":2`)
	require.Contains(t, request(http.MethodPut, path, strings.Replace(templateJSON, `"discount_value":10`, `"discount_value":11`, 1), http.StatusConflict), "COUPON_TEMPLATE_RULES_IMMUTABLE")
	require.Contains(t, request(http.MethodGet, path+"/batches", "", http.StatusOK), `"remark":"Internal remark"`)
	require.Contains(t, request(http.MethodGet, path+"/grants?batch_id=-1", "", http.StatusBadRequest), "Invalid batch_id")
	grants := request(http.MethodGet, fmt.Sprintf("%s/grants?user_id=%d&user_email=ALICE@example.com&keyword=alice&batch_id=%d&status=available", path, alice.ID, batchID), "", http.StatusOK)
	require.Contains(t, grants, `"notified_at":null`)
	require.Contains(t, grants, `"grant_note":"Gift note"`)
	require.Contains(t, grants, `"total":1`)
	require.NotContains(t, grants, "bob@example.com")

	aliceGrants, err := coupons.ListAvailableCheckoutCoupons(ctx, alice.ID)
	require.NoError(t, err)
	require.Len(t, aliceGrants, 1)
	order := testutil.CreateCouponTestOrder(t, db, alice, "admin-coupon")
	testutil.SeedConsumedOrderCoupon(t, db, order, aliceGrants[0].ID, templateID)
	require.Contains(t, request(http.MethodGet, path, "", http.StatusOK), `"has_order_history":true`)
	grants = request(http.MethodGet, path+"/grants?status=used", "", http.StatusOK)
	require.Contains(t, grants, `"discount_amount":10`)
	require.Contains(t, grants, `"used_order_id":`+strconv.FormatInt(order.ID, 10))
	summary := request(http.MethodGet, "/coupons?keyword=does-not-exist", "", http.StatusOK)
	require.Contains(t, summary, `"total":0`)
	require.Contains(t, summary, `"used_count":1`)
	require.Contains(t, summary, `"total_discount_by_currency":{"CNY":10}`)
	batch := request(http.MethodPost, fmt.Sprintf("/coupons/batches/%d/revoke", batchID), `{"reason":"recall"}`, http.StatusOK)
	require.Contains(t, batch, `"revoked_count":1`)
	require.Contains(t, batch, `"revoked_by":42`)
	request(http.MethodPost, fmt.Sprintf("/coupons/grants/%d/revoke", aliceGrants[0].ID), `{"reason":"used coupon"}`, http.StatusConflict)
	request(http.MethodPost, path+"/issue", fmt.Sprintf(`{"target_type":"specific_users","user_ids":[%d]}`, bob.ID), http.StatusOK)
	bobGrants, err := coupons.ListAvailableCheckoutCoupons(ctx, bob.ID)
	require.NoError(t, err)
	require.Len(t, bobGrants, 1)
	require.Contains(t, request(http.MethodPost, fmt.Sprintf("/coupons/grants/%d/revoke", bobGrants[0].ID), `{"reason":"manual recall"}`, http.StatusOK), `"status":"revoked"`)

	orderPath := fmt.Sprintf("/orders/%d", order.ID)
	for _, endpoint := range []string{"/orders", orderPath} {
		body := request(http.MethodGet, endpoint, "", http.StatusOK)
		require.Contains(t, body, `"coupon":{`)
		require.Contains(t, body, `"grant_note":"Gift note"`)
		require.Contains(t, body, `"status":"consumed"`)
	}
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api.php" || r.URL.Query().Get("act") != "refund" || r.FormValue("money") != "90.00" {
			t.Errorf("unexpected refund request %s with money %s", r.URL.String(), r.FormValue("money"))
		}
		_, _ = w.Write([]byte(`{"code":1}`))
	}))
	defer gateway.Close()
	providerConfig, err := json.Marshal(map[string]string{"pid": "test", "pkey": "test", "apiBase": gateway.URL, "notifyUrl": gateway.URL, "returnUrl": gateway.URL})
	require.NoError(t, err)
	instance, err := db.PaymentProviderInstance.Create().SetProviderKey(payment.TypeEasyPay).SetName("Refund test").
		SetConfig(string(providerConfig)).SetSupportedTypes(payment.TypeAlipay).SetEnabled(true).SetRefundEnabled(true).Save(ctx)
	require.NoError(t, err)
	require.NoError(t, db.PaymentOrder.UpdateOneID(order.ID).SetProviderInstanceID(strconv.FormatInt(instance.ID, 10)).Exec(ctx))
	result := request(http.MethodPost, orderPath+"/refund", `{"return_coupon":true}`, http.StatusOK)
	require.Contains(t, result, `"success":true`)
	require.Contains(t, request(http.MethodGet, orderPath, "", http.StatusOK), `"status":"refunded_returned"`)
	template := request(http.MethodGet, path, "", http.StatusOK)
	require.Contains(t, template, `"used_count":0`)
	require.Contains(t, template, `"has_order_history":true`)
	deleted := request(http.MethodDelete, path, `{"revoke_available":true,"reason":"retire offer"}`, http.StatusOK)
	require.Contains(t, deleted, `"mode":"soft"`)
	require.Contains(t, deleted, `"revoked_count":1`)
	request(http.MethodGet, path, "", http.StatusNotFound)
	require.Contains(t, request(http.MethodGet, orderPath, "", http.StatusOK), `"status":"refunded_returned"`)
}

func TestPaymentCouponDeleteTemplateRequests(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	db := testutil.OpenPaymentCouponTestDB(t)
	coupons := service.NewPaymentCouponService(db)
	user, err := db.User.Create().SetEmail("delete@example.com").SetPasswordHash("test").Save(ctx)
	require.NoError(t, err)
	router := gin.New()
	router.DELETE("/coupons/:id", func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 42})
		c.Set(string(middleware.ContextKeyUserRole), service.RoleAdmin)
	}, NewPaymentCouponHandler(coupons).DeleteTemplate)
	send := func(path, body string, status int) string {
		t.Helper()
		r := httptest.NewRequest(http.MethodDelete, path, nil)
		if body != "" {
			r = httptest.NewRequest(http.MethodDelete, path, strings.NewReader(body))
			r.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		require.Equal(t, status, w.Code, w.Body.String())
		return w.Body.String()
	}
	create := func(name string, issue bool) (int64, string) {
		t.Helper()
		template, err := coupons.CreateTemplate(ctx, 42, service.CouponTemplateInput{
			Name: name, Scope: "all", DiscountType: "percent", DiscountValue: 10,
		})
		require.NoError(t, err)
		if issue {
			_, _, err := coupons.IssueCoupons(ctx, template.ID, 42, service.CouponIssueInput{
				TargetType: service.CouponTargetSpecificUsers, UserIDs: []int64{user.ID},
			})
			require.NoError(t, err)
		}
		return template.ID, fmt.Sprintf("/coupons/%d", template.ID)
	}
	send("/coupons/0", "", http.StatusBadRequest)
	id, unissued := create("Unissued", false)
	for _, query := range []string{"revoke_available=", "revoke_available=yes", "revoke_available=true&revoke_available=false", "revoke_available=%ZZ"} {
		send(unissued+"?"+query, "", http.StatusBadRequest)
	}
	send(unissued, `{"revoke_available":"true"}`, http.StatusBadRequest)
	require.JSONEq(t, fmt.Sprintf(`{"code":0,"message":"success","data":{"id":%d,"mode":"hard","revoked_count":0}}`, id), send(unissued, "", http.StatusOK))
	require.Contains(t, send(unissued, "", http.StatusNotFound), `"reason":"COUPON_TEMPLATE_NOT_FOUND"`)

	_, queryTemplate := create("Revoke by query", true)
	conflict := send(queryTemplate+"?revoke_available=true", `{"revoke_available":false}`, http.StatusConflict)
	require.Contains(t, conflict, `"reason":"COUPON_TEMPLATE_HAS_AVAILABLE_COUPONS"`)
	require.Contains(t, conflict, `"metadata":{"available_count":"1"}`)
	require.Contains(t, send(queryTemplate+"?revoke_available=true", "", http.StatusOK), `"revoked_count":1`)

	_, bodyTemplate := create("Revoke by body", true)
	require.Contains(t, send(bodyTemplate, `{"revoke_available":true,"reason":"Recall grant"}`, http.StatusOK), `"revoked_count":1`)
}

func TestPaymentCouponIssueCandidates(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	db := testutil.OpenPaymentCouponTestDB(t)
	coupons := service.NewPaymentCouponService(db)
	template, err := coupons.CreateTemplate(ctx, 42, service.CouponTemplateInput{
		Name: "Candidates", Scope: "all", DiscountType: "percent", DiscountValue: 10,
	})
	require.NoError(t, err)
	alice, err := db.User.Create().SetEmail("alice@example.com").SetPasswordHash("test").SetTotalRecharged(20).Save(ctx)
	require.NoError(t, err)
	_, err = db.User.Create().SetEmail("bob@example.com").SetPasswordHash("test").Save(ctx)
	require.NoError(t, err)
	_, _, err = coupons.IssueCoupons(ctx, template.ID, 42, service.CouponIssueInput{
		TargetType: service.CouponTargetSpecificUsers, UserIDs: []int64{alice.ID},
	})
	require.NoError(t, err)
	h := NewPaymentCouponHandler(coupons)
	r := gin.New()
	r.GET("/coupons/:id/issue/candidates", func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 42})
		c.Set(string(middleware.ContextKeyUserRole), service.RoleAdmin)
	}, h.ListIssueCandidates)
	path := fmt.Sprintf("/coupons/%d/issue/candidates", template.ID)
	request := func(path string, status int) string {
		t.Helper()
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, status, w.Code, w.Body.String())
		return w.Body.String()
	}
	defaultPage := request(path, http.StatusOK)
	require.Contains(t, defaultPage, `"total":1`)
	require.Contains(t, defaultPage, `"email":"bob@example.com"`)
	require.NotContains(t, defaultPage, `"email":"alice@example.com"`)
	all := request(path+"?eligible_only=false&page_size=500", http.StatusOK)
	require.Contains(t, all, `"total":2`)
	require.Contains(t, all, `"page_size":100`)
	require.Contains(t, all, `"email":"alice@example.com"`)
	require.Contains(t, all, `"eligible":false`)
	filtered := request(path+"?keyword=BOB&role=user&has_recharged=false&registered_after=2000-01-01T00:00:00Z&registered_before=2100-01-01T00:00:00Z", http.StatusOK)
	require.Contains(t, filtered, `"total":1`)
	require.Contains(t, filtered, `"email":"bob@example.com"`)
	request("/coupons/0/issue/candidates", http.StatusBadRequest)
	request("/coupons/999/issue/candidates", http.StatusNotFound)
	for _, query := range []string{
		"role=owner", "subscription_status=expired", "subscription_group_id=invalid", "subscription_group_id=-1",
		"eligible_only=", "eligible_only=0", "has_recharged=", "has_recharged=maybe",
		"min_total_recharged=NaN", "min_total_recharged=", "min_balance=%2BInf", "min_balance=-1",
		"active_within_days=0", "active_within_days=3651", "registered_after=invalid", "registered_before=",
		"registered_after=2026-01-01T00:00:00Z&registered_before=2025-01-01T00:00:00Z", "keyword=%ZZ",
	} {
		t.Run(query, func(t *testing.T) {
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path+"?"+query, nil))
			require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
		})
	}
}

func couponAdminResponseID(t *testing.T, body, field string) int64 {
	t.Helper()
	var result struct {
		Data map[string]json.RawMessage `json:"data"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &result))
	var id int64
	require.NoError(t, json.Unmarshal(result.Data[field], &id))
	require.Positive(t, id)
	return id
}
