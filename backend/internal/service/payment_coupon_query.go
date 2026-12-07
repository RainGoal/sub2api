package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

type UserCoupon struct {
	ID                 int64          `json:"id"`
	Template           CouponTemplate `json:"template"`
	IssueBatchID       *int64         `json:"issue_batch_id"`
	UserID             int64          `json:"user_id"`
	UserEmail          string         `json:"user_email,omitempty"`
	Status             string         `json:"status"`
	GrantNote          string         `json:"grant_note"`
	StartsAt           time.Time      `json:"starts_at"`
	ExpiresAt          *time.Time     `json:"expires_at"`
	NotifiedAt         *time.Time     `json:"notified_at"`
	LockedOrderID      *int64         `json:"locked_order_id"`
	UsedOrderID        *int64         `json:"used_order_id"`
	UsedOutTradeNo     string         `json:"used_out_trade_no,omitempty"`
	UsedCurrency       string         `json:"used_currency,omitempty"`
	UsedDiscountAmount float64        `json:"used_discount_amount"`
	UsedAt             *time.Time     `json:"used_at"`
	RevokedAt          *time.Time     `json:"revoked_at"`
	RevokeReason       string         `json:"revoke_reason"`
	CreatedAt          time.Time      `json:"created_at"`
	PlanNames          []string       `json:"plan_names"`
}

type CouponGrantFilter struct {
	Status    string
	UserID    int64
	UserEmail string
	Keyword   string
	BatchID   int64
}

const couponAvailableSQL = `c.status='available' AND c.starts_at <= $1 AND (c.expires_at IS NULL OR c.expires_at > $1)`
const couponStatusSQL = `CASE WHEN c.status='available' AND c.expires_at <= $1 THEN 'expired' ELSE c.status END`
const couponGrantFrom = ` FROM user_coupons c JOIN payment_coupon_templates t ON t.id=c.template_id
	LEFT JOIN payment_order_coupons poc ON poc.order_id=c.used_order_id
	LEFT JOIN payment_orders o ON o.id=c.used_order_id
	LEFT JOIN users u ON u.id=c.user_id`

func scanUserCoupon(row couponScanner) (UserCoupon, error) {
	var c UserCoupon
	var plans []byte
	fields := []any{&c.ID, &c.IssueBatchID, &c.UserID, &c.UserEmail, &c.Status, &c.GrantNote, &c.StartsAt, &c.ExpiresAt,
		&c.NotifiedAt, &c.LockedOrderID, &c.UsedOrderID, &c.UsedOutTradeNo, &c.UsedCurrency, &c.UsedDiscountAmount,
		&c.UsedAt, &c.RevokedAt, &c.RevokeReason, &c.CreatedAt}
	if err := row.Scan(append(fields, couponTemplateScanFields(&c.Template, &plans)...)...); err != nil {
		return c, err
	}
	return c, json.Unmarshal(plans, &c.Template.PlanIDs)
}

