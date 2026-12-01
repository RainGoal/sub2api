package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"sync"
	"testing"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

type invoiceSettingRepoStub struct{ paymentConfigSettingRepoStub }

func (s *invoiceSettingRepoStub) Set(ctx context.Context, key, value string) error {
	return s.SetMultiple(ctx, map[string]string{key: value})
}

type invoiceEncryptorStub struct{}

func (invoiceEncryptorStub) Encrypt(value string) (string, error) {
	return base64.StdEncoding.EncodeToString([]byte(value)), nil
}

func (invoiceEncryptorStub) Decrypt(value string) (string, error) {
	plain, err := base64.StdEncoding.DecodeString(value)
	return string(plain), err
}

type invoiceConfigCASStub struct {
	SettingRepository
	mu    sync.Mutex
	value *string
}

func (s *invoiceConfigCASStub) GetValue(context.Context, string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.value == nil {
		return "", ErrSettingNotFound
	}
	return *s.value, nil
}

func (s *invoiceConfigCASStub) CompareAndSwapPaymentInvoiceConfig(_ context.Context, expected *string, value string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if (expected == nil) != (s.value == nil) || (expected != nil && *expected != *s.value) {
		return false, nil
	}
	s.value = &value
	return true, nil
}

func testInvoiceConfig() PaymentInvoiceConfig {
	cfg := DefaultPaymentInvoiceConfig()
	cfg.Enabled, cfg.NormalEnabled, cfg.SpecialEnabled = true, true, true
	cfg.NormalTaxTiers = []InvoiceTaxTier{{MinAmount: 0, TaxRatePercent: 6}, {MinAmount: 1000, TaxRatePercent: 3}}
	cfg.SpecialTaxTiers = []InvoiceTaxTier{{MinAmount: 500, TaxRatePercent: 9}, {MinAmount: 2000, TaxRatePercent: 6}}
	return cfg
}

