package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"

	"entgo.io/ent/dialect"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
)

const (
	couponOrderConsumed         = "consumed"
	couponOrderReleased         = "released"
	couponOrderRefundedKept     = "refunded_kept"
	couponOrderRefundedReturned = "refunded_returned"
)

func lockCouponInTx(ctx context.Context, tx *dbent.Tx, order *dbent.PaymentOrder, quote *paymentCouponQuote) error {
	p := quote.applied
	if tx.Client().Driver().Dialect() == dialect.Postgres {
		// Acquire the template before writing the grant or its order snapshot.
		const lockSQL = `SELECT id FROM payment_coupon_templates WHERE id=$1 AND status='active' AND deleted_at IS NULL FOR SHARE`
		if _, err := couponOne(ctx, tx, couponInt64, lockSQL, p.TemplateID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrCouponUnavailable
			}
			return fmt.Errorf("lock checkout coupon template: %w", err)
		}
	}
	now := time.Now().UTC()
	result, err := tx.ExecContext(ctx, `UPDATE user_coupons SET status='locked',locked_order_id=$1,locked_at=$2,updated_at=$2
		WHERE id=$3 AND user_id=$4 AND template_id=$5 AND status='available' AND starts_at<=$2
		AND (expires_at IS NULL OR expires_at>$2)
		AND EXISTS (SELECT 1 FROM payment_coupon_templates WHERE id=$5 AND status='active' AND deleted_at IS NULL)`,
		order.ID, now, p.UserCouponID, order.UserID, p.TemplateID)
	if err != nil {
		return fmt.Errorf("lock payment coupon: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrCouponUnavailable
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO payment_order_coupons
		(order_id,user_id,user_coupon_id,template_id,coupon_code,coupon_name,order_type,discount_type,discount_value,currency,
		 original_order_amount,original_pay_base,discount_amount,discounted_pay_base,credit_bonus_usd,created_at,updated_at)
		VALUES (`+couponPlaceholders(1, 15)+`,$16,$16)`,
		order.ID, order.UserID, p.UserCouponID, p.TemplateID, p.CouponCode, p.CouponName, order.OrderType, p.DiscountType, p.DiscountValue, p.Currency,
		p.OriginalOrderAmount, p.OriginalPayBase, p.DiscountAmount, p.DiscountedPayBase, p.CreditBonusUSD, now)
	if err != nil {
		return fmt.Errorf("insert payment order coupon snapshot: %w", err)
	}
	return nil
}

func releaseCouponForOrder(ctx context.Context, db couponDB, orderID int64) error {
	now := time.Now().UTC()
	id, err := couponOne(ctx, db, couponInt64, `UPDATE payment_order_coupons SET status='released',updated_at=$1
		WHERE order_id=$2 AND status='locked' RETURNING user_coupon_id`, now, orderID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `UPDATE user_coupons SET status=CASE WHEN expires_at<=$1 THEN 'expired' ELSE 'available' END,
		locked_order_id=NULL,locked_at=NULL,updated_at=$1 WHERE id=$2 AND status='locked' AND locked_order_id=$3`, now, id, orderID)
	return err
}

func consumeCouponForOrder(ctx context.Context, client *dbent.Client, orderID int64) error {
	now := time.Now().UTC()
	id, err := couponOne(ctx, client, couponInt64, `UPDATE payment_order_coupons SET status='consumed',updated_at=$1
		WHERE order_id=$2 AND status IN ('locked','released') RETURNING user_coupon_id`, now, orderID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	result, err := client.ExecContext(ctx, `UPDATE user_coupons SET status='used',used_order_id=$1,used_at=$2,updated_at=$2,
		locked_order_id=NULL,locked_at=NULL WHERE id=$3 AND ((status='locked' AND locked_order_id=$1)
		OR (status IN ('available','expired') AND locked_order_id IS NULL AND used_order_id IS NULL))`, orderID, now, id)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil || count == 1 {
		return err
	}
	_, err = client.PaymentAuditLog.Create().SetOrderID(strconv.FormatInt(orderID, 10)).
		SetAction("COUPON_CONSUME_CONFLICT_ON_RECOVERY").
		SetDetail(fmt.Sprintf("{%q:%d}", "user_coupon_id", id)).SetOperator("system").Save(ctx)
	return err
}

func handleCouponOnRefund(ctx context.Context, db couponDB, orderID int64, returnCoupon bool) error {
	now := time.Now().UTC()
	id, err := couponOne(ctx, db, couponInt64, `UPDATE payment_order_coupons SET status='refunded_kept',updated_at=$1
		WHERE order_id=$2 AND status='consumed' RETURNING user_coupon_id`, now, orderID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil || !returnCoupon {
		return err
	}
	result, err := db.ExecContext(ctx, `UPDATE user_coupons SET status='available',used_order_id=NULL,used_at=NULL,updated_at=$1
		WHERE id=$2 AND status='used' AND used_order_id=$3 AND (expires_at IS NULL OR expires_at>$1)`, now, id, orderID)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil || count != 1 {
		return err
	}
	_, err = db.ExecContext(ctx, `UPDATE payment_order_coupons SET status='refunded_returned',updated_at=$1 WHERE order_id=$2`, now, orderID)
	return err
}

func (s *PaymentService) changePendingOrderStatus(ctx context.Context, orderID int64, status string) (int, error) {
	update := func(client *dbent.Client) (int, error) {
		return client.PaymentOrder.Update().Where(paymentorder.IDEQ(orderID), paymentorder.StatusEQ(OrderStatusPending)).SetStatus(status).Save(ctx)
	}
	if s.couponService == nil {
		return update(s.entClient)
	}
	var affected int
	err := s.couponService.inTx(ctx, func(tx *dbent.Tx) error {
		var err error
		affected, err = update(tx.Client())
		if err != nil || affected == 0 {
			return err
		}
		return releaseCouponForOrder(ctx, tx, orderID)
	})
	return affected, err
}
