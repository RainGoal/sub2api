//go:build unit

package service

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strconv"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/enttest"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func newCouponPostgresMigrationTestService(t *testing.T) *PaymentCouponService {
	t.Helper()
	configuredPort := os.Getenv("COUPON_POSTGRES_TEST_PORT")
	if configuredPort == "" {
		t.Skip("COUPON_POSTGRES_TEST_PORT must identify an isolated PostgreSQL instance on 127.0.0.1")
	}
	port, err := strconv.ParseUint(configuredPort, 10, 16)
	require.NoError(t, err)
	require.Positive(t, port)
	dsn := fmt.Sprintf("host=127.0.0.1 port=%d user=coupon_test dbname=postgres sslmode=disable", port)
	root, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = root.Close() })
	schema := fmt.Sprintf("coupon_migration_%d", time.Now().UnixNano())
	quotedSchema := pq.QuoteIdentifier(schema)
	_, err = root.ExecContext(t.Context(), `CREATE SCHEMA `+quotedSchema)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := root.ExecContext(context.Background(), `DROP SCHEMA `+quotedSchema+` CASCADE`)
		if err != nil {
			t.Errorf("drop temporary coupon schema: %v", err)
		}
	})
	db, err := sql.Open("postgres", dsn+" search_path="+schema+" application_name="+schema)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	client := enttest.NewClient(t, enttest.WithOptions(dbent.Driver(entsql.OpenDB(dialect.Postgres, db))))
	return NewPaymentCouponService(client)
}

func applyCouponPostgresMigration(t *testing.T, s *PaymentCouponService, filename string) {
	t.Helper()
	ddl, err := migrations.FS.ReadFile(filename)
	require.NoError(t, err)
	_, err = s.client.ExecContext(t.Context(), string(ddl))
	require.NoError(t, err)
}