func TestInvoiceConfigDefaultsValidationAndEncryptedCredentials(t *testing.T) {
	ctx := context.Background()
	repo := &invoiceSettingRepoStub{}
	svc := NewPaymentInvoiceConfigService(repo, invoiceEncryptorStub{}, nil)
	got, err := svc.GetAdminConfig(ctx)
	require.NoError(t, err)
	require.Equal(t, DefaultPaymentInvoiceConfig(), got)

	input := testInvoiceConfig()
	input.NormalTaxTiers[0], input.NormalTaxTiers[1] = input.NormalTaxTiers[1], input.NormalTaxTiers[0]
	input.StorageSource = InvoiceStorageCustom
	input.AccessKeyID, input.SecretAccessKey = "test-storage-access-id", "test-storage-secret-key"
	input.ExclusiveChannels, input.FileRetentionDays = false, 0
	_, err = svc.UpdateBusinessConfig(ctx, input)
	require.NoError(t, err)
	got, err = svc.UpdateStorageConfig(ctx, input)
	require.NoError(t, err)
	require.Equal(t, 0.0, got.NormalTaxTiers[0].MinAmount)
	require.Equal(t, 500.0, got.SpecialTaxTiers[0].MinAmount)
	require.Empty(t, got.AccessKeyID)
	require.Empty(t, got.SecretAccessKey)
	require.True(t, got.AccessKeyIDConfigured)
	require.True(t, got.SecretAccessKeyConfigured)
	require.NotContains(t, repo.values[SettingKeyPaymentInvoiceConfig], input.AccessKeyID)
	require.NotContains(t, repo.values[SettingKeyPaymentInvoiceConfig], input.SecretAccessKey)
	_, err = svc.UpdateStorageConfig(ctx, got)
	require.NoError(t, err)
	runtime, err := svc.GetConfig(ctx)
	require.NoError(t, err)
	require.Equal(t, input.AccessKeyID, runtime.AccessKeyID)
	require.Equal(t, input.SecretAccessKey, runtime.SecretAccessKey)
	require.False(t, runtime.ExclusiveChannels)
	require.Zero(t, runtime.FileRetentionDays)
	resolved, err := svc.ResolveStorageConfig(ctx, got)
	require.NoError(t, err)
	require.Equal(t, input.AccessKeyID, resolved.AccessKeyID)
	require.Equal(t, input.SecretAccessKey, resolved.SecretAccessKey)

	for _, tc := range []struct {
		name string
		edit func(*PaymentInvoiceConfig)
	}{
		{"enabled without tiers", func(cfg *PaymentInvoiceConfig) { cfg.NormalTaxTiers = nil }},
		{"negative minimum", func(cfg *PaymentInvoiceConfig) { cfg.NormalTaxTiers[0].MinAmount = -1 }},
		{"fractional minimum", func(cfg *PaymentInvoiceConfig) { cfg.NormalTaxTiers[0].MinAmount = 0.123 }},
		{"duplicate minimum", func(cfg *PaymentInvoiceConfig) { cfg.NormalTaxTiers[1].MinAmount = 0 }},
		{"rate reaches 100", func(cfg *PaymentInvoiceConfig) { cfg.SpecialTaxTiers[0].TaxRatePercent = 100 }},
		{"rate too precise", func(cfg *PaymentInvoiceConfig) { cfg.SpecialTaxTiers[0].TaxRatePercent = 1.123 }},
		{"too many tiers", func(cfg *PaymentInvoiceConfig) { cfg.SpecialTaxTiers = make([]InvoiceTaxTier, 21) }},
		{"non-finite bonus retention", func(cfg *PaymentInvoiceConfig) { cfg.BonusKeepPercent = math.NaN() }},
		{"bonus retention exceeds 100", func(cfg *PaymentInvoiceConfig) { cfg.BonusKeepPercent = 101 }},
		{"application limit zero", func(cfg *PaymentInvoiceConfig) { cfg.MaxOrdersPerApplication = 0 }},
		{"application limit exceeds 200", func(cfg *PaymentInvoiceConfig) { cfg.MaxOrdersPerApplication = 201 }},
		{"invalid channel ID", func(cfg *PaymentInvoiceConfig) { cfg.ChannelInstanceIDs = []string{"0"} }},
		{"notice exceeds limit", func(cfg *PaymentInvoiceConfig) { cfg.NoticeMarkdown = strings.Repeat("字", 10001) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := testInvoiceConfig()
			tc.edit(&cfg)
			_, err := svc.UpdateBusinessConfig(ctx, cfg)
			require.Equal(t, "INVALID_INVOICE_CONFIG", infraerrors.Reason(err))
		})
	}
	for _, days := range []int{-1, 3651} {
		cfg := testInvoiceConfig()
		cfg.FileRetentionDays = days
		_, err := svc.UpdateStorageConfig(ctx, cfg)
		require.Equal(t, "INVALID_INVOICE_CONFIG", infraerrors.Reason(err))
	}
}

func TestInvoiceConfigSplitUpdatesMergeAndRetainInactiveCredentials(t *testing.T) {
	ctx := context.Background()
	repo := &invoiceConfigCASStub{}
	business := NewPaymentInvoiceConfigService(repo, invoiceEncryptorStub{}, nil)
	storage := NewPaymentInvoiceConfigService(repo, invoiceEncryptorStub{}, nil)
	cfgBusiness := testInvoiceConfig()
	cfgBusiness.NoticeMarkdown = "Invoice notice"
	cfgBusiness.StorageSource = "ignored by business update"
	cfgStorage := DefaultPaymentInvoiceConfig()
	cfgStorage.StorageSource = InvoiceStorageCustom
	cfgStorage.StorageEndpoint = "https://example.com"
	cfgStorage.AccessKeyID, cfgStorage.SecretAccessKey = "test-access", "test-secret"
	results := make(chan error, 2)
	go func() {
		_, err := business.UpdateBusinessConfig(ctx, cfgBusiness)
		results <- err
	}()
	go func() {
		_, err := storage.UpdateStorageConfig(ctx, cfgStorage)
		results <- err
	}()
	require.NoError(t, <-results)
	require.NoError(t, <-results)

	cfg, err := business.GetConfig(ctx)
	require.NoError(t, err)
	require.Equal(t, cfgBusiness.NoticeMarkdown, cfg.NoticeMarkdown)
	require.Equal(t, cfgStorage.StorageEndpoint, cfg.StorageEndpoint)
	require.Equal(t, cfgStorage.SecretAccessKey, cfg.SecretAccessKey)

	_, err = storage.UpdateStorageConfig(ctx, DefaultPaymentInvoiceConfig())
	require.NoError(t, err)
	active, err := business.GetConfig(ctx)
	require.NoError(t, err)
	require.Equal(t, InvoiceStorageReuseBackupS3, active.StorageSource)
	require.Empty(t, active.SecretAccessKey)
	custom, err := business.GetStorageConfigForSource(ctx, InvoiceStorageCustom)
	require.NoError(t, err)
	require.Equal(t, cfgStorage.AccessKeyID, custom.AccessKeyID)
	require.Equal(t, cfgStorage.SecretAccessKey, custom.SecretAccessKey)
}

