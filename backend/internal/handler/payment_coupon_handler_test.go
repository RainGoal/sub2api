//go:build unit

package handler

import (
	"context"
	"encoding/json"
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

type couponTestSettings struct {
	service.SettingRepository
}

func (couponTestSettings) GetMultiple(context.Context, []string) (map[string]string, error) {
	return map[string]string{}, nil
}

func TestPaymentCouponUserEndpoints(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	db := testutil.OpenPaymentCouponTestDB(t)
	coupons := service.NewPaymentCouponService(db)
	newUser := func(email string) *dbent.User {
		u, err := db.User.Create().SetEmail(email).SetPasswordHash("test").Save(ctx)
		require.NoError(t, err)
		return u
	}
	alice, bob := newUser("coupon-alice@example.com"), newUser("coupon-bob@example.com")
	plan, err := db.SubscriptionPlan.Create().SetGroupID(1).SetName("Gold").SetPrice(10).Save(ctx)
	require.NoError(t, err)
	template, err := coupons.CreateTemplate(ctx, 42, service.CouponTemplateInput{
		Name: "Ten off", Description: "Plan coupon", Scope: service.CouponScopeSubscription, PlanIDs: []int64{plan.ID},
		DiscountType: service.CouponDiscountFixedAmount, DiscountValue: 10, MaxPerUser: 2,
	})
	require.NoError(t, err)
	issue := func(note string, users ...int64) {
		_, _, err := coupons.IssueCoupons(ctx, template.ID, 42, service.CouponIssueInput{
			TargetType: service.CouponTargetSpecificUsers, UserIDs: users, GrantNote: note, Remark: "private internal note",
		})
		require.NoError(t, err)
	}
	issue("Alice and Bob", alice.ID, bob.ID)
	issue("Alice only", alice.ID)
	aliceCoupons, err := coupons.ListUnnotifiedCoupons(ctx, alice.ID)
	require.NoError(t, err)
	require.Len(t, aliceCoupons, 2)
	bobCoupons, err := coupons.ListUnnotifiedCoupons(ctx, bob.ID)
	require.NoError(t, err)
	require.Len(t, bobCoupons, 1)
	applied, available := aliceCoupons[0], aliceCoupons[1]
	order := testutil.CreateCouponTestOrder(t, db, alice, "coupon-order")
	testutil.SeedConsumedOrderCoupon(t, db, order, applied.ID, template.ID)
	plainOrder := testutil.CreateCouponTestOrder(t, db, alice, "plain-order")

	cfg := service.NewPaymentConfigService(db, couponTestSettings{}, nil)
	payments := service.NewPaymentService(db, payment.NewRegistry(), nil, nil, nil, cfg, nil, nil, nil)
	payments.SetCouponService(coupons)
	regular, coupon := NewPaymentHandler(payments, cfg), NewPaymentCouponHandler(coupons)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		if userID, err := strconv.ParseInt(c.GetHeader("X-Test-User"), 10, 64); err == nil {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: userID})
		}
	})
	router.GET("/api/v1/payment/coupons/my", coupon.ListMyCoupons)
	router.GET("/api/v1/payment/coupons/unnotified", coupon.ListUnnotified)
	router.POST("/api/v1/payment/coupons/ack-notified", coupon.AckNotified)
	router.GET("/api/v1/payment/checkout-info", regular.GetCheckoutInfo)
	router.GET("/api/v1/payment/orders/my", regular.GetMyOrders)
	router.GET("/api/v1/payment/orders/:id", regular.GetOrder)
	request := func(method, path, jsonBody string, userID int64, expectedStatus int) string {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/api/v1/payment"+path, strings.NewReader(jsonBody))
		if userID > 0 {
			req.Header.Set("X-Test-User", strconv.FormatInt(userID, 10))
		}
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(w, req)
		require.Equal(t, expectedStatus, w.Code, w.Body.String())
		return w.Body.String()
	}
	for _, path := range []string{"/coupons/my", "/coupons/unnotified", "/orders/my"} {
		request(http.MethodGet, path, "", 0, http.StatusUnauthorized)
	}
	request(http.MethodPost, "/coupons/ack-notified", "{}", 0, http.StatusUnauthorized)
	request(http.MethodGet, "/coupons/my?status=bogus", "", alice.ID, http.StatusBadRequest)
	request(http.MethodPost, "/coupons/ack-notified", `{"coupon_ids":[]}`, alice.ID, http.StatusBadRequest)
	request(http.MethodPost, "/coupons/ack-notified", `{"coupon_ids":[0]}`, alice.ID, http.StatusBadRequest)
	tooMany := `{"coupon_ids":[` + strings.Repeat("1,", 100) + "1]}"
	request(http.MethodPost, "/coupons/ack-notified", tooMany, alice.ID, http.StatusBadRequest)

	used := request(http.MethodGet, "/coupons/my?status=used&page_size=1", "", alice.ID, http.StatusOK)
	for _, field := range []string{`"total":1`, `"description":"Plan coupon"`, `"plan_names":["Gold"]`,
		`"grant_note":"Alice only"`, `"used_out_trade_no":"coupon-order"`, `"used_discount_amount":10`} {
		require.Contains(t, used, field)
	}
	require.NotContains(t, used, "private internal note")
	require.NotContains(t, used, "created_by")
	unnotified := request(http.MethodGet, "/coupons/unnotified", "", alice.ID, http.StatusOK)
	require.Contains(t, unnotified, `"grant_note":"Alice and Bob"`)
	require.NotContains(t, unnotified, "Alice only")
	ackBody, err := json.Marshal(map[string][]int64{"coupon_ids": {available.ID, available.ID, bobCoupons[0].ID}})
	require.NoError(t, err)
	require.Contains(t, request(http.MethodPost, "/coupons/ack-notified", string(ackBody), alice.ID, http.StatusOK), `"acknowledged":1`)
	require.Contains(t, request(http.MethodPost, "/coupons/ack-notified", string(ackBody), alice.ID, http.StatusOK), `"acknowledged":0`)
	require.Contains(t, request(http.MethodGet, "/coupons/unnotified", "", alice.ID, http.StatusOK), `"data":[]`)
	require.Contains(t, request(http.MethodGet, "/coupons/unnotified", "", bob.ID, http.StatusOK), `"grant_note":"Alice and Bob"`)
	require.Contains(t, request(http.MethodGet, "/checkout-info", "", alice.ID, http.StatusOK), `"available_coupons":[{"id":`+strconv.FormatInt(available.ID, 10))
	require.Contains(t, request(http.MethodGet, "/checkout-info", "", 0, http.StatusOK), `"available_coupons":[]`)

	list := request(http.MethodGet, "/orders/my", "", alice.ID, http.StatusOK)
	require.Equal(t, 1, strings.Count(list, `"coupon":`))
	require.Contains(t, list, `"user_coupon_id":`+strconv.FormatInt(applied.ID, 10))
	detail := request(http.MethodGet, "/orders/"+strconv.FormatInt(order.ID, 10), "", alice.ID, http.StatusOK)
	require.Contains(t, detail, `"coupon_name":"Ten off"`)
	require.Contains(t, detail, `"grant_note":"Alice only"`)
	require.Contains(t, detail, `"status":"consumed"`)
	require.NotContains(t, request(http.MethodGet, "/orders/"+strconv.FormatInt(plainOrder.ID, 10), "", alice.ID, http.StatusOK), `"coupon":`)
	require.NotContains(t, request(http.MethodGet, "/orders/"+strconv.FormatInt(order.ID, 10), "", bob.ID, http.StatusForbidden), "Alice only")
}
