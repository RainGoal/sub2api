//go:build unit

package service

import (
	"context"
	"strconv"
	"testing"

	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

func TestBuildPaymentOrderProviderSnapshot_ExcludesSensitiveConfig(t *testing.T) {
	t.Parallel()

	sel := &payment.InstanceSelection{
		InstanceID:     "12",
		ProviderKey:    payment.TypeWxpay,
		SupportedTypes: "wxpay,wxpay_direct",
		PaymentMode:    "popup",
		Config: map[string]string{
			"privateKey": "secret",
			"apiV3Key":   "secret-v3",
			"appId":      "wx-app-id",
		},
	}

	snapshot := buildPaymentOrderProviderSnapshot(sel, CreateOrderRequest{})
	require.Equal(t, map[string]any{
		"schema_version":       2,
		"provider_instance_id": "12",
		"provider_key":         payment.TypeWxpay,
		"payment_mode":         "popup",
		"merchant_app_id":      "wx-app-id",
		"currency":             "CNY",
	}, snapshot)
	require.NotContains(t, snapshot, "config")
	require.NotContains(t, snapshot, "privateKey")
	require.NotContains(t, snapshot, "apiV3Key")
	require.NotContains(t, snapshot, "supported_types")
	require.NotContains(t, snapshot, "instance_name")
	require.NotContains(t, snapshot, "merchant_id")
}

func TestCreateOrderInTx_WritesProviderSnapshot(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)

	user, err := client.User.Create().
		SetEmail("snapshot@example.com").
		SetPasswordHash("hash").
		SetUsername("snapshot-user").
		Save(ctx)
	require.NoError(t, err)

	instance, err := client.PaymentProviderInstance.Create().
		SetProviderKey(payment.TypeAlipay).
		SetName("Primary Alipay").
		SetConfig(`{"secretKey":"do-not-copy"}`).
		SetSupportedTypes("alipay,alipay_direct").
		SetPaymentMode("redirect").
		SetEnabled(true).
		Save(ctx)
	require.NoError(t, err)

	svc := &PaymentService{entClient: client}
	order, err := svc.createOrderInTx(
		ctx,
		CreateOrderRequest{
			UserID:      user.ID,
			PaymentType: payment.TypeAlipay,
			OrderType:   payment.OrderTypeBalance,
			ClientIP:    "127.0.0.1",
			SrcHost:     "app.example.com",
		},
		&User{
			ID:       user.ID,
			Email:    user.Email,
			Username: user.Username,
		},
		nil,
		&PaymentConfig{
			MaxPendingOrders: 3,
			OrderTimeoutMin:  30,
		},
		88,
		88,
		0,
		88,
		0,
		&payment.InstanceSelection{
			InstanceID:     strconv.FormatInt(instance.ID, 10),
			ProviderKey:    payment.TypeAlipay,
			SupportedTypes: "alipay,alipay_direct",
			PaymentMode:    "redirect",
			Config: map[string]string{
				"secretKey": "do-not-copy",
			},
		},
		nil,
	)
	require.NoError(t, err)
	require.Equal(t, strconv.FormatInt(instance.ID, 10), valueOrEmpty(order.ProviderInstanceID))
	require.Equal(t, payment.TypeAlipay, valueOrEmpty(order.ProviderKey))
	require.Equal(t, float64(2), order.ProviderSnapshot["schema_version"])
	require.Equal(t, strconv.FormatInt(instance.ID, 10), order.ProviderSnapshot["provider_instance_id"])
	require.Equal(t, payment.TypeAlipay, order.ProviderSnapshot["provider_key"])
	require.Equal(t, "redirect", order.ProviderSnapshot["payment_mode"])
	require.NotContains(t, order.ProviderSnapshot, "config")
	require.NotContains(t, order.ProviderSnapshot, "secretKey")
	require.NotContains(t, order.ProviderSnapshot, "supported_types")
	require.NotContains(t, order.ProviderSnapshot, "instance_name")
}