func TestQuoteInvoiceOrderRecharge(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		invoiceType          string
		mode                 string
		amount, keep, fee    float64
		rate, paid, credited float64
		bonus, tax, referral float64
	}{
		{"normal without bonus", InvoiceTypeNormal, RechargeBonusModeBonus, 500, 0, 0, 6, 500, 470, 0, 30, 470},
		{"special exact minimum", InvoiceTypeSpecial, RechargeBonusModeBonus, 500, 0, 0, 9, 500, 455, 0, 45, 455},
		{"normal exact upper tier", InvoiceTypeNormal, RechargeBonusModeBonus, 1000, 0, 0, 3, 1000, 970, 0, 30, 970},
		{"normal before upper tier", InvoiceTypeNormal, RechargeBonusModeBonus, 999.99, 0, 0, 6, 999.99, 939.99, 0, 60, 939.99},
		{"full bonus", InvoiceTypeNormal, RechargeBonusModeBonus, 500, 100, 0, 6, 500, 495, 25, 30, 470},
		{"half bonus with gateway fee", InvoiceTypeNormal, RechargeBonusModeBonus, 500, 50, 1, 6, 505, 482.50, 12.50, 30, 470},
		{"full discount", InvoiceTypeNormal, RechargeBonusModeDiscount, 500, 100, 0, 6, 475, 471.50, 25, 28.50, 446.50},
		{"half discount with gateway fee", InvoiceTypeNormal, RechargeBonusModeDiscount, 500, 50, 1, 6, 492.38, 470.75, 12.50, 29.25, 458.25},
	} {
		t.Run(tc.name, func(t *testing.T) {
			paymentCfg := &PaymentConfig{
				BalanceRechargeMultiplier: 1, RechargeFeeRate: tc.fee, RechargeBonusMode: tc.mode,
				RechargeBonusTiers: []RechargeBonusTier{{MinAmount: 500, BonusPercent: 5}},
			}
			cfg := testInvoiceConfig()
			cfg.BonusKeepPercent = tc.keep
			quote, err := quoteInvoiceOrder(CreateOrderRequest{Amount: tc.amount, OrderType: payment.OrderTypeBalance, InvoiceType: tc.invoiceType}, nil, paymentCfg, cfg)
			require.NoError(t, err)
			require.Equal(t, tc.amount, quote.MatchBaseCNY)
			require.Equal(t, tc.rate, quote.TaxRate)
			require.Equal(t, tc.paid, quote.PayAmount)
			require.Equal(t, tc.credited, quote.OrderAmount)
			require.Equal(t, tc.bonus, quote.BonusAmount)
			require.Equal(t, tc.tax, quote.TaxDeductUSD)
			require.Equal(t, tc.referral, paymentOrderAmountWithoutBonus(&dbent.PaymentOrder{OrderType: payment.OrderTypeBalance, Amount: quote.OrderAmount, BonusAmount: quote.BonusAmount}))
		})
	}
}

