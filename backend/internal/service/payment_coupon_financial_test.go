//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

func TestCouponSubscriptionFulfillmentRecordsDiscountedRevenue(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)
	installSQLiteCouponTables(t, client, true)
	ensurePaymentAuditOrderActionUniqueIndex(t, ctx, client)
	coupons := NewPaymentCouponService(client)
	user := couponFixtureUser(t, coupons, "subscription-coupon@example.com", "active")
	plan, err := client.SubscriptionPlan.Create().SetGroupID(7).SetName("Gold").SetPrice(20).SetValidityDays(30).Save(ctx)
	require.NoError(t, err)
	tpl, err := coupons.CreateTemplate(ctx, 1, CouponTemplateInput{Name: "Gold voucher", Scope: CouponScopeSubscription,
		PlanIDs: []int64{plan.ID}, DiscountType: CouponDiscountPercent, DiscountValue: 25})
	require.NoError(t, err)
	coupon := couponFixtureGrant(t, coupons, tpl.ID, user.ID)
	require.Equal(t, []string{"Gold"}, coupon.PlanNames)
	cfg := &PaymentConfig{SubscriptionUSDToCNYRate: 7}
	req := CreateOrderRequest{UserID: user.ID, OrderType: payment.OrderTypeSubscription, PlanID: plan.ID}
	quote, err := quotePaymentCoupon(req, plan, cfg, PaymentInvoiceConfig{}, "CNY", coupon)
	require.NoError(t, err)

	inviter := int64(9)
	affiliateRepo := &paymentFulfillmentAffiliateRepoStub{
		inviteeSummary: &AffiliateSummary{UserID: user.ID, InviterID: &inviter, CreatedAt: time.Now().AddDate(0, 0, -1)},
		inviterSummary: &AffiliateSummary{UserID: inviter, CreatedAt: time.Now().AddDate(0, 0, -2)},
	}
	settings := NewSettingService(&paymentFulfillmentSettingRepoStub{values: map[string]string{
		SettingKeyAffiliateEnabled: "true", SettingKeyAffiliateRebateRate: "15", SettingKeyAffiliateRebateFreezeHours: "0",
	}}, nil)
	groupRepo := &subscriptionGroupRepoStub{group: &Group{ID: plan.GroupID, Status: payment.EntityStatusActive, SubscriptionType: SubscriptionTypeSubscription}}
	svc := &PaymentService{entClient: client, couponService: coupons, groupRepo: groupRepo,
		subscriptionSvc:  NewSubscriptionService(groupRepo, newSubscriptionUserSubRepoStub(), nil, nil, nil),
		affiliateService: NewAffiliateService(affiliateRepo, settings, nil, nil),
	}
	order, err := svc.createOrderInTx(ctx, req, &User{ID: user.ID, Email: user.Email}, plan, cfg, quote.orderAmount,
		quote.limitAmount, 0, quote.payAmount, 0, &payment.InstanceSelection{ProviderKey: payment.TypeAlipay, InstanceID: "1"}, nil, quote)
	require.NoError(t, err)
	require.EqualValues(t, 30, *order.SubscriptionDays)
	require.NoError(t, svc.toPaid(ctx, order, "paid", quote.payAmount, payment.TypeAlipay))
	amount, err := couponOne(ctx, client, func(row couponScanner) ([2]float64, error) {
		var value [2]float64
		err := row.Scan(&value[0], &value[1])
		return value, err
	}, `SELECT order_amount,paid_amount FROM subscription_revenue_events WHERE order_id=$1`, order.ID)
	require.NoError(t, err)
	require.Equal(t, [2]float64{15, 105}, amount)
	require.Len(t, affiliateRepo.accrueCalls, 1)
	require.Equal(t, 2.25, affiliateRepo.accrueCalls[0].amount)
	snapshot, err := coupons.GetOrderCoupon(ctx, order.ID)
	require.NoError(t, err)
	require.Equal(t, couponOrderConsumed, snapshot.Status)
}

func TestCouponPendingRefundRestoresExplicitlyReturnedCoupon(t *testing.T) {
	ctx := context.Background()
	coupons := newCouponTestService(t)
	client := coupons.client
	order := createCompletedRefundableOrderForTest(t, ctx, client, "coupon-refund-pending")
	coupon := couponFixtureGrant(t, coupons, couponFixtureTemplate(t, coupons).ID, order.UserID)
	quote, err := quotePaymentCoupon(CreateOrderRequest{Amount: 100, OrderType: payment.OrderTypeBalance},
		nil, &PaymentConfig{}, PaymentInvoiceConfig{}, "CNY", coupon)
	require.NoError(t, err)
	require.NoError(t, coupons.inTx(ctx, func(tx *dbent.Tx) error {
		if err := lockCouponInTx(ctx, tx, order, quote); err != nil {
			return err
		}
		return consumeCouponForOrder(ctx, tx.Client(), order.ID)
	}))
	prov := &pendingRefundProviderTestDouble{queryStatus: payment.ProviderStatusSuccess}
	restore := replacePaymentProviderFactoryForTest(t, prov)
	defer restore()
	svc := &PaymentService{entClient: client, couponService: coupons, loadBalancer: &captureLoadBalancer{}}
	plan, early, err := svc.PrepareRefund(ctx, order.ID, 0, "coupon refund", false, false)
	require.NoError(t, err)
	require.Nil(t, early)
	plan.ReturnCoupon = true
	result, err := svc.ExecuteRefund(ctx, plan)
	require.NoError(t, err)
	require.False(t, result.Success)
	result, err = svc.QueryAndFinalizeRefund(ctx, order.ID)
	require.NoError(t, err)
	require.True(t, result.Success)
	snapshot, err := coupons.GetOrderCoupon(ctx, order.ID)
	require.NoError(t, err)
	require.Equal(t, couponOrderRefundedReturned, snapshot.Status)
}
