package service

import (
	"context"
	"encoding/json"
	"net/url"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

func TestCouponQuoteFinancialAmounts(t *testing.T) {
	cfg := &PaymentConfig{
		BalanceRechargeMultiplier: 2, SubscriptionUSDToCNYRate: 7,
		RechargeBonusTiers: []RechargeBonusTier{{MinAmount: 100, BonusPercent: 20}},
	}
	invoiceCfg := PaymentInvoiceConfig{
		Enabled: true, NormalEnabled: true, SpecialEnabled: true, BonusKeepPercent: 50,
		NormalTaxTiers:  []InvoiceTaxTier{{MinAmount: 50, TaxRatePercent: 5}, {MinAmount: 100, TaxRatePercent: 10}},
		SpecialTaxTiers: []InvoiceTaxTier{{MinAmount: 100, TaxRatePercent: 13}},
	}
	invoiceAllowed := true
	capAmount := 15.0
	plan := &dbent.SubscriptionPlan{ID: 7, Price: 20}
	for _, tc := range []struct {
		name, discountType, invoiceType, orderType                                      string
		value                                                                           float64
		stack                                                                           bool
		cap                                                                             *float64
		plan                                                                            *dbent.SubscriptionPlan
		wantOriginal, wantDiscount, wantAmount, wantPay, wantBonus, wantTax, wantRebate float64
	}{
		{"balance percent capped", "percent", "", "balance", 20, false, &capAmount, nil, 100, 15, 200, 85, 30, 0, 170},
		{"balance fixed with bonus", "fixed_amount", "", "balance", 20, true, nil, nil, 100, 20, 240, 80, 80, 0, 160},
		{"balance invoice with bonus", "fixed_amount", "normal", "balance", 20, true, nil, nil, 100, 20, 212, 80, 60, 8, 152},
		{"balance invoice without bonus", "fixed_amount", "normal", "balance", 20, false, nil, nil, 100, 20, 192, 80, 40, 8, 152},
		{"subscription discount after FX", "percent", "", "subscription", 25, false, nil, plan, 140, 35, 15, 105, 0, 0, 15},
		{"subscription normal invoice lower tier", "fixed_amount", "normal", "subscription", 50, false, nil, plan, 140, 50, 12.86, 94.5, 0, 4.5, 12.86},
		{"subscription VAT invoice", "fixed_amount", "special", "subscription", 30, false, nil, plan, 140, 30, 15.71, 124.3, 0, 14.3, 15.71},
		{"coupon keeps one cent", "fixed_amount", "", "balance", 200, false, nil, nil, 100, 99.99, 200, .01, 199.98, 0, .02},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := UserCoupon{Template: CouponTemplate{CouponTemplateInput: CouponTemplateInput{
				Scope: CouponScopeAll, Currency: "CNY", DiscountType: tc.discountType, DiscountValue: tc.value, MaxDiscountAmount: tc.cap,
				StackWithRechargeBonus: tc.stack, StackWithInvoice: &invoiceAllowed,
			}}}
			req := CreateOrderRequest{Amount: 100, PlanID: 7, OrderType: tc.orderType, InvoiceType: tc.invoiceType}
			quote, err := quotePaymentCoupon(req, tc.plan, cfg, invoiceCfg, "CNY", c)
			require.NoError(t, err)
			require.Equal(t, tc.wantOriginal, quote.applied.OriginalPayBase)
			require.Equal(t, tc.wantDiscount, quote.applied.DiscountAmount)
			require.Equal(t, tc.wantAmount, quote.orderAmount)
			require.Equal(t, tc.wantPay, quote.payAmount)
			require.Equal(t, tc.wantBonus, quote.bonusAmount)
			require.Equal(t, tc.wantRebate, paymentOrderAmountWithoutBonus(&dbent.PaymentOrder{OrderType: tc.orderType, Amount: quote.orderAmount, BonusAmount: quote.bonusAmount}))
			require.Equal(t, tc.wantPay, calculateGatewayRefundAmount(quote.orderAmount, quote.payAmount, quote.orderAmount, "CNY"))
			if tc.invoiceType != "" {
				require.Equal(t, tc.wantTax, quote.invoice.TaxDeductUSD+quote.invoice.TaxSurchargeCNY)
				require.InDelta(t, tc.wantOriginal-tc.wantDiscount, quote.invoice.MatchBaseCNY, 1e-9)
			}
			if tc.name == "balance fixed with bonus" {
				payload, err := json.Marshal(quote.applied.Summary())
				require.NoError(t, err)
				require.Contains(t, string(payload), `"credit_bonus_usd":40`)
			}
		})
	}

	cfg.RechargeBonusMode = RechargeBonusModeDiscount
	quote, err := quotePaymentCoupon(CreateOrderRequest{Amount: 100, OrderType: payment.OrderTypeBalance}, nil, cfg, invoiceCfg, "CNY", UserCoupon{
		Template: CouponTemplate{CouponTemplateInput: CouponTemplateInput{
			Scope: CouponScopeAll, Currency: "CNY", DiscountType: CouponDiscountPercent, DiscountValue: 25, StackWithRechargeBonus: true,
		}},
	})
	require.NoError(t, err)
	require.EqualValues(t, 80, quote.applied.OriginalPayBase)
	require.EqualValues(t, 60, quote.payAmount)
	require.EqualValues(t, 200, quote.orderAmount)
	require.EqualValues(t, 80, quote.bonusAmount)
}