func (s *PaymentCouponService) selectUserCoupons(ctx context.Context, where string, args ...any) ([]UserCoupon, error) {
	selectSQL := `SELECT c.id,c.issue_batch_id,c.user_id,COALESCE(u.email,''),` + couponStatusSQL + `,
		c.grant_note,c.starts_at,c.expires_at,c.notified_at,c.locked_order_id,c.used_order_id,COALESCE(o.out_trade_no,''),
		COALESCE(poc.currency,''),COALESCE(poc.discount_amount,0),c.used_at,c.revoked_at,c.revoke_reason,c.created_at,t.`
	columns := strings.ReplaceAll(strings.Join(strings.Fields(couponTemplateColumns), " "), ", ", ", t.")
	items, err := couponQuery(ctx, s.client, scanUserCoupon, selectSQL+columns+couponGrantFrom+where, args...)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for _, item := range items {
		ids = append(ids, item.Template.PlanIDs...)
	}
	names, err := s.couponPlanNames(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range items {
		items[i].PlanNames = matchingCouponPlanNames(items[i].Template.PlanIDs, names)
	}
	return items, nil
}

func (s *PaymentCouponService) couponPlanNames(ctx context.Context, planIDs []int64) (map[int64]string, error) {
	seen := make(map[int64]bool)
	ids := make([]any, 0)
	for _, id := range planIDs {
		if !seen[id] {
			ids = append(ids, id)
			seen[id] = true
		}
	}
	names := make(map[int64]string, len(ids))
	for first := 0; first < len(ids); first += 500 {
		chunk := ids[first:min(first+500, len(ids))]
		type namedPlan struct {
			id   int64
			name string
		}
		plans, err := couponQuery(ctx, s.client, func(row couponScanner) (namedPlan, error) {
			var plan namedPlan
			err := row.Scan(&plan.id, &plan.name)
			return plan, err
		}, `SELECT id,name FROM subscription_plans WHERE id IN (`+couponPlaceholders(1, len(chunk))+`)`, chunk...)
		if err != nil {
			return nil, err
		}
		for _, plan := range plans {
			names[plan.id] = plan.name
		}
	}
	return names, nil
}

func matchingCouponPlanNames(ids []int64, names map[int64]string) []string {
	result := make([]string, 0, len(ids))
	for _, id := range ids {
		if name, ok := names[id]; ok {
			result = append(result, name)
		}
	}
	return result
}

func (s *PaymentCouponService) ListAvailableCheckoutCoupons(ctx context.Context, userID int64) ([]UserCoupon, error) {
	return s.selectUserCoupons(ctx, ` WHERE `+couponAvailableSQL+` AND c.user_id=$2 AND t.deleted_at IS NULL
		ORDER BY c.expires_at ASC NULLS LAST,c.id`, time.Now().UTC(), userID)
}

func (s *PaymentCouponService) ListUnnotifiedCoupons(ctx context.Context, userID int64) ([]UserCoupon, error) {
	return s.selectUserCoupons(ctx, ` WHERE `+couponAvailableSQL+` AND c.user_id=$2 AND c.notified_at IS NULL AND t.deleted_at IS NULL
		ORDER BY c.created_at DESC,c.id DESC LIMIT 10`, time.Now().UTC(), userID)
}

func (s *PaymentCouponService) AckNotifiedCoupons(ctx context.Context, userID int64, couponIDs []int64) error {
	_, err := s.AckNotifiedCouponsCount(ctx, userID, couponIDs)
	return err
}

func (s *PaymentCouponService) AckNotifiedCouponsCount(ctx context.Context, userID int64, couponIDs []int64) (int64, error) {
	if len(couponIDs) == 0 {
		return 0, nil
	}
	var acknowledged int64
	err := s.inTx(ctx, func(tx *dbent.Tx) error {
		now := time.Now().UTC()
		for first := 0; first < len(couponIDs); first += 500 {
			ids := couponIDs[first:min(first+500, len(couponIDs))]
			args := []any{now, userID}
			for _, id := range ids {
				args = append(args, id)
			}
			result, err := tx.ExecContext(ctx, `UPDATE user_coupons SET notified_at=$1,updated_at=$1
				WHERE user_id=$2 AND notified_at IS NULL AND id IN (`+couponPlaceholders(3, len(ids))+`)`, args...)
			if err != nil {
				return err
			}
			count, err := result.RowsAffected()
			if err != nil {
				return err
			}
			acknowledged += count
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return acknowledged, nil
}

func (s *PaymentCouponService) ListUserCoupons(ctx context.Context, userID int64, status string, page, pageSize int) ([]UserCoupon, int64, error) {
	// Reference the clock even when there is no status filter, since the row projection also uses it.
	where := ` WHERE CAST($1 AS TIMESTAMPTZ) IS NOT NULL AND c.user_id=$2`
	args := []any{time.Now().UTC(), userID}
	switch status {
	case "", "all":
	case CouponStatusAvailable:
		where += ` AND ` + couponAvailableSQL
	case CouponStatusUsed, CouponStatusExpired:
		where += couponEqualFilter(&args, "("+couponStatusSQL+")", status)
	default:
		return nil, 0, infraerrors.BadRequest("COUPON_INVALID_STATUS", "unsupported coupon status filter")
	}
	return s.listCouponGrants(ctx, where, args, page, pageSize)
}

func (s *PaymentCouponService) ListTemplateGrants(ctx context.Context, templateID int64, filter CouponGrantFilter, page, pageSize int) ([]UserCoupon, int64, error) {
	where := ` WHERE CAST($1 AS TIMESTAMPTZ) IS NOT NULL AND c.template_id=$2`
	args := []any{time.Now().UTC(), templateID}
	switch filter.Status {
	case "", "all":
	case CouponStatusAvailable, CouponStatusUsed, CouponStatusExpired, CouponStatusLocked, CouponStatusRevoked:
		where += couponEqualFilter(&args, "("+couponStatusSQL+")", filter.Status)
	default:
		return nil, 0, infraerrors.BadRequest("COUPON_INVALID_STATUS", "unsupported coupon status filter")
	}
	if filter.UserID != 0 {
		where += couponEqualFilter(&args, "c.user_id", filter.UserID)
	}
	if email := strings.TrimSpace(filter.UserEmail); email != "" {
		where += couponEqualFilter(&args, "LOWER(u.email)", strings.ToLower(email))
	}
	if keyword := strings.TrimSpace(filter.Keyword); keyword != "" {
		where += fmt.Sprintf(" AND (LOWER(u.email) LIKE $%d ESCAPE '!' OR CAST(c.user_id AS TEXT)=$%d)", len(args)+1, len(args)+2)
		args = append(args, couponKeywordPattern(keyword), keyword)
	}
	if filter.BatchID != 0 {
		where += couponEqualFilter(&args, "c.issue_batch_id", filter.BatchID)
	}
	return s.listCouponGrants(ctx, where, args, page, pageSize)
}

func (s *PaymentCouponService) listCouponGrants(ctx context.Context, where string, args []any, page, pageSize int) ([]UserCoupon, int64, error) {
	total, err := couponOne(ctx, s.client, couponInt64, `SELECT COUNT(*)`+couponGrantFrom+where, args...)
	if err != nil {
		return nil, 0, err
	}
	limit, offset := couponPage(page, pageSize)
	paging := fmt.Sprintf(" ORDER BY c.created_at DESC,c.id DESC LIMIT $%d OFFSET $%d", len(args)+1, len(args)+2)
	items, err := s.selectUserCoupons(ctx, where+paging, append(args, limit, offset)...)
	return items, total, err
}

type AppliedOrderCoupon struct {
	OrderID             int64   `json:"order_id,omitempty"`
	UserID              int64   `json:"user_id,omitempty"`
	UserCouponID        int64   `json:"user_coupon_id"`
	TemplateID          int64   `json:"template_id"`
	CouponCode          string  `json:"coupon_code"`
	CouponName          string  `json:"coupon_name"`
	GrantNote           string  `json:"grant_note"`
	OrderType           string  `json:"order_type"`
	DiscountType        string  `json:"discount_type"`
	DiscountValue       float64 `json:"discount_value"`
	Currency            string  `json:"currency"`
	OriginalOrderAmount float64 `json:"original_order_amount"`
	OriginalPayBase     float64 `json:"original_pay_base"`
	DiscountAmount      float64 `json:"discount_amount"`
	DiscountedPayBase   float64 `json:"discounted_pay_base"`
	CreditBonusUSD      float64 `json:"credit_bonus_usd"`
	Status              string  `json:"status,omitempty"`
}

const orderCouponSelect = `SELECT p.order_id,p.user_id,p.user_coupon_id,p.template_id,p.coupon_code,p.coupon_name,c.grant_note,
	p.order_type,p.discount_type,p.discount_value,p.currency,p.original_order_amount,p.original_pay_base,p.discount_amount,
	p.discounted_pay_base,p.credit_bonus_usd,p.status FROM payment_order_coupons p JOIN user_coupons c ON c.id=p.user_coupon_id`

func scanOrderCoupon(row couponScanner) (AppliedOrderCoupon, error) {
	var p AppliedOrderCoupon
	err := row.Scan(&p.OrderID, &p.UserID, &p.UserCouponID, &p.TemplateID, &p.CouponCode, &p.CouponName, &p.GrantNote,
		&p.OrderType, &p.DiscountType, &p.DiscountValue, &p.Currency, &p.OriginalOrderAmount, &p.OriginalPayBase,
		&p.DiscountAmount, &p.DiscountedPayBase, &p.CreditBonusUSD, &p.Status)
	return p, err
}

func (s *PaymentCouponService) GetOrderCoupon(ctx context.Context, orderID int64) (*AppliedOrderCoupon, error) {
	result, err := couponOne(ctx, s.client, scanOrderCoupon, orderCouponSelect+` WHERE p.order_id=$1`, orderID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func (s *PaymentCouponService) GetOrderCouponMap(ctx context.Context, orderIDs []int64) (map[int64]AppliedOrderCoupon, error) {
	out := make(map[int64]AppliedOrderCoupon)
	for first := 0; first < len(orderIDs); first += 500 {
		ids := orderIDs[first:min(first+500, len(orderIDs))]
		args := make([]any, 0, len(ids))
		for _, id := range ids {
			args = append(args, id)
		}
		items, err := couponQuery(ctx, s.client, scanOrderCoupon, orderCouponSelect+` WHERE p.order_id IN (`+couponPlaceholders(1, len(ids))+`)`, args...)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			out[item.OrderID] = item
		}
	}
	return out, nil
}

func (s *PaymentCouponService) ExpireTimedOutCoupons(ctx context.Context) (int64, error) {
	r, err := s.client.ExecContext(ctx, `UPDATE user_coupons SET status='expired',updated_at=$1 WHERE status='available' AND expires_at <= $1`, time.Now().UTC())
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}
