package migrations

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPaymentCouponsMigration(t *testing.T) {
	raw, err := FS.ReadFile("262_payment_coupons.sql")
	require.NoError(t, err)
	sql := strings.ToLower(string(raw))
	require.Equal(t, 4, strings.Count(sql, "create table if not exists"))
	for _, table := range []string{"payment_coupon_templates", "payment_coupon_issue_batches", "user_coupons", "payment_order_coupons"} {
		require.Contains(t, sql, "create table if not exists "+table+" (")
	}
	for _, fragment := range []string{
		"grant_note varchar(200) not null default ''",
		"notified_at timestamptz",
		"references payment_orders(id) on delete cascade",
		"references user_coupons(id) on delete restrict",
		"references payment_coupon_issue_batches(id) on delete set null",
		"create unique index if not exists uq_user_coupons_batch_user on user_coupons(issue_batch_id, user_id) where issue_batch_id is not null",
		"where status = 'available' and notified_at is null",
	} {
		require.Contains(t, sql, fragment)
	}
	require.NotContains(t, sql, "alter table")
	require.NotContains(t, sql, "promo_code")
}

func TestPaymentCouponFilteredTargetMigration(t *testing.T) {
	raw, err := FS.ReadFile("263_payment_coupon_filtered_target.sql")
	require.NoError(t, err)
	sql := strings.Join(strings.Fields(strings.ToLower(string(raw))), " ")
	require.Equal(t, "alter table payment_coupon_issue_batches "+
		"drop constraint if exists payment_coupon_issue_batches_target_type_check, "+
		"add constraint payment_coupon_issue_batches_target_type_check "+
		"check (target_type in ('specific_users', 'all_active_users', 'filtered_users'));", sql)
}

func TestPaymentCouponTemplateSoftDeleteMigration(t *testing.T) {
	raw, err := FS.ReadFile("264_payment_coupon_template_soft_delete.sql")
	require.NoError(t, err)
	sql := strings.Join(strings.Fields(strings.ToLower(string(raw))), " ")
	require.Equal(t, "alter table payment_coupon_templates add column if not exists deleted_at timestamptz; "+
		"create index if not exists idx_coupon_templates_active_created "+
		"on payment_coupon_templates(status, created_at desc) where deleted_at is null;", sql)
}