func TestQuoteInvoiceOrderSubscriptionUsesConvertedPlanAmount(t *testing.T) {
	cfg := testInvoiceConfig()
	cfg.SpecialTaxTiers = []InvoiceTaxTier{{MinAmount: 200, TaxRatePercent: 9}}
	plan := &dbent.SubscriptionPlan{Price: 25}
	payCfg := &PaymentConfig{SubscriptionUSDToCNYRate: 8, RechargeFeeRate: 1}
	req := CreateOrderRequest{InvoiceType: InvoiceTypeSpecial, OrderType: payment.OrderTypeSubscription}
	quote, err := quoteInvoiceOrder(req, plan, payCfg, cfg)
	require.NoError(t, err)
	require.Equal(t, 200.0, quote.MatchBaseCNY)
	require.Equal(t, 18.0, quote.TaxSurchargeCNY)
	require.Equal(t, "220.18", quote.PayAmountString)
	require.Equal(t, 25.0, quote.OrderAmount)
	require.Equal(t, 25.0, quote.LimitAmount)

	plan.Price = 24.99
	_, err = quoteInvoiceOrder(req, plan, payCfg, cfg)
	require.Equal(t, "INVOICE_AMOUNT_BELOW_THRESHOLD", infraerrors.Reason(err))
	require.Equal(t, "200.00", infraerrors.FromError(err).Metadata["min_amount"])
	cfg.SpecialEnabled = false
	_, err = quoteInvoiceOrder(req, plan, payCfg, cfg)
	require.Equal(t, "INVOICE_DISABLED", infraerrors.Reason(err))
	req.InvoiceType = "unknown"
	_, err = quoteInvoiceOrder(req, plan, payCfg, cfg)
	require.Equal(t, "INVOICE_INVALID_TYPE", infraerrors.Reason(err))
}

func TestQuoteInvoiceTaxTierUsesRechargeEpsilon(t *testing.T) {
	cfg := testInvoiceConfig()
	cfg.NormalTaxTiers = []InvoiceTaxTier{{MinAmount: 100, TaxRatePercent: 6}}
	// This amount qualifies for the tier within rounding noise. The later
	// payment-precision validation still rejects excess decimal places.
	req := CreateOrderRequest{Amount: 100 - rechargeBonusAmountEpsilon/2, InvoiceType: InvoiceTypeNormal}
	_, err := quoteInvoiceOrder(req, nil, &PaymentConfig{}, cfg)
	require.Equal(t, "INVALID_AMOUNT", infraerrors.Reason(err))
	req.Amount = 100 - 2*rechargeBonusAmountEpsilon
	_, err = quoteInvoiceOrder(req, nil, &PaymentConfig{}, cfg)
	require.Equal(t, "INVOICE_AMOUNT_BELOW_THRESHOLD", infraerrors.Reason(err))
}

