package service

import (
	"context"
	"fmt"
	"sort"
	"strconv"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/shopspring/decimal"
)

type invoiceOrderQuote struct {
	InvoiceType      string
	TaxRate          float64
	MatchBaseCNY     float64
	TaxDeductUSD     float64
	TaxSurchargeCNY  float64
	BonusKeepPercent float64
	OrderAmount      float64
	LimitAmount      float64
	PayAmount        float64
	PayAmountString  string
	BonusAmount      float64
}

func (cfg PaymentInvoiceConfig) activeTaxTiers(invoiceType string) ([]InvoiceTaxTier, error) {
	if invoiceType != InvoiceTypeNormal && invoiceType != InvoiceTypeSpecial {
		return nil, infraerrors.BadRequest("INVOICE_INVALID_TYPE", "unsupported invoice type")
	}
	if !cfg.Enabled {
		return nil, infraerrors.Forbidden("INVOICE_DISABLED", "payment invoicing is disabled")
	}
	switch invoiceType {
	case InvoiceTypeNormal:
		if cfg.NormalEnabled {
			return cfg.NormalTaxTiers, nil
		}
	case InvoiceTypeSpecial:
		if cfg.SpecialEnabled {
			return cfg.SpecialTaxTiers, nil
		}
	}
	return nil, infraerrors.Forbidden("INVOICE_DISABLED", "the selected invoice type is disabled")
}

func quoteInvoiceOrder(req CreateOrderRequest, plan *dbent.SubscriptionPlan, cfg *PaymentConfig, invoiceCfg PaymentInvoiceConfig) (*invoiceOrderQuote, error) {
	tiers, err := invoiceCfg.activeTaxTiers(req.InvoiceType)
	if err != nil {
		return nil, err
	}
	if len(tiers) == 0 {
		return nil, infraerrors.Forbidden("INVOICE_DISABLED", "the selected invoice type has no configured tax tiers")
	}
	const currency = payment.DefaultPaymentCurrency
	quote := &invoiceOrderQuote{InvoiceType: req.InvoiceType, MatchBaseCNY: req.Amount, BonusKeepPercent: invoiceCfg.BonusKeepPercent}
	if plan != nil {
		quote.MatchBaseCNY = calculateSubscriptionGatewayBaseAmount(plan.Price, cfg.SubscriptionUSDToCNYRate, currency)
	}
	idx := sort.Search(len(tiers), func(i int) bool { return tiers[i].MinAmount > quote.MatchBaseCNY+rechargeBonusAmountEpsilon }) - 1
	if idx < 0 {
		return nil, infraerrors.BadRequest("INVOICE_AMOUNT_BELOW_THRESHOLD", "order amount is below the minimum for this invoice type").
			WithMetadata(map[string]string{"min_amount": strconv.FormatFloat(tiers[0].MinAmount, 'f', 2, 64)})
	}
	quote.TaxRate = tiers[idx].TaxRatePercent
	taxFactor := decimal.NewFromFloat(quote.TaxRate).Shift(-2)
	var payBase float64
	if plan != nil {
		base := decimal.NewFromFloat(quote.MatchBaseCNY)
		tax := base.Mul(taxFactor).Round(2)
		quote.TaxSurchargeCNY = tax.InexactFloat64()
		quote.OrderAmount, quote.LimitAmount = plan.Price, plan.Price
		payBase = base.Add(tax).Round(2).InexactFloat64()
	} else {
		bonus := quoteInvoiceRechargeBonus(cfg, req.Amount, invoiceCfg.BonusKeepPercent)
		paidCredit := calculateCreditedBalance(bonus.PayBase, cfg.BalanceRechargeMultiplier)
		tax := decimal.NewFromFloat(paidCredit).Mul(taxFactor).Round(2)
		quote.TaxDeductUSD = tax.InexactFloat64()
		quote.OrderAmount = decimal.NewFromFloat(bonus.Credited).Sub(tax).Round(2).InexactFloat64()
		quote.LimitAmount, quote.BonusAmount = bonus.PayBase, bonus.Bonus
		payBase = bonus.PayBase
		if quote.OrderAmount <= 0 {
			return nil, infraerrors.BadRequest("INVALID_AMOUNT", "invoice tax leaves no balance to credit")
		}
	}
	quote.PayAmountString, quote.PayAmount, err = calculateCreateOrderPayAmount(payBase, cfg.RechargeFeeRate, currency)
	if err != nil {
		return nil, err
	}
	return quote, nil
}

