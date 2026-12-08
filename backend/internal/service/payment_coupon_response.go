package service

import (
	"context"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
)

type UserCheckoutCoupon struct {
	ID                     int64      `json:"id"`
	TemplateID             int64      `json:"template_id"`
	TemplateStatus         string     `json:"template_status"`
	Code                   string     `json:"code"`
	Name                   string     `json:"name"`
	Description            string     `json:"description"`
	Scope                  string     `json:"scope"`
	PlanIDs                []int64    `json:"plan_ids"`
	PlanNames              []string   `json:"plan_names"`
	DiscountType           string     `json:"discount_type"`
	DiscountValue          float64    `json:"discount_value"`
	MaxDiscountAmount      *float64   `json:"max_discount_amount"`
	MinOrderAmount         float64    `json:"min_order_amount"`
	Currency               string     `json:"currency"`
	StackWithRechargeBonus bool       `json:"stack_with_recharge_bonus"`
	StackWithInvoice       bool       `json:"stack_with_invoice"`
	GrantNote              string     `json:"grant_note"`
	StartsAt               time.Time  `json:"starts_at"`
	ExpiresAt              *time.Time `json:"expires_at"`
}

func (c UserCoupon) CheckoutCoupon() UserCheckoutCoupon {
	t := c.Template
	return UserCheckoutCoupon{
		ID: c.ID, TemplateID: t.ID, TemplateStatus: t.Status, Code: t.Code, Name: t.Name, Description: t.Description,
		Scope: t.Scope, PlanIDs: t.PlanIDs, PlanNames: c.PlanNames, DiscountType: t.DiscountType, DiscountValue: t.DiscountValue,
		MaxDiscountAmount: t.MaxDiscountAmount, MinOrderAmount: t.MinOrderAmount, Currency: t.Currency,
		StackWithRechargeBonus: t.StackWithRechargeBonus, StackWithInvoice: t.StackWithInvoice != nil && *t.StackWithInvoice,
		GrantNote: c.GrantNote, StartsAt: c.StartsAt, ExpiresAt: c.ExpiresAt,
	}
}

type OrderCouponSummary struct {
	UserCouponID    int64   `json:"user_coupon_id"`
	CouponName      string  `json:"coupon_name"`
	GrantNote       string  `json:"grant_note"`
	DiscountType    string  `json:"discount_type"`
	DiscountValue   float64 `json:"discount_value"`
	Currency        string  `json:"currency"`
	OriginalPayBase float64 `json:"original_pay_base"`
	DiscountAmount  float64 `json:"discount_amount"`
	CreditBonusUSD  float64 `json:"credit_bonus_usd,omitempty"`
	Status          string  `json:"status"`
}

func (c *AppliedOrderCoupon) Summary() *OrderCouponSummary {
	if c == nil {
		return nil
	}
	return &OrderCouponSummary{
		UserCouponID: c.UserCouponID, CouponName: c.CouponName, GrantNote: c.GrantNote, DiscountType: c.DiscountType,
		DiscountValue: c.DiscountValue, Currency: c.Currency, OriginalPayBase: c.OriginalPayBase,
		DiscountAmount: c.DiscountAmount, CreditBonusUSD: c.CreditBonusUSD, Status: c.Status,
	}
}

func (s *PaymentCouponService) GetOrderCouponSummary(ctx context.Context, orderID int64) (*OrderCouponSummary, error) {
	if s == nil {
		return nil, nil
	}
	coupon, err := s.GetOrderCoupon(ctx, orderID)
	return coupon.Summary(), err
}

func (s *PaymentCouponService) GetOrderCouponSummaries(ctx context.Context, orders []*dbent.PaymentOrder) (map[int64]*OrderCouponSummary, error) {
	if s == nil || len(orders) == 0 {
		return nil, nil
	}
	ids := make([]int64, 0, len(orders))
	for _, order := range orders {
		if order != nil {
			ids = append(ids, order.ID)
		}
	}
	coupons, err := s.GetOrderCouponMap(ctx, ids)
	if err != nil {
		return nil, err
	}
	summaries := make(map[int64]*OrderCouponSummary, len(coupons))
	for id, coupon := range coupons {
		summaries[id] = coupon.Summary()
	}
	return summaries, nil
}