func TestCouponFilteredTargetPostgresMigration(t *testing.T) {
	ctx := t.Context()
	s := newCouponPostgresMigrationTestService(t)
	applyCouponPostgresMigration(t, s, "262_payment_coupons.sql")
	// The current service expects the soft-delete column even on a legacy target schema.
	applyCouponPostgresMigration(t, s, "264_payment_coupon_template_soft_delete.sql")
	tpl := couponFixtureTemplate(t, s)
	manualUser := couponFixtureUser(t, s, "manual@example.com", "active")
	cappedUser := couponFixtureUser(t, s, "capped@example.com", "active")
	manual, _, err := s.IssueCoupons(ctx, tpl.ID, 7, CouponIssueInput{
		TargetType: CouponTargetSpecificUsers, UserIDs: []int64{manualUser.ID}, GrantNote: "Manual grant",
	})
	require.NoError(t, err)
	require.EqualValues(t, 1, manual.IssuedCount)
	all, _, err := s.IssueCoupons(ctx, tpl.ID, 7, CouponIssueInput{
		TargetType: CouponTargetAllActiveUsers, GrantNote: "All active grant",
	})
	require.NoError(t, err)
	require.EqualValues(t, 2, all.RequestedCount)
	require.EqualValues(t, 1, all.IssuedCount)

	const migration = "263_payment_coupon_filtered_target.sql"
	applyCouponPostgresMigration(t, s, migration)
	recipient := couponFixtureUser(t, s, "recipient@example.com", "active")
	excluded := couponFixtureUser(t, s, "excluded@example.com", "active")
	outside := couponFixtureUser(t, s, "outside@example.com", "active")
	group, err := s.client.Group.Create().SetName("Coupon subscribers").SetSubscriptionType("subscription").Save(ctx)
	require.NoError(t, err)
	now := time.Now().UTC()
	for _, id := range []int64{cappedUser.ID, recipient.ID, excluded.ID, outside.ID} {
		_, err = s.client.UserSubscription.Create().SetUserID(id).SetGroupID(group.ID).
			SetStartsAt(now.Add(-time.Hour)).SetExpiresAt(now.Add(time.Hour)).Save(ctx)
		require.NoError(t, err)
	}
	for _, id := range []int64{cappedUser.ID, recipient.ID, excluded.ID} {
		require.NoError(t, s.client.User.UpdateOneID(id).SetRole("admin").Exec(ctx))
	}
	input := CouponIssueInput{
		TargetType: CouponTargetFilteredUsers,
		Filter: &CouponIssueUserFilter{
			Role: "admin", SubscriptionStatus: "active", SubscriptionGroupID: group.ID,
		},
		ExcludeIdentifiers: []string{"EXCLUDED@EXAMPLE.COM"}, GrantNote: "Filtered grant",
	}
	preview, err := s.PreviewIssueCoupons(ctx, tpl.ID, input)
	require.NoError(t, err)
	require.EqualValues(t, 3, preview.RequestedCount)
	require.EqualValues(t, 1, preview.ExcludedCount)
	require.EqualValues(t, 1, preview.MaxPerUserCount)
	require.EqualValues(t, 1, preview.IssuedCount)
	filtered, result, err := s.IssueCoupons(ctx, tpl.ID, 7, input)
	require.NoError(t, err)
	require.Equal(t, preview, result)
	require.Equal(t, CouponTargetFilteredUsers, filtered.TargetType)
	grants, total, err := s.ListTemplateGrants(ctx, tpl.ID, CouponGrantFilter{BatchID: filtered.ID}, 1, 10)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, grants, 1)
	require.Equal(t, recipient.ID, grants[0].UserID)

	applyCouponPostgresMigration(t, s, migration)
	batches, total, err := s.ListIssueBatches(ctx, tpl.ID, 1, 10)
	require.NoError(t, err)
	require.EqualValues(t, 3, total)
	require.ElementsMatch(t, []CouponIssueBatch{*manual, *all, *filtered}, batches)
	constraintCount, err := couponOne(ctx, s.client, couponInt64, `SELECT COUNT(*) FROM pg_constraint
		WHERE contype = 'c' AND conrelid = 'payment_coupon_issue_batches'::regclass`)
	require.NoError(t, err)
	require.EqualValues(t, 1, constraintCount)
	_, err = s.client.ExecContext(ctx, `INSERT INTO payment_coupon_issue_batches (template_id,target_type,issued_by)
		VALUES ($1,'unsupported_target',7)`, tpl.ID)
	var postgresErr *pq.Error
	require.ErrorAs(t, err, &postgresErr)
	require.Equal(t, pq.ErrorCode("23514"), postgresErr.Code)
	require.Equal(t, "payment_coupon_issue_batches_target_type_check", postgresErr.Constraint)
}