func TestCreateOrderInTxInvoiceSnapshotCommitsWithOrder(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)
	createdUser, err := client.User.Create().SetEmail("invoice-snapshot@example.com").
		SetUsername("invoice-snapshot").SetPasswordHash("hash").Save(ctx)
	require.NoError(t, err)
	user := &User{ID: createdUser.ID, Email: createdUser.Email, Username: createdUser.Username}
	req := CreateOrderRequest{UserID: user.ID, OrderType: payment.OrderTypeBalance, PaymentType: payment.TypeAlipay, InvoiceType: InvoiceTypeNormal}
	quote := &invoiceOrderQuote{InvoiceType: req.InvoiceType, TaxRate: 6, MatchBaseCNY: 500, TaxDeductUSD: 30}
	svc := &PaymentService{entClient: client}
	cfg := &PaymentConfig{MaxPendingOrders: 3, OrderTimeoutMin: 30}
	selected := &payment.InstanceSelection{InstanceID: "1", ProviderKey: payment.TypeEasyPay}
	_, err = svc.createOrderInTx(ctx, req, user, nil, cfg, 470, 500, 1, 505, 0, selected, quote)
	require.ErrorContains(t, err, "insert payment order invoice snapshot")
	count, err := client.PaymentOrder.Query().Where(paymentorder.UserIDEQ(user.ID)).Count(ctx)
	require.NoError(t, err)
	require.Zero(t, count, "snapshot insertion failure must roll back the payment order")

	_, err = client.ExecContext(ctx, `CREATE TABLE payment_order_invoices (
		order_id BIGINT PRIMARY KEY, user_id BIGINT, order_type TEXT, invoice_type TEXT, tax_rate NUMERIC,
		match_base_cny NUMERIC, tax_deduct_usd NUMERIC, tax_surcharge_cny NUMERIC,
		invoice_amount_cny NUMERIC, bonus_keep_percent NUMERIC)`)
	require.NoError(t, err)
	order, err := svc.createOrderInTx(ctx, req, user, nil, cfg, 470, 500, 1, 505, 0, selected, quote)
	require.NoError(t, err)
	rows, err := client.QueryContext(ctx, `SELECT invoice_type, tax_rate, match_base_cny, tax_deduct_usd, invoice_amount_cny
		FROM payment_order_invoices WHERE order_id = $1`, order.ID)
	require.NoError(t, err)
	t.Cleanup(func() { _ = rows.Close() })
	require.True(t, rows.Next())
	var invoiceType string
	var taxRate, base, deducted, faceValue float64
	require.NoError(t, rows.Scan(&invoiceType, &taxRate, &base, &deducted, &faceValue))
	require.Equal(t, InvoiceTypeNormal, invoiceType)
	require.Equal(t, []float64{6, 500, 30, 505}, []float64{taxRate, base, deducted, faceValue})
}

func TestBuildPaymentOrderProviderSnapshot_UsesWxpayJSAPIAppIDForOpenIDOrders(t *testing.T) {
	t.Parallel()

	snapshot := buildPaymentOrderProviderSnapshot(&payment.InstanceSelection{
		InstanceID:  "88",
		ProviderKey: payment.TypeWxpay,
		Config: map[string]string{
			"appId":   "wx-open-app",
			"mpAppId": "wx-mp-app",
			"mchId":   "mch-88",
		},
		PaymentMode: "jsapi",
	}, CreateOrderRequest{OpenID: "openid-123"})

	require.Equal(t, "wx-mp-app", snapshot["merchant_app_id"])
	require.Equal(t, "mch-88", snapshot["merchant_id"])
	require.Equal(t, "CNY", snapshot["currency"])
}

func TestBuildPaymentOrderProviderSnapshot_IncludesAlipayMerchantIdentity(t *testing.T) {
	t.Parallel()

	snapshot := buildPaymentOrderProviderSnapshot(&payment.InstanceSelection{
		InstanceID:  "21",
		ProviderKey: payment.TypeAlipay,
		Config: map[string]string{
			"appId":      "alipay-app-21",
			"privateKey": "secret",
		},
		PaymentMode: "redirect",
	}, CreateOrderRequest{})

	require.Equal(t, "alipay-app-21", snapshot["merchant_app_id"])
	require.NotContains(t, snapshot, "privateKey")
}