func TestInvoicePaymentRoutingAndCheckoutIsolation(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)
	newProvider := func(providerKey, name, details, methods, limits string) string {
		instance, err := client.PaymentProviderInstance.Create().SetName(name).SetProviderKey(providerKey).
			SetEnabled(true).SetConfig(details).SetSupportedTypes(methods).SetLimits(limits).Save(ctx)
		require.NoError(t, err)
		return strconv.FormatInt(instance.ID, 10)
	}
	ordinary := newProvider(payment.TypeAlipay, "ordinary", `{}`, "alipay", `{"alipay":{"singleMax":500}}`)
	invoiceLow := newProvider(payment.TypeEasyPay, "invoice low", `{"customMethods":"[{\"type\":\"checkout_coin\",\"upstreamType\":\"usdt.trc20\"},{\"type\":\"domestic\",\"upstreamType\":\"epay\"}]"}`, "alipay,wxpay,checkout_coin,domestic", `{"alipay":{"singleMax":50},"wxpay":{"singleMax":30}}`)
	invoiceHigh := newProvider(payment.TypeEasyPay, "invoice high", `{}`, "alipay", `{"alipay":{"singleMax":100}}`)
	usd := newProvider(payment.TypeStripe, "ineligible USD", `{"currency":"USD"}`, "stripe", "")
	repo := &invoiceSettingRepoStub{}
	configSvc := NewPaymentConfigService(client, repo, nil)
	invoiceSvc := NewPaymentInvoiceConfigService(repo, nil, client)
	configSvc.SetInvoiceConfigService(invoiceSvc)
	svc := NewPaymentService(client, nil, payment.NewDefaultLoadBalancer(client, nil), nil, nil, configSvc, nil, nil, nil)
	invoiceCfg := testInvoiceConfig()
	invoiceCfg.ChannelInstanceIDs = []string{invoiceLow, invoiceHigh, usd}
	_, err := invoiceSvc.UpdateBusinessConfig(ctx, invoiceCfg)
	require.Equal(t, "INVALID_INVOICE_CONFIG", infraerrors.Reason(err))
	invoiceCfg.ChannelInstanceIDs = []string{invoiceLow, invoiceHigh}
	_, err = invoiceSvc.UpdateBusinessConfig(ctx, invoiceCfg)
	require.NoError(t, err)

	ordinaryLimits, invoiceLimits, err := configSvc.GetCheckoutMethodLimits(ctx)
	require.NoError(t, err)
	require.Equal(t, 500.0, ordinaryLimits.Methods["alipay"].SingleMax)
	require.NotContains(t, ordinaryLimits.Methods, "wxpay")
	require.Equal(t, 100.0, invoiceLimits.Methods["alipay"].SingleMax)
	require.Equal(t, 30.0, invoiceLimits.Methods["wxpay"].SingleMax)
	require.NotContains(t, invoiceLimits.Methods, "stripe")
	require.NotContains(t, invoiceLimits.Methods, "checkout_coin")
	require.Contains(t, invoiceLimits.Methods, "domestic")
	require.Equal(t, 50, invoiceLimits.MaxOrdersPerApplication)
	channels, err := invoiceSvc.ListEligibleChannels(ctx)
	require.NoError(t, err)
	require.Equal(t, []InvoiceEligibleChannel{
		{ID: ordinary, Name: "ordinary", ProviderKey: payment.TypeAlipay, SupportedTypes: []string{"alipay"}, Currency: "CNY"},
		{ID: invoiceLow, Name: "invoice low", ProviderKey: payment.TypeEasyPay, SupportedTypes: []string{"alipay", "domestic", "wxpay"}, Currency: "CNY"},
		{ID: invoiceHigh, Name: "invoice high", ProviderKey: payment.TypeEasyPay, SupportedTypes: []string{"alipay"}, Currency: "CNY"},
	}, channels)

	req := CreateOrderRequest{InvoiceType: InvoiceTypeNormal, PaymentType: payment.TypeAlipay}
	routingCtx, err := svc.invoiceOrderContext(ctx, invoiceCfg, req)
	require.NoError(t, err)
	selected, err := svc.selectCreateOrderInstance(routingCtx, req, &PaymentConfig{}, 80)
	require.NoError(t, err)
	require.Equal(t, invoiceHigh, selected.InstanceID)
	_, err = svc.selectCreateOrderInstance(routingCtx, req, &PaymentConfig{}, 110)
	require.Equal(t, "INVOICE_CHANNEL_UNAVAILABLE", infraerrors.Reason(err))
	require.Equal(t, "outside_limits", infraerrors.FromError(err).Metadata["reason"])
	req.InvoiceType = ""
	selected, err = svc.selectCreateOrderInstance(invoiceCfg.ordinaryPaymentContext(ctx), req, &PaymentConfig{}, 80)
	require.NoError(t, err)
	require.Equal(t, ordinary, selected.InstanceID)

	_, err = svc.invoiceOrderContext(ctx, invoiceCfg, CreateOrderRequest{PaymentType: payment.TypeStripe})
	require.Equal(t, "INVOICE_UNSUPPORTED_CURRENCY", infraerrors.Reason(err))
	_, err = svc.invoiceOrderContext(ctx, invoiceCfg, CreateOrderRequest{PaymentType: "checkout_coin"})
	require.Equal(t, "INVOICE_UNSUPPORTED_CURRENCY", infraerrors.Reason(err))
	id, err := strconv.ParseInt(invoiceLow, 10, 64)
	require.NoError(t, err)
	require.NoError(t, client.PaymentProviderInstance.UpdateOneID(id).SetEnabled(false).Exec(ctx))
	_, err = svc.invoiceOrderContext(ctx, invoiceCfg, CreateOrderRequest{PaymentType: payment.TypeWxpay})
	require.Equal(t, "INVOICE_CHANNEL_UNAVAILABLE", infraerrors.Reason(err))
	require.NoError(t, client.PaymentProviderInstance.UpdateOneID(id).SetEnabled(true).Exec(ctx))

	invoiceCfg.Enabled = false
	data, err := json.Marshal(invoiceCfg)
	require.NoError(t, err)
	require.NoError(t, repo.Set(ctx, SettingKeyPaymentInvoiceConfig, string(data)))
	ordinaryLimits, invoiceLimits, err = configSvc.GetCheckoutMethodLimits(ctx)
	require.NoError(t, err)
	require.Nil(t, invoiceLimits)
	require.Contains(t, ordinaryLimits.Methods, "wxpay")
}

