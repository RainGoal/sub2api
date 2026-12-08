package service

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/shopspring/decimal"
)

const (
	CouponModeAuto   = "auto"
	CouponModeManual = "manual"
	CouponModeNone   = "none"
)

var (
	ErrCouponUnavailable              = infraerrors.Conflict("COUPON_UNAVAILABLE", "coupon is unavailable")
	ErrCouponAlreadyLocked            = infraerrors.Conflict("COUPON_ALREADY_LOCKED", "coupon is locked by another order")
	ErrCouponNotApplicable            = infraerrors.BadRequest("COUPON_NOT_APPLICABLE", "coupon does not apply to this order")
	ErrCouponMinAmountNotMet          = infraerrors.BadRequest("COUPON_MIN_AMOUNT_NOT_MET", "order amount is below the coupon minimum")
	ErrCouponCurrencyMismatch         = infraerrors.BadRequest("COUPON_CURRENCY_MISMATCH", "coupon currency does not match the payment channel")
	ErrCouponInvoiceIncompatible      = infraerrors.BadRequest("COUPON_INVOICE_INCOMPATIBLE", "coupon cannot be combined with this invoice")
	ErrCouponPayAmountBelowChannelMin = infraerrors.BadRequest("COUPON_PAY_AMOUNT_BELOW_CHANNEL_MIN", "discounted payment amount is outside the payment channel limits")
	couponCent                        = decimal.New(1, -2)
)

type paymentCouponQuote struct {
	applied         AppliedOrderCoupon
	orderAmount     float64
	limitAmount     float64
	payAmount       float64
	payAmountString string
	bonusAmount     float64
	invoice         *invoiceOrderQuote
	expiresAt       *time.Time
}

func (r *CreateOrderResponse) setAppliedCoupon(q *paymentCouponQuote, originalPayAmount float64) {
	if q != nil {
		r.OriginalPayAmount = originalPayAmount
		r.DiscountAmount = q.applied.DiscountAmount
		r.AppliedCoupon = &q.applied
	}
}

func normalizeCouponMode(req *CreateOrderRequest) error {
	req.CouponMode = strings.TrimSpace(req.CouponMode)
	if req.CouponMode == "" {
		req.CouponMode = CouponModeAuto
		if req.UserCouponID > 0 {
			req.CouponMode = CouponModeManual
		}
	}
	switch req.CouponMode {
	case CouponModeManual:
		if req.UserCouponID <= 0 {
			return ErrCouponUnavailable
		}
	case CouponModeAuto, CouponModeNone:
		if req.UserCouponID != 0 {
			return ErrCouponNotApplicable
		}
	default:
		return ErrCouponNotApplicable
	}
	return nil
}