func TestBuildPaymentOrderProviderSnapshot_IncludesEasyPayMerchantIdentity(t *testing.T) {
	t.Parallel()

	snapshot := buildPaymentOrderProviderSnapshot(&payment.InstanceSelection{
		InstanceID:  "66",
		ProviderKey: payment.TypeEasyPay,
		Config: map[string]string{
			"pid":  "easypay-merchant-66",
			"pkey": "secret",
		},
		PaymentMode: "popup",
	}, CreateOrderRequest{PaymentType: payment.TypeAlipay})

	require.Equal(t, "easypay-merchant-66", snapshot["merchant_id"])
	require.NotContains(t, snapshot, "pkey")
}

func TestBuildPaymentOrderProviderSnapshot_IncludesProviderCurrency(t *testing.T) {
	t.Parallel()

	stripeSnapshot := buildPaymentOrderProviderSnapshot(&payment.InstanceSelection{
		InstanceID:  "77",
		ProviderKey: payment.TypeStripe,
		Config: map[string]string{
			"currency": "hkd",
		},
	}, CreateOrderRequest{})
	require.Equal(t, "HKD", stripeSnapshot["currency"])

	airwallexSnapshot := buildPaymentOrderProviderSnapshot(&payment.InstanceSelection{
		InstanceID:  "78",
		ProviderKey: payment.TypeAirwallex,
		Config: map[string]string{
			"currency":  "usd",
			"accountId": "acct-78",
		},
	}, CreateOrderRequest{})
	require.Equal(t, "USD", airwallexSnapshot["currency"])
	require.Equal(t, "acct-78", airwallexSnapshot["merchant_id"])
}

func TestCreateSubscriptionOrderSnapshotsPaymentFXRateToUSD(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)

	user, err := client.User.Create().
		SetEmail("subscription-fx-snapshot@example.com").
		SetPasswordHash("hash").
		SetUsername("subscription-fx-snapshot-user").
		Save(ctx)
	require.NoError(t, err)

	instance, err := client.PaymentProviderInstance.Create().
		SetProviderKey(payment.TypeAlipay).
		SetName("CNY Alipay").
		SetConfig(`{"secretKey":"do-not-copy"}`).
		SetSupportedTypes("alipay").
		SetPaymentMode("redirect").
		SetEnabled(true).
		Save(ctx)
	require.NoError(t, err)

	svc := &PaymentService{entClient: client}
	order, err := svc.createOrderInTx(
		ctx,
		CreateOrderRequest{UserID: user.ID, PaymentType: payment.TypeAlipay, OrderType: payment.OrderTypeSubscription},
		&User{ID: user.ID, Email: user.Email, Username: user.Username},
		nil,
		&PaymentConfig{MaxPendingOrders: 3, OrderTimeoutMin: 30, SubscriptionUSDToCNYRate: 7.2},
		100, 100, 0, 720, 0,
		&payment.InstanceSelection{
			InstanceID:  strconv.FormatInt(instance.ID, 10),
			ProviderKey: payment.TypeAlipay,
			Config:      map[string]string{},
		},
		nil,
	)
	require.NoError(t, err)
	require.Equal(t, "CNY", order.ProviderSnapshot["currency"])
	require.InDelta(t, 1.0/7.2, order.ProviderSnapshot["payment_fx_rate_to_usd"], 1e-12)
}

func TestPaymentFXRateToUSDOnlyUsesKnownRates(t *testing.T) {
	usd := paymentFXRateToUSD("USD", 0)
	require.NotNil(t, usd)
	require.Equal(t, 1.0, *usd)

	cny := paymentFXRateToUSD("CNY", 7.2)
	require.NotNil(t, cny)
	require.InDelta(t, 1.0/7.2, *cny, 1e-12)
	require.Nil(t, paymentFXRateToUSD("CNY", 0))
	require.Nil(t, paymentFXRateToUSD("EUR", 7.2))
}

func valueOrEmpty(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}