func TestCouponQuoteErrorsAndSorting(t *testing.T) {
	cfg := &PaymentConfig{BalanceRechargeMultiplier: 1}
	allowInvoice := true
	denyInvoice := false
	invoice := PaymentInvoiceConfig{
		Enabled: true, SpecialEnabled: true, SpecialTaxTiers: []InvoiceTaxTier{{MinAmount: 95, TaxRatePercent: 13}},
	}
	base := CouponTemplateInput{Currency: "CNY", Scope: CouponScopeAll, DiscountType: CouponDiscountPercent, DiscountValue: 10, StackWithInvoice: &allowInvoice}
	baseReq := CreateOrderRequest{OrderType: payment.OrderTypeBalance, Amount: 100}
	for _, tc := range []struct {
		name   string
		change func(*CouponTemplateInput, *CreateOrderRequest)
		want   error
	}{
		{"scope", func(c *CouponTemplateInput, r *CreateOrderRequest) { c.Scope = CouponScopeSubscription }, ErrCouponNotApplicable},
		{"currency", func(c *CouponTemplateInput, r *CreateOrderRequest) { c.Currency = "USD" }, ErrCouponCurrencyMismatch},
		{"minimum", func(c *CouponTemplateInput, r *CreateOrderRequest) { c.MinOrderAmount = 101 }, ErrCouponMinAmountNotMet},
		{"invoice rule", func(c *CouponTemplateInput, r *CreateOrderRequest) {
			c.StackWithInvoice = &denyInvoice
			r.InvoiceType = InvoiceTypeSpecial
		}, ErrCouponInvoiceIncompatible},
		{"invoice tier", func(c *CouponTemplateInput, r *CreateOrderRequest) { r.InvoiceType = InvoiceTypeSpecial }, ErrCouponInvoiceIncompatible},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rules, req := base, baseReq
			tc.change(&rules, &req)
			_, err := quotePaymentCoupon(req, nil, cfg, invoice, "CNY", UserCoupon{Template: CouponTemplate{CouponTemplateInput: rules}})
			require.ErrorIs(t, err, tc.want)
			if tc.want == ErrCouponMinAmountNotMet {
				var appErr *infraerrors.ApplicationError
				require.ErrorAs(t, err, &appErr)
				require.Equal(t, "101.00", appErr.Metadata["min_amount"])
			}
		})
	}
	first := time.Now()
	later := first.Add(time.Hour)
	quote := func(id int64, discount float64, expires *time.Time) *paymentCouponQuote {
		return &paymentCouponQuote{applied: AppliedOrderCoupon{UserCouponID: id, DiscountAmount: discount}, expiresAt: expires}
	}
	items := []*paymentCouponQuote{quote(1, 10, nil), quote(2, 11, nil), quote(3, 10, &later), quote(4, 10, &first), quote(5, 10, &first)}
	sortCouponQuotes(items)
	got := make([]int64, 0, len(items))
	for _, item := range items {
		got = append(got, item.applied.UserCouponID)
	}
	require.Equal(t, []int64{2, 4, 5, 3, 1}, got)
}

