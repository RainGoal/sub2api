package service

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentproviderinstance"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

type InvoiceCheckoutInfo struct {
	InvoicePublicConfig
	NormalTaxTiers       []InvoiceTaxTier        `json:"normal_tax_tiers"`
	SpecialTaxTiers      []InvoiceTaxTier        `json:"special_tax_tiers"`
	BonusKeepPercent     float64                 `json:"bonus_keep_percent"`
	Methods              map[string]MethodLimits `json:"methods"`
	StripePublishableKey string                  `json:"stripe_publishable_key,omitempty"`
}

type InvoiceEligibleChannel struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	ProviderKey    string   `json:"provider_key"`
	SupportedTypes []string `json:"supported_types"`
	Currency       string   `json:"currency"`
}

func (s *PaymentInvoiceConfigService) ListEligibleChannels(ctx context.Context) ([]InvoiceEligibleChannel, error) {
	channels := make([]InvoiceEligibleChannel, 0)
	if s == nil || s.client == nil {
		return channels, nil
	}
	paymentConfig := PaymentConfigService{entClient: s.client, encryptionKey: s.providerEncryptionKey}
	instances, err := paymentConfig.enabledPaymentMethodInstances(ctx)
	if err != nil {
		return nil, err
	}
	for _, instance := range instances {
		methods := paymentConfig.invoiceEligibleMethods(instance)
		if len(methods) != 0 {
			channels = append(channels, InvoiceEligibleChannel{
				ID: strconv.FormatInt(instance.ID, 10), Name: instance.Name, ProviderKey: instance.ProviderKey,
				SupportedTypes: methods, Currency: payment.DefaultPaymentCurrency,
			})
		}
	}
	return channels, nil
}

func (s *PaymentConfigService) GetCheckoutMethodLimits(ctx context.Context) (*MethodLimitsResponse, *InvoiceCheckoutInfo, error) {
	return s.checkoutMethodLimits(ctx, true)
}

func (s *PaymentConfigService) checkoutMethodLimits(ctx context.Context, includeInvoice bool) (*MethodLimitsResponse, *InvoiceCheckoutInfo, error) {
	invoiceCfg := s.invoiceConfig.loadForCheckout(ctx)
	instances, err := s.enabledPaymentMethodInstances(ctx)
	if err != nil {
		return nil, nil, err
	}
	ordinaryCtx := invoiceCfg.ordinaryPaymentContext(ctx)
	ordinaryInstances := payment.FilterInstancesByContext(ordinaryCtx, instances)
	ordinary := s.aggregateAvailableMethodLimits(s.pcApplyEnabledVisibleMethodInstances(ordinaryCtx, pcGroupByPaymentType(ordinaryInstances), ordinaryInstances))
	if !includeInvoice || !invoiceCfg.Enabled {
		return ordinary, nil, nil
	}
	invoiceCtx := payment.ContextWithAllowedInstanceIDs(ctx, invoiceCfg.ChannelInstanceIDs)
	invoiceInstances := payment.FilterInstancesByContext(invoiceCtx, instances)
	invoice := s.aggregateAvailableMethodLimits(s.invoiceMethodGroups(invoiceCtx, invoiceInstances))
	return ordinary, &InvoiceCheckoutInfo{
		InvoicePublicConfig:  invoiceCfg.publicConfig(),
		NormalTaxTiers:       invoiceCfg.NormalTaxTiers,
		SpecialTaxTiers:      invoiceCfg.SpecialTaxTiers,
		BonusKeepPercent:     invoiceCfg.BonusKeepPercent,
		Methods:              invoice.Methods,
		StripePublishableKey: s.stripePublishableKeyFromInstances(s.invoiceCNYMethodInstances(invoiceInstances, payment.TypeStripe)),
	}, nil
}

func (s *PaymentConfigService) invoiceEligibleMethods(instance *dbent.PaymentProviderInstance) []string {
	ctx := payment.ContextWithAllowedInstanceIDs(context.Background(), []string{strconv.FormatInt(instance.ID, 10)})
	groups := s.invoiceMethodGroups(ctx, []*dbent.PaymentProviderInstance{instance})
	methods := make([]string, 0, len(groups))
	for method := range groups {
		methods = append(methods, method)
	}
	sort.Strings(methods)
	return methods
}

func (s *PaymentConfigService) invoiceMethodGroups(ctx context.Context, instances []*dbent.PaymentProviderInstance) map[string][]*dbent.PaymentProviderInstance {
	groups := s.pcApplyEnabledVisibleMethodInstances(ctx, pcGroupByPaymentType(instances), instances)
	for method, candidates := range groups {
		cny := s.invoiceCNYMethodInstances(candidates, method)
		if len(cny) == 0 {
			delete(groups, method)
			continue
		}
		groups[method] = cny
	}
	return groups
}

func (s *PaymentConfigService) enabledPaymentMethodInstances(ctx context.Context) ([]*dbent.PaymentProviderInstance, error) {
	instances, err := s.entClient.PaymentProviderInstance.Query().
		Where(paymentproviderinstance.EnabledEQ(true)).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("query provider instances: %w", err)
	}
	return instances, nil
}

func (cfg PaymentInvoiceConfig) ordinaryPaymentContext(ctx context.Context) context.Context {
	if cfg.Enabled && cfg.ExclusiveChannels {
		return payment.ContextWithExcludedInstanceIDs(ctx, cfg.ChannelInstanceIDs)
	}
	return ctx
}

