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
	db, err := sql.Open("postgres", dsn+" search_path="+schema)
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