func TestCouponAutoSkipsChannelMinimumAndManualFails(t *testing.T) {
	ctx := context.Background()
	coupons := newCouponTestService(t)
	u := couponFixtureUser(t, coupons, "min@example.com", "active")
	rules := CouponTemplateInput{Name: "first", Scope: CouponScopeAll, DiscountType: CouponDiscountFixedAmount, DiscountValue: 60}
	first, err := coupons.CreateTemplate(ctx, 1, rules)
	require.NoError(t, err)
	big := couponFixtureGrant(t, coupons, first.ID, u.ID)
	rules.Name, rules.DiscountValue = "second", 20
	second, err := coupons.CreateTemplate(ctx, 1, rules)
	require.NoError(t, err)
	_, _, err = coupons.IssueCoupons(ctx, second.ID, 1, CouponIssueInput{TargetType: CouponTargetSpecificUsers, UserIDs: []int64{u.ID}})
	require.NoError(t, err)
	service := &PaymentService{couponService: coupons, loadBalancer: couponLimitTestLoadBalancer{}}
	req := CreateOrderRequest{UserID: u.ID, Amount: 100, OrderType: payment.OrderTypeBalance, PaymentType: payment.TypeAlipay, CouponMode: CouponModeAuto}
	q, _, err := service.selectOrderCoupon(ctx, req, nil, &PaymentConfig{}, PaymentInvoiceConfig{}, "CNY", 100)
	require.NoError(t, err)
	require.EqualValues(t, 20, q.applied.DiscountAmount)
	req.CouponMode, req.UserCouponID = CouponModeManual, big.ID
	q, _, err = service.selectOrderCoupon(ctx, req, nil, &PaymentConfig{}, PaymentInvoiceConfig{}, "CNY", 100)
	require.ErrorIs(t, err, ErrCouponPayAmountBelowChannelMin)
	require.Nil(t, q)
	req.UserID++
	_, _, err = service.selectOrderCoupon(ctx, req, nil, &PaymentConfig{}, PaymentInvoiceConfig{}, "CNY", 100)
	require.ErrorIs(t, err, ErrCouponUnavailable)
}

func TestCouponDoesNotIncreaseCheckoutPayment(t *testing.T) {
	ctx := context.Background()
	coupons := newCouponTestService(t)
	u := couponFixtureUser(t, coupons, "cheaper@example.com", "active")
	coupon := couponFixtureGrant(t, coupons, couponFixtureTemplate(t, coupons).ID, u.ID)
	svc := &PaymentService{couponService: coupons, loadBalancer: couponLimitTestLoadBalancer{}}
	cfg := &PaymentConfig{RechargeBonusMode: RechargeBonusModeDiscount,
		RechargeBonusTiers: []RechargeBonusTier{{MinAmount: 100, BonusPercent: 20}}}
	req := CreateOrderRequest{UserID: u.ID, Amount: 100, OrderType: payment.OrderTypeBalance,
		PaymentType: payment.TypeAlipay, CouponMode: CouponModeAuto}
	original := quoteRechargeBonus(cfg, req.Amount, "CNY").PayBase
	q, _, err := svc.selectOrderCoupon(ctx, req, nil, cfg, PaymentInvoiceConfig{}, "CNY", original)
	require.NoError(t, err)
	require.Nil(t, q)
	req.CouponMode, req.UserCouponID = CouponModeManual, coupon.ID
	_, _, err = svc.selectOrderCoupon(ctx, req, nil, cfg, PaymentInvoiceConfig{}, "CNY", original)
	require.ErrorIs(t, err, ErrCouponNotApplicable)
}

type couponLimitTestLoadBalancer struct {
	payment.LoadBalancer
}

func (couponLimitTestLoadBalancer) SelectInstance(ctx context.Context, _ string, _ payment.PaymentType, _ payment.Strategy, amount float64) (*payment.InstanceSelection, error) {
	if payment.HasStrictInstanceLimits(ctx) && amount < 50 {
		return nil, payment.ErrAmountBelowInstanceMinimum
	}
	return &payment.InstanceSelection{ProviderKey: payment.TypeAlipay}, nil
}

func TestCouponWeChatOAuthParameters(t *testing.T) {
	raw, err := buildWeChatPaymentOAuthStartURL(CreateOrderRequest{
		Amount: 100, PaymentType: payment.TypeWxpay, OrderType: payment.OrderTypeBalance,
		CouponMode: CouponModeManual, UserCouponID: 12,
	}, "snsapi_base")
	require.NoError(t, err)
	u, err := url.Parse(raw)
	require.NoError(t, err)
	require.Equal(t, "manual", u.Query().Get("coupon_mode"))
	require.Equal(t, "12", u.Query().Get("user_coupon_id"))
}