func (s *PaymentConfigService) invoiceCNYMethodInstances(instances []*dbent.PaymentProviderInstance, method string) []*dbent.PaymentProviderInstance {
	cny := make([]*dbent.PaymentProviderInstance, 0, len(instances))
	for _, instance := range instances {
		if !s.isInvoiceCNYInstance(instance) {
			continue
		}
		if instance.ProviderKey == payment.TypeEasyPay {
			cfg, err := s.decryptConfig(instance.Config)
			if err != nil || !isInvoiceCNYEasyPayMethod(cfg, method) {
				continue
			}
		}
		cny = append(cny, instance)
	}
	return cny
}

func isInvoiceCNYEasyPayMethod(cfg map[string]string, method string) bool {
	if isEasyPayCryptoMethod(method) {
		return false
	}
	if method == payment.TypeAlipay || method == payment.TypeWxpay {
		return true
	}
	var methods []easyPayCustomMethodConfig
	if err := json.Unmarshal([]byte(cfg["customMethods"]), &methods); err != nil {
		return false
	}
	for _, custom := range methods {
		if strings.TrimSpace(custom.Type) == method {
			return strings.TrimSpace(custom.UpstreamType) != "" && !isEasyPayCryptoMethod(custom.UpstreamType)
		}
	}
	return false
}

func isEasyPayCryptoMethod(method string) bool {
	for _, part := range strings.FieldsFunc(strings.ToLower(method), func(r rune) bool { return r == '.' || r == '-' || r == '_' }) {
		switch part {
		case "usdt", "usdc", "btc", "eth", "trx", "trc20", "erc20", "bep20", "crypto":
			return true
		}
	}
	return false
}

func (s *PaymentConfigService) isInvoiceCNYInstance(instance *dbent.PaymentProviderInstance) bool {
	if instance.ProviderKey != payment.TypeStripe && instance.ProviderKey != payment.TypeAirwallex {
		return true
	}
	cfg, err := s.decryptConfig(instance.Config)
	if err != nil || cfg == nil {
		return false
	}
	currency, err := payment.NormalizePaymentCurrency(cfg["currency"])
	return err == nil && currency == payment.DefaultPaymentCurrency
}

func (s *PaymentConfigService) invoiceMethodInstances(ctx context.Context, instances []*dbent.PaymentProviderInstance, method string) []*dbent.PaymentProviderInstance {
	grouped := s.pcApplyEnabledVisibleMethodInstances(ctx, pcGroupByPaymentType(instances), instances)
	return grouped[NormalizeVisibleMethod(method)]
}

func (s *PaymentService) invoiceOrderContext(ctx context.Context, cfg PaymentInvoiceConfig, req CreateOrderRequest) (context.Context, error) {
	instances, err := s.configService.enabledPaymentMethodInstances(ctx)
	if err != nil {
		return nil, err
	}
	allowCtx := payment.ContextWithAllowedInstanceIDs(ctx, cfg.ChannelInstanceIDs)
	allowed := s.configService.invoiceMethodInstances(allowCtx, payment.FilterInstancesByContext(allowCtx, instances), req.PaymentType)
	cny := s.configService.invoiceCNYMethodInstances(allowed, req.PaymentType)
	if len(cny) == 0 {
		known := s.configService.invoiceMethodInstances(allowCtx, instances, req.PaymentType)
		if isEasyPayCryptoMethod(req.PaymentType) || len(allowed) > 0 || (len(known) > 0 && len(s.configService.invoiceCNYMethodInstances(known, req.PaymentType)) == 0) {
			return nil, invoiceUnsupportedCurrency()
		}
		reason := "no_available_channel"
		if len(cfg.ChannelInstanceIDs) == 0 {
			reason = "no_configured_channel"
		}
		return nil, invoiceChannelUnavailable(req.PaymentType, reason)
	}
	ids := make([]string, 0, len(cny))
	var wxpayAppID string
	needsJSAPI := requestNeedsWeChatJSAPICompatibility(req)
	if needsJSAPI {
		for _, instance := range cny {
			if instance.ProviderKey == payment.TypeWxpay {
				wxpayAppID, _, _ = s.getWeChatPaymentOAuthCredential(ctx)
				break
			}
		}
	}
	for _, instance := range cny {
		if instance.ProviderKey == payment.TypeWxpay && needsJSAPI && wxpayAppID == "" {
			continue
		}
		ids = append(ids, strconv.FormatInt(instance.ID, 10))
	}
	if len(ids) == 0 {
		return nil, invoiceChannelUnavailable(req.PaymentType, "no_compatible_channel")
	}
	return payment.WithWxpayJSAPIAppID(payment.ContextWithAllowedInstanceIDs(ctx, ids), wxpayAppID), nil
}

func invoiceChannelUnavailable(method, reason string) *infraerrors.ApplicationError {
	return infraerrors.ServiceUnavailable("INVOICE_CHANNEL_UNAVAILABLE", "no invoice payment channel is currently available").
		WithMetadata(map[string]string{"payment_type": method, "reason": reason})
}

func invoiceUnsupportedCurrency() error {
	return infraerrors.BadRequest("INVOICE_UNSUPPORTED_CURRENCY", "invoicing requires a CNY payment method")
}