func TestCouponTemplateSoftDeletePostgresMigration(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	s := newCouponPostgresMigrationTestService(t)
	chain := []string{
		"262_payment_coupons.sql",
		"263_payment_coupon_filtered_target.sql",
		"264_payment_coupon_template_soft_delete.sql",
	}
	applyCouponPostgresMigration(t, s, chain[0])
	legacyID, err := couponOne(ctx, s.client, couponInt64, `INSERT INTO payment_coupon_templates
		(code,name,scope,discount_type,discount_value) VALUES ('PRE-264','Legacy coupon','all','percent',10) RETURNING id`)
	require.NoError(t, err)
	for _, migration := range chain[1:] {
		applyCouponPostgresMigration(t, s, migration)
	}
	for _, migration := range chain {
		applyCouponPostgresMigration(t, s, migration)
	}
	indexCount, err := couponOne(ctx, s.client, couponInt64, `SELECT COUNT(*) FROM pg_indexes
		WHERE schemaname=current_schema() AND indexname='idx_coupon_templates_active_created'
		AND indexdef LIKE '%WHERE (deleted_at IS NULL)'`)
	require.NoError(t, err)
	require.EqualValues(t, 1, indexCount)

	legacy, err := s.GetTemplate(ctx, legacyID)
	require.NoError(t, err)
	require.Equal(t, "Legacy coupon", legacy.Name)
	hard, err := s.DeleteTemplate(ctx, legacyID, 7, DeleteCouponTemplateInput{})
	require.NoError(t, err)
	require.Equal(t, "hard", hard.Mode)
	remaining, err := couponOne(ctx, s.client, couponInt64, `SELECT COUNT(*) FROM payment_coupon_templates WHERE code=$1`, legacy.Code)
	require.NoError(t, err)
	require.Zero(t, remaining)

	tpl := couponFixtureTemplate(t, s)
	user := couponFixtureUser(t, s, "order-linked@example.com", "active")
	grant := couponFixtureGrant(t, s, tpl.ID, user.ID)
	payments := &PaymentService{entClient: s.client, couponService: s}
	req := CreateOrderRequest{UserID: user.ID, Amount: 100, OrderType: payment.OrderTypeBalance}
	cfg := &PaymentConfig{MaxPendingOrders: 100, BalanceRechargeMultiplier: 1}
	quote, err := quotePaymentCoupon(req, nil, cfg, PaymentInvoiceConfig{}, "CNY", grant)
	require.NoError(t, err)
	order, err := payments.createOrderInTx(ctx, req, &User{ID: user.ID, Email: user.Email}, nil, cfg,
		quote.orderAmount, quote.limitAmount, 0, quote.payAmount, quote.bonusAmount, nil, nil)
	require.NoError(t, err)
	checkout, err := s.client.Tx(ctx)
	require.NoError(t, err)
	defer func() { _ = checkout.Rollback() }()
	require.NoError(t, lockCouponInTx(ctx, checkout, order, quote))

	// Deletion must wait for checkout to commit before counting locked grants.
	deleteResult := make(chan error, 1)
	go func() {
		_, err := s.DeleteTemplate(ctx, tpl.ID, 7, DeleteCouponTemplateInput{RevokeAvailable: true})
		deleteResult <- err
	}()
	require.Eventually(t, func() bool {
		waiting, err := couponOne(ctx, s.client, couponInt64, `SELECT COUNT(*) FROM pg_stat_activity
			WHERE application_name=current_setting('application_name') AND wait_event_type='Lock'
			AND query LIKE '%payment_coupon_templates%FOR UPDATE%'`)
		return err == nil && waiting == 1
	}, 5*time.Second, 20*time.Millisecond)
	require.NoError(t, checkout.Commit())
	require.Equal(t, "COUPON_TEMPLATE_HAS_LOCKED_COUPONS", infraerrors.Reason(<-deleteResult))

	_, err = payments.cancelCore(ctx, order, OrderStatusCancelled, "user", "cancelled")
	require.NoError(t, err)
	before, err := s.GetOrderCoupon(ctx, order.ID)
	require.NoError(t, err)
	require.NotNil(t, before)
	require.Equal(t, couponOrderReleased, before.Status)
	soft, err := s.DeleteTemplate(ctx, tpl.ID, 7, DeleteCouponTemplateInput{RevokeAvailable: true})
	require.NoError(t, err)
	require.Equal(t, "soft", soft.Mode)
	require.EqualValues(t, 1, soft.RevokedCount)
	after, err := s.GetOrderCoupon(ctx, order.ID)
	require.NoError(t, err)
	require.Equal(t, before, after)
	_, err = s.GetTemplate(ctx, tpl.ID)
	require.Equal(t, "COUPON_TEMPLATE_NOT_FOUND", infraerrors.Reason(err))
	batches, total, err := s.ListIssueBatches(ctx, tpl.ID, 1, 10)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, batches, 1)
	require.Equal(t, *grant.IssueBatchID, batches[0].ID)
	require.EqualValues(t, 1, batches[0].RevokedCount)
}