func TestInvoiceCheckoutUsesScopedStripePublishableKeys(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)
	stripeInvoice, err := client.PaymentProviderInstance.Create().SetName("invoice").SetProviderKey(payment.TypeStripe).
		SetEnabled(true).SetConfig(`{"currency":"CNY","publishableKey":"pk_test_invoice"}`).SetSupportedTypes("card").Save(ctx)
	require.NoError(t, err)
	_, err = client.PaymentProviderInstance.Create().SetName("ordinary").SetProviderKey(payment.TypeStripe).
		SetEnabled(true).SetConfig(`{"currency":"USD","publishableKey":"pk_test_ordinary"}`).SetSupportedTypes("card").Save(ctx)
	require.NoError(t, err)

	repo := &invoiceSettingRepoStub{}
	configSvc := NewPaymentConfigService(client, repo, nil)
	invoiceSvc := NewPaymentInvoiceConfigService(repo, nil, client)
	configSvc.SetInvoiceConfigService(invoiceSvc)
	invoiceCfg := testInvoiceConfig()
	invoiceCfg.ChannelInstanceIDs = []string{strconv.FormatInt(stripeInvoice.ID, 10)}
	_, err = invoiceSvc.UpdateBusinessConfig(ctx, invoiceCfg)
	require.NoError(t, err)

	ordinary, invoice, err := configSvc.GetCheckoutMethodLimits(ctx)
	require.NoError(t, err)
	require.Equal(t, "USD", ordinary.Methods[payment.TypeStripe].Currency)
	require.Equal(t, "CNY", invoice.Methods[payment.TypeStripe].Currency)
	require.Equal(t, "pk_test_invoice", invoice.StripePublishableKey)
	global, err := configSvc.GetPaymentConfig(ctx)
	require.NoError(t, err)
	require.Equal(t, "pk_test_ordinary", global.StripePublishableKey)
}

func TestInvoiceSettingsReadFallbackKeepsOrdinaryCheckoutAvailable(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)
	instance, err := client.PaymentProviderInstance.Create().SetName("ordinary").SetProviderKey(payment.TypeEasyPay).
		SetEnabled(true).SetConfig(`{}`).SetSupportedTypes("alipay").Save(ctx)
	require.NoError(t, err)
	instanceID := strconv.FormatInt(instance.ID, 10)
	repo := &invoiceSettingRepoStub{}
	configSvc := NewPaymentConfigService(client, repo, nil)
	invoiceSvc := NewPaymentInvoiceConfigService(repo, nil, client)
	configSvc.SetInvoiceConfigService(invoiceSvc)
	for _, raw := range []string{
		`{"enabled":true`,
		`{"enabled":true,"normal_enabled":true,"channel_instance_ids":["` + instanceID + `"]}`,
	} {
		require.NoError(t, repo.Set(ctx, SettingKeyPaymentInvoiceConfig, raw))
		_, err := configSvc.GetPaymentConfig(ctx)
		require.NoError(t, err)
		ordinary, invoice, err := configSvc.GetCheckoutMethodLimits(ctx)
		require.NoError(t, err)
		require.Nil(t, invoice)
		require.Contains(t, ordinary.Methods, payment.TypeAlipay)
		limits, err := configSvc.GetAvailableMethodLimits(ctx)
		require.NoError(t, err)
		require.Contains(t, limits.Methods, payment.TypeAlipay)
		require.False(t, invoiceSvc.GetPublicConfig(ctx).Enabled)
	}
}
