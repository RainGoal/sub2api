package service

import (
	"context"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

func TestDeleteCouponTemplateHard(t *testing.T) {
	for _, status := range []string{"never issued", "revoked", "expired", "available", "scheduled"} {
		t.Run(status, func(t *testing.T) {
			ctx := context.Background()
			s := newCouponTestService(t)
			tpl := couponFixtureTemplate(t, s)
			if status != "never issued" {
				user := couponFixtureUser(t, s, "delete@example.com", "active")
				grant := couponFixtureGrant(t, s, tpl.ID, user.ID)
				switch status {
				case "revoked":
					_, err := s.RevokeIssueBatch(ctx, *grant.IssueBatchID, 2, "previous revocation")
					require.NoError(t, err)
				case "expired":
					_, err := s.client.ExecContext(ctx, "UPDATE user_coupons SET expires_at=$1 WHERE id=$2", time.Now().Add(-time.Hour).UTC(), grant.ID)
					require.NoError(t, err)
				case "scheduled":
					_, err := s.client.ExecContext(ctx, "UPDATE user_coupons SET starts_at=$1 WHERE id=$2", time.Now().Add(time.Hour).UTC(), grant.ID)
					require.NoError(t, err)
					current, err := s.GetTemplate(ctx, tpl.ID)
					require.NoError(t, err)
					require.Zero(t, current.Stats.AvailableCount)
					require.EqualValues(t, 1, current.Stats.UnexpiredAvailableCount)
				}
			}
			input := DeleteCouponTemplateInput{}
			var revoked int64
			if status == "available" || status == "scheduled" {
				_, err := s.DeleteTemplate(ctx, tpl.ID, 3, input)
				require.ErrorIs(t, err, errCouponTemplateInUse)
				require.Equal(t, map[string]string{"available_count": "1"}, infraerrors.FromError(err).Metadata)
				input.RevokeAvailable = true
				revoked = 1
			}
			result, err := s.DeleteTemplate(ctx, tpl.ID, 3, input)
			require.NoError(t, err)
			require.Equal(t, &DeleteCouponTemplateResult{ID: tpl.ID, Mode: "hard", RevokedCount: revoked}, result)
			_, err = s.DeleteTemplate(ctx, tpl.ID, 3, input)
			require.ErrorIs(t, err, errCouponTemplateNotFound)
			_, err = s.GetTemplate(ctx, tpl.ID)
			require.ErrorIs(t, err, errCouponTemplateNotFound)
			batches, total, err := s.ListIssueBatches(ctx, tpl.ID, 1, 10)
			require.NoError(t, err)
			require.Empty(t, batches)
			require.Zero(t, total)
			grants, total, err := s.ListTemplateGrants(ctx, tpl.ID, CouponGrantFilter{}, 1, 10)
			require.NoError(t, err)
			require.Empty(t, grants)
			require.Zero(t, total)
			_, err = s.CreateTemplate(ctx, 3, tpl.CouponTemplateInput)
			require.NoError(t, err, "hard deletion releases the coupon code")
		})
	}
}

func TestDeleteCouponTemplatePreservesOrderHistory(t *testing.T) {
	for _, snapshotStatus := range []string{couponOrderConsumed, couponOrderReleased, couponOrderRefundedKept, couponOrderRefundedReturned} {
		t.Run(snapshotStatus, func(t *testing.T) {
			ctx := context.Background()
			s := newCouponTestService(t)
			tpl := couponFixtureTemplate(t, s)
			user := couponFixtureUser(t, s, "order-delete@example.com", "active")
			other := couponFixtureUser(t, s, "unused-delete@example.com", "active")
			input := CouponIssueInput{TargetType: CouponTargetSpecificUsers, UserIDs: []int64{user.ID, other.ID}}
			batch, _, err := s.IssueCoupons(ctx, tpl.ID, 1, input)
			require.NoError(t, err)
			coupons, err := s.ListAvailableCheckoutCoupons(ctx, user.ID)
			require.NoError(t, err)
			require.Len(t, coupons, 1)
			req := CreateOrderRequest{UserID: user.ID, Amount: 100, OrderType: payment.OrderTypeBalance}
			cfg := &PaymentConfig{MaxPendingOrders: 10, BalanceRechargeMultiplier: 1}
			quote, err := quotePaymentCoupon(req, nil, cfg, PaymentInvoiceConfig{}, "CNY", coupons[0])
			require.NoError(t, err)
			payments := PaymentService{entClient: s.client, couponService: s}
			order, err := payments.createOrderInTx(ctx, req, &User{ID: user.ID, Email: user.Email}, nil, cfg,
				quote.orderAmount, quote.limitAmount, 0, quote.payAmount, quote.bonusAmount, nil, nil, quote)
			require.NoError(t, err)

			_, err = s.DeleteTemplate(ctx, tpl.ID, 7, DeleteCouponTemplateInput{RevokeAvailable: true})
			require.ErrorIs(t, err, errCouponTemplateLocked)
			require.Equal(t, map[string]string{"locked_count": "1"}, infraerrors.FromError(err).Metadata)
			available, err := s.ListAvailableCheckoutCoupons(ctx, other.ID)
			require.NoError(t, err)
			require.Len(t, available, 1, "locked coupon blocks the entire deletion")
			require.NoError(t, s.inTx(ctx, func(tx *dbent.Tx) error {
				if snapshotStatus == couponOrderReleased {
					return releaseCouponForOrder(ctx, tx, order.ID)
				}
				if err := consumeCouponForOrder(ctx, tx.Client(), order.ID); err != nil {
					return err
				}
				if snapshotStatus == couponOrderConsumed {
					return nil
				}
				return handleCouponOnRefund(ctx, tx, order.ID, snapshotStatus == couponOrderRefundedReturned)
			}))
			current, err := s.GetTemplate(ctx, tpl.ID)
			require.NoError(t, err)
			require.True(t, current.Stats.HasOrderHistory)
			hasUsedCoupon := snapshotStatus == couponOrderConsumed || snapshotStatus == couponOrderRefundedKept
			expectedRevoked := int64(2)
			if hasUsedCoupon {
				expectedRevoked = 1
			} else {
				require.Zero(t, current.Stats.UsedCount)
			}
			_, err = s.DeleteTemplate(ctx, tpl.ID, 7, DeleteCouponTemplateInput{})
			require.ErrorIs(t, err, errCouponTemplateInUse)
			result, err := s.DeleteTemplate(ctx, tpl.ID, 7, DeleteCouponTemplateInput{RevokeAvailable: true})
			require.NoError(t, err)
			require.Equal(t, &DeleteCouponTemplateResult{ID: tpl.ID, Mode: "soft", RevokedCount: expectedRevoked}, result)

			batches, _, err := s.ListIssueBatches(ctx, tpl.ID, 1, 10)
			require.NoError(t, err)
			require.Len(t, batches, 1)
			require.Equal(t, batch.ID, batches[0].ID)
			require.Equal(t, expectedRevoked, batches[0].RevokedCount)
			require.EqualValues(t, 7, *batches[0].RevokedBy)
			require.NotNil(t, batches[0].RevokedAt)
			grants, _, err := s.ListTemplateGrants(ctx, tpl.ID, CouponGrantFilter{Status: CouponStatusRevoked}, 1, 10)
			require.NoError(t, err)
			require.Len(t, grants, int(expectedRevoked))
			require.Equal(t, "template deleted by admin", grants[0].RevokeReason)
			snapshot, err := s.GetOrderCoupon(ctx, order.ID)
			require.NoError(t, err)
			require.Equal(t, snapshotStatus, snapshot.Status)
			require.Equal(t, tpl.Name, snapshot.CouponName)
			require.EqualValues(t, 10, snapshot.DiscountAmount)
			if hasUsedCoupon {
				used, total, err := s.ListUserCoupons(ctx, user.ID, CouponStatusUsed, 1, 10)
				require.NoError(t, err)
				require.EqualValues(t, 1, total)
				require.Len(t, used, 1)
				require.Equal(t, tpl.Name, used[0].Template.Name)
				require.Equal(t, tpl.DiscountValue, used[0].Template.DiscountValue)
				require.Equal(t, CouponStatusDisabled, used[0].Template.Status)
			}

			items, total, summary, err := s.ListTemplatesFiltered(ctx, CouponTemplateFilter{}, 1, 10)
			require.NoError(t, err)
			require.Empty(t, items)
			require.Zero(t, total)
			require.Zero(t, summary.IssuedCount)
			require.Zero(t, summary.ActiveTemplateCount)
			require.Empty(t, summary.TotalDiscountAmountByCurrency)
			_, err = s.GetTemplate(ctx, tpl.ID)
			require.ErrorIs(t, err, errCouponTemplateNotFound)
			_, err = s.UpdateTemplate(ctx, tpl.ID, tpl.CouponTemplateInput)
			require.ErrorIs(t, err, errCouponTemplateNotFound)
			_, err = s.SetTemplateStatus(ctx, tpl.ID, CouponStatusActive)
			require.ErrorIs(t, err, errCouponTemplateNotFound)
			_, err = s.PreviewIssueCoupons(ctx, tpl.ID, input)
			require.ErrorIs(t, err, errCouponTemplateNotFound)
			_, _, err = s.IssueCoupons(ctx, tpl.ID, 7, input)
			require.ErrorIs(t, err, errCouponTemplateNotFound)
			_, _, err = s.ListIssueCandidates(ctx, tpl.ID, CouponIssueUserFilter{}, 1, 10)
			require.ErrorIs(t, err, errCouponTemplateNotFound)
			_, err = s.DeleteTemplate(ctx, tpl.ID, 7, DeleteCouponTemplateInput{})
			require.ErrorIs(t, err, errCouponTemplateNotFound)

			// A later refund can return a historical coupon. It must not become usable or trigger a notification.
			if snapshotStatus == couponOrderConsumed {
				require.NoError(t, s.inTx(ctx, func(tx *dbent.Tx) error {
					return handleCouponOnRefund(ctx, tx, order.ID, true)
				}))
				checkout, err := s.ListAvailableCheckoutCoupons(ctx, user.ID)
				require.NoError(t, err)
				require.Empty(t, checkout)
				notifications, err := s.ListUnnotifiedCoupons(ctx, user.ID)
				require.NoError(t, err)
				require.Empty(t, notifications)
			}
		})
	}
}