func quotePaymentCoupon(req CreateOrderRequest, plan *dbent.SubscriptionPlan, cfg *PaymentConfig, invoiceCfg PaymentInvoiceConfig, currency string, coupon UserCoupon) (*paymentCouponQuote, error) {
	t := coupon.Template
	if t.Scope != CouponScopeAll && t.Scope != req.OrderType {
		return nil, ErrCouponNotApplicable
	}
	if len(t.PlanIDs) > 0 {
		index := sort.Search(len(t.PlanIDs), func(i int) bool { return t.PlanIDs[i] >= req.PlanID })
		if plan == nil || index == len(t.PlanIDs) || t.PlanIDs[index] != req.PlanID {
			return nil, ErrCouponNotApplicable
		}
	}
	if t.Currency != CouponCurrencyAny && t.Currency != currency {
		return nil, ErrCouponCurrencyMismatch
	}
	if req.InvoiceType != "" && (currency != payment.DefaultPaymentCurrency || t.StackWithInvoice == nil || !*t.StackWithInvoice) {
		return nil, ErrCouponInvoiceIncompatible
	}

	amount := req.Amount
	originalBase, baseCredited := amount, 0.0
	tierGift := 0.0
	if plan != nil {
		amount = plan.Price
		originalBase = calculateSubscriptionGatewayBaseAmount(amount, cfg.SubscriptionUSDToCNYRate, currency)
	} else {
		baseCredited = calculateCreditedBalance(amount, cfg.BalanceRechargeMultiplier)
		if t.StackWithRechargeBonus {
			bonus := quoteRechargeBonus(cfg, amount, currency)
			if req.InvoiceType != "" {
				bonus = quoteInvoiceRechargeBonus(cfg, amount, invoiceCfg.BonusKeepPercent)
			}
			originalBase, baseCredited = bonus.PayBase, bonus.Credited
			// A tier discount reduces PayBase. Only a tier gift contributes to the displayed bonus.
			if bonus.PayBase == amount {
				tierGift = bonus.Bonus
			}
		}
	}
	digits := int32(min(payment.CurrencyMaxFractionDigits(currency), 2))
	original := decimal.NewFromFloat(originalBase)
	if !original.Equal(original.Round(digits)) {
		return nil, ErrCouponNotApplicable
	}
	if original.LessThan(decimal.NewFromFloat(t.MinOrderAmount)) {
		return nil, ErrCouponMinAmountNotMet.WithMetadata(map[string]string{"min_amount": decimal.NewFromFloat(t.MinOrderAmount).StringFixed(2)})
	}
	minimum := decimal.Max(couponCent, decimal.New(1, -digits))
	if !original.GreaterThan(minimum) {
		return nil, ErrCouponNotApplicable
	}
	discount := decimal.NewFromFloat(t.DiscountValue)
	if t.DiscountType == CouponDiscountPercent {
		discount = original.Mul(discount).Shift(-2)
	}
	if t.MaxDiscountAmount != nil && *t.MaxDiscountAmount > 0 {
		discount = decimal.Min(discount, decimal.NewFromFloat(*t.MaxDiscountAmount))
	}
	discount = decimal.Min(discount.Round(digits), original.Sub(minimum))
	if !discount.IsPositive() {
		return nil, ErrCouponNotApplicable
	}
	discounted := original.Sub(discount)
	payBase := discounted.InexactFloat64()
	q := &paymentCouponQuote{limitAmount: payBase, expiresAt: coupon.ExpiresAt}
	if plan != nil {
		q.orderAmount = decimal.NewFromFloat(amount).Mul(discounted).DivRound(original, 2).InexactFloat64()
		if q.orderAmount < 0.01 {
			return nil, ErrCouponNotApplicable
		}
		q.limitAmount = q.orderAmount
	} else {
		paidCredit := calculateCreditedBalance(payBase, cfg.BalanceRechargeMultiplier)
		q.orderAmount = baseCredited
		q.bonusAmount = decimal.Max(decimal.Zero, decimal.NewFromFloat(baseCredited).Sub(decimal.NewFromFloat(paidCredit))).Round(2).InexactFloat64()
	}
	if req.InvoiceType != "" {
		var err error
		q.invoice, payBase, err = quoteDiscountedInvoiceOrder(req.InvoiceType, plan != nil, cfg, invoiceCfg, discounted, q)
		if err != nil {
			return nil, err
		}
	}
	payString, payAmount, err := calculateCreateOrderPayAmount(payBase, cfg.RechargeFeeRate, currency)
	if err != nil {
		return nil, ErrCouponPayAmountBelowChannelMin.WithCause(err)
	}
	q.payAmountString, q.payAmount = payString, payAmount
	q.applied = AppliedOrderCoupon{
		UserID: coupon.UserID, UserCouponID: coupon.ID, TemplateID: t.ID,
		CouponCode: t.Code, CouponName: t.Name, GrantNote: coupon.GrantNote,
		OrderType: req.OrderType, DiscountType: t.DiscountType, DiscountValue: t.DiscountValue,
		Currency: currency, OriginalOrderAmount: amount, OriginalPayBase: original.InexactFloat64(),
		DiscountAmount: discount.InexactFloat64(), DiscountedPayBase: discounted.InexactFloat64(),
		CreditBonusUSD: decimal.NewFromFloat(q.bonusAmount).Sub(decimal.NewFromFloat(tierGift)).Round(2).InexactFloat64(),
	}
	return q, nil
}