func quoteInvoiceRechargeBonus(cfg *PaymentConfig, amount, keepPercent float64) rechargeBonusQuote {
	effective := *cfg
	effective.RechargeBonusTiers = nil
	if tier, ok := matchRechargeBonusTier(cfg.RechargeBonusTiers, amount); ok && keepPercent > 0 {
		tier.BonusPercent = decimal.NewFromFloat(tier.BonusPercent).Mul(decimal.NewFromFloat(keepPercent)).Shift(-2).InexactFloat64()
		effective.RechargeBonusTiers = []RechargeBonusTier{tier}
	}
	return quoteRechargeBonus(&effective, amount, payment.DefaultPaymentCurrency)
}

func quoteDiscountedInvoiceOrder(invoiceType string, subscription bool, cfg *PaymentConfig, invoiceCfg PaymentInvoiceConfig, discountedBase decimal.Decimal, coupon *paymentCouponQuote) (*invoiceOrderQuote, float64, error) {
	tiers, err := invoiceCfg.activeTaxTiers(invoiceType)
	if err != nil {
		return nil, 0, err
	}
	if len(tiers) == 0 {
		return nil, 0, infraerrors.Forbidden("INVOICE_DISABLED", "the selected invoice type has no configured tax tiers")
	}
	idx := sort.Search(len(tiers), func(i int) bool {
		return decimal.NewFromFloat(tiers[i].MinAmount).GreaterThan(discountedBase)
	}) - 1
	if idx < 0 {
		return nil, 0, ErrCouponInvoiceIncompatible.
			WithMetadata(map[string]string{"min_amount": strconv.FormatFloat(tiers[0].MinAmount, 'f', 2, 64)})
	}
	quote := &invoiceOrderQuote{
		InvoiceType: invoiceType, MatchBaseCNY: discountedBase.InexactFloat64(),
		TaxRate: tiers[idx].TaxRatePercent, BonusKeepPercent: invoiceCfg.BonusKeepPercent,
	}
	taxFactor := decimal.NewFromFloat(quote.TaxRate).Shift(-2)
	payBase := discountedBase
	if subscription {
		tax := discountedBase.Mul(taxFactor).Round(2)
		quote.TaxSurchargeCNY = tax.InexactFloat64()
		payBase = payBase.Add(tax)
	} else {
		paidCredit := calculateCreditedBalance(discountedBase.InexactFloat64(), cfg.BalanceRechargeMultiplier)
		tax := decimal.NewFromFloat(paidCredit).Mul(taxFactor).Round(2)
		quote.TaxDeductUSD = tax.InexactFloat64()
		coupon.orderAmount = decimal.NewFromFloat(coupon.orderAmount).Sub(tax).Round(2).InexactFloat64()
		if coupon.orderAmount <= 0 {
			return nil, 0, ErrCouponInvoiceIncompatible
		}
	}
	quote.OrderAmount, quote.LimitAmount, quote.BonusAmount = coupon.orderAmount, coupon.limitAmount, coupon.bonusAmount
	return quote, payBase.InexactFloat64(), nil
}

func insertPaymentOrderInvoice(ctx context.Context, tx *dbent.Tx, order *dbent.PaymentOrder, quote *invoiceOrderQuote) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO payment_order_invoices
		(order_id, user_id, order_type, invoice_type, tax_rate, match_base_cny,
		 tax_deduct_usd, tax_surcharge_cny, invoice_amount_cny, bonus_keep_percent)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		order.ID, order.UserID, order.OrderType, quote.InvoiceType, quote.TaxRate, quote.MatchBaseCNY,
		quote.TaxDeductUSD, quote.TaxSurchargeCNY, order.PayAmount, quote.BonusKeepPercent)
	if err != nil {
		return fmt.Errorf("insert payment order invoice snapshot: %w", err)
	}
	return nil
}
