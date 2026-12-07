//go:build unit

package testutil

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/enttest"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func OpenPaymentCouponTestDB(t *testing.T) *dbent.Client {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	_, err = db.Exec("PRAGMA foreign_keys = ON")
	require.NoError(t, err)
	client := enttest.NewClient(t, enttest.WithOptions(dbent.Driver(entsql.OpenDB(dialect.SQLite, db))))
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	migration, err := migrations.FS.ReadFile("262_payment_coupons.sql")
	require.NoError(t, err)
	sqliteDDL := strings.NewReplacer("BIGSERIAL PRIMARY KEY", "INTEGER PRIMARY KEY AUTOINCREMENT",
		"'[]'::jsonb", "'[]'", "TIMESTAMPTZ", "DATETIME", "NOW()", "CURRENT_TIMESTAMP")
	_, err = db.Exec(sqliteDDL.Replace(string(migration)))
	require.NoError(t, err)
	return client
}

func CreateCouponTestOrder(t *testing.T, client *dbent.Client, user *dbent.User, orderRef string) *dbent.PaymentOrder {
	t.Helper()
	order, err := client.PaymentOrder.Create().SetUserID(user.ID).SetUserEmail(user.Email).SetUserName(user.Username).
		SetAmount(100).SetPayAmount(90).SetFeeRate(0).SetRechargeCode("redeem-" + orderRef).SetOutTradeNo(orderRef).
		SetPaymentType(payment.TypeAlipay).SetPaymentTradeNo("gateway-" + orderRef).SetOrderType(payment.OrderTypeBalance).
		SetStatus(service.OrderStatusCompleted).SetExpiresAt(time.Now().Add(time.Hour)).SetClientIP("127.0.0.1").
		SetSrcHost("example.com").Save(context.Background())
	require.NoError(t, err)
	return order
}

func SeedConsumedOrderCoupon(t *testing.T, client *dbent.Client, order *dbent.PaymentOrder, couponID, templateID int64) {
	t.Helper()
	now := time.Now().UTC()
	_, err := client.ExecContext(context.Background(), `UPDATE user_coupons
		SET status='used', used_order_id=$1, used_at=$2 WHERE id=$3`, order.ID, now, couponID)
	require.NoError(t, err)
	_, err = client.ExecContext(context.Background(), `INSERT INTO payment_order_coupons
		(order_id,user_id,user_coupon_id,template_id,coupon_code,coupon_name,order_type,discount_type,
		discount_value,currency,original_order_amount,original_pay_base,discount_amount,discounted_pay_base,
		status,created_at,updated_at)
		VALUES ($1,$2,$3,$4,$5,'Ten off','balance','fixed_amount',10,'CNY',100,100,10,90,'consumed',$6,$6)`,
		order.ID, order.UserID, couponID, templateID, fmt.Sprintf("TEST-%d", templateID), now)
	require.NoError(t, err)
}