func sortCouponQuotes(quotes []*paymentCouponQuote) {
	sort.Slice(quotes, func(i, j int) bool {
		a, b := quotes[i], quotes[j]
		if a.applied.DiscountAmount != b.applied.DiscountAmount {
			return a.applied.DiscountAmount > b.applied.DiscountAmount
		}
		if a.expiresAt != nil && b.expiresAt == nil {
			return true
		}
		if a.expiresAt == nil && b.expiresAt != nil {
			return false
		}
		if a.expiresAt != nil && !a.expiresAt.Equal(*b.expiresAt) {
			return a.expiresAt.Before(*b.expiresAt)
		}
		return a.applied.UserCouponID < b.applied.UserCouponID
	})
}

func (s *PaymentService) selectOrderCoupon(ctx context.Context, req CreateOrderRequest, plan *dbent.SubscriptionPlan, cfg *PaymentConfig, invoiceCfg PaymentInvoiceConfig, currency string, originalPayAmount float64) (*paymentCouponQuote, *payment.InstanceSelection, error) {
	if req.CouponMode == CouponModeNone {
		return nil, nil, nil
	}
	if s.couponService == nil {
		if req.CouponMode == CouponModeManual {
			return nil, nil, ErrCouponUnavailable
		}
		return nil, nil, nil
	}
	now := time.Now().UTC()
	where := ` WHERE ` + couponAvailableSQL + ` AND c.user_id=$2 AND t.status='active'`
	args := []any{now, req.UserID}
	manual := req.CouponMode == CouponModeManual
	if manual {
		where = ` WHERE c.user_id=$2 AND c.id=$3`
		args = append(args, req.UserCouponID)
	}
	coupons, err := s.couponService.selectUserCoupons(ctx, where, args...)
	if err != nil {
		return nil, nil, err
	}
	if manual {
		if len(coupons) == 0 || coupons[0].Template.Status != CouponStatusActive {
			return nil, nil, ErrCouponUnavailable
		}
		c := coupons[0]
		if c.Status == CouponStatusLocked {
			return nil, nil, ErrCouponAlreadyLocked
		}
		if c.Status != CouponStatusAvailable || c.StartsAt.After(now) {
			return nil, nil, ErrCouponUnavailable
		}
	}
	quotes := make([]*paymentCouponQuote, 0, len(coupons))
	for _, coupon := range coupons {
		q, err := quotePaymentCoupon(req, plan, cfg, invoiceCfg, currency, coupon)
		// A coupon can displace a recharge discount or move the invoice into a higher tax bracket.
		if err == nil && q.payAmount >= originalPayAmount {
			err = ErrCouponNotApplicable
		}
		if err != nil {
			if manual {
				return nil, nil, err
			}
			continue
		}
		quotes = append(quotes, q)
	}
	sortCouponQuotes(quotes)
	for _, quote := range quotes {
		sel, err := s.selectCreateOrderInstance(payment.ContextWithStrictInstanceLimits(ctx), req, cfg, quote.payAmount)
		if err != nil {
			belowMin := errors.Is(err, payment.ErrAmountBelowInstanceMinimum)
			if !belowMin && !errors.Is(err, payment.ErrNoInstanceWithinLimits) {
				return nil, nil, err
			}
			if manual {
				if belowMin {
					return nil, nil, ErrCouponPayAmountBelowChannelMin
				}
				return nil, nil, err
			}
			continue
		}
		if sel != nil && paymentProviderConfigCurrency(sel.ProviderKey, sel.Config) != currency {
			if manual {
				return nil, nil, ErrCouponCurrencyMismatch
			}
			continue
		}
		return quote, sel, nil
	}
	return nil, nil, nil
}
