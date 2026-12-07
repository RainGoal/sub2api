package service

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/enttest"
	"github.com/Wei-Shaw/sub2api/ent/paymentauditlog"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func newCouponTestService(t *testing.T) *PaymentCouponService {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	_, err = db.Exec("PRAGMA foreign_keys=ON")
	require.NoError(t, err)
	client := enttest.NewClient(t, enttest.WithOptions(dbent.Driver(entsql.OpenDB(dialect.SQLite, db))))
	t.Cleanup(func() { _ = client.Close() })
	installSQLiteCouponTables(t, client)
	return NewPaymentCouponService(client)
}

func installSQLiteCouponTables(t *testing.T, client *dbent.Client) {
	t.Helper()
	migration, err := migrations.FS.ReadFile("262_payment_coupons.sql")
	require.NoError(t, err)
	ddl := strings.NewReplacer("BIGSERIAL PRIMARY KEY", "INTEGER PRIMARY KEY AUTOINCREMENT",
		"'[]'::jsonb", "'[]'", "TIMESTAMPTZ", "DATETIME", "NOW()", "CURRENT_TIMESTAMP").Replace(string(migration))
	_, err = client.ExecContext(context.Background(), ddl)
	require.NoError(t, err)
}

func couponFixtureUser(t *testing.T, s *PaymentCouponService, email, status string) *dbent.User {
	t.Helper()
	user, err := s.client.User.Create().SetEmail(email).SetPasswordHash("test").SetStatus(status).Save(context.Background())
	require.NoError(t, err)
	return user
}

func couponFixtureTemplate(t *testing.T, s *PaymentCouponService) *CouponTemplate {
	t.Helper()
	template, err := s.CreateTemplate(context.Background(), 1, CouponTemplateInput{
		Name: "Checkout coupon", Scope: CouponScopeAll, DiscountType: CouponDiscountPercent, DiscountValue: 10,
	})
	require.NoError(t, err)
	require.Regexp(t, `^CPN-[0-9]{8}-[0-9A-F]{6}$`, template.Code)
	return template
}

func couponFixtureGrant(t *testing.T, s *PaymentCouponService, templateID, userID int64) UserCoupon {
	t.Helper()
	ctx := context.Background()
	_, preview, err := s.IssueCoupons(ctx, templateID, 1, CouponIssueInput{
		TargetType: CouponTargetSpecificUsers, UserIDs: []int64{userID}, GrantNote: " thank you ",
	})
	require.NoError(t, err)
	require.EqualValues(t, 1, preview.IssuedCount)
	coupons, err := s.ListAvailableCheckoutCoupons(ctx, userID)
	require.NoError(t, err)
	require.Len(t, coupons, 1)
	return coupons[0]
}

func TestCouponTemplatesAndIssue(t *testing.T) {
	ctx := context.Background()
	s := newCouponTestService(t)
	tpl := couponFixtureTemplate(t, s)
	active := couponFixtureUser(t, s, "alice@example.com", "active")
	inactive := couponFixtureUser(t, s, "old@example.com", "disabled")
	other := couponFixtureUser(t, s, "bob@example.com", "active")
	third := couponFixtureUser(t, s, "charlie@example.com", "active")
	softDeleted := couponFixtureUser(t, s, "deleted@example.com", "active")
	require.NoError(t, s.client.User.UpdateOneID(softDeleted.ID).SetDeletedAt(time.Now()).Exec(ctx))

	bad := tpl.CouponTemplateInput
	bad.Currency, bad.DiscountType = CouponCurrencyAny, CouponDiscountFixedAmount
	_, err := s.UpdateTemplate(ctx, tpl.ID, bad)
	require.ErrorIs(t, err, errCouponInvalidTemplate)
	bad = tpl.CouponTemplateInput
	bad.Currency, bad.MinOrderAmount = CouponCurrencyAny, 1
	_, err = s.UpdateTemplate(ctx, tpl.ID, bad)
	require.ErrorIs(t, err, errCouponInvalidTemplate)
	bad = tpl.CouponTemplateInput
	bad.DiscountValue = 12.345
	_, err = s.UpdateTemplate(ctx, tpl.ID, bad)
	require.ErrorIs(t, err, errCouponInvalidTemplate)
	bad = tpl.CouponTemplateInput
	bad.Scope, bad.PlanIDs = CouponScopeSubscription, []int64{999}
	_, err = s.UpdateTemplate(ctx, tpl.ID, bad)
	require.ErrorIs(t, err, errCouponInvalidTemplate)

	input := CouponIssueInput{TargetType: CouponTargetSpecificUsers, UserIDs: []int64{active.ID, inactive.ID},
		Identifiers: []string{" ALICE@example.com ", fmt.Sprint(active.ID), "missing@example.com"}, GrantNote: strings.Repeat("券", 201)}
	_, err = s.PreviewIssueCoupons(ctx, tpl.ID, input)
	require.ErrorIs(t, err, errCouponInvalidIssue)
	input.GrantNote = " " + strings.Repeat("券", 200) + " "
	input.Remark = "internal"
	preview, err := s.PreviewIssueCoupons(ctx, tpl.ID, input)
	require.NoError(t, err)
	require.EqualValues(t, 3, preview.RequestedCount)
	require.EqualValues(t, 1, preview.IssuedCount)
	require.EqualValues(t, 1, preview.InactiveCount)
	require.Equal(t, []string{"missing@example.com"}, preview.MissingIdentifiers)
	batch, actual, err := s.IssueCoupons(ctx, tpl.ID, 7, input)
	require.NoError(t, err)
	require.Equal(t, preview, actual)
	require.Equal(t, strings.TrimSpace(input.GrantNote), batch.GrantNote)
	require.Equal(t, "internal", batch.Remark)
	_, duplicate, err := s.IssueCoupons(ctx, tpl.ID, 7, input)
	require.NoError(t, err)
	require.Zero(t, duplicate.IssuedCount)
	require.EqualValues(t, 1, duplicate.MaxPerUserCount)

	change := tpl.CouponTemplateInput
	change.DiscountValue = 20
	_, err = s.UpdateTemplate(ctx, tpl.ID, change)
	require.ErrorIs(t, err, errCouponRulesImmutable)
	change = tpl.CouponTemplateInput
	change.Name, change.Description = "renamed", "editable"
	_, err = s.UpdateTemplate(ctx, tpl.ID, change)
	require.NoError(t, err)

	batch, actual, err = s.IssueCoupons(ctx, tpl.ID, 7, CouponIssueInput{TargetType: CouponTargetAllActiveUsers, GrantNote: "all"})
	require.NoError(t, err)
	require.EqualValues(t, 3, actual.RequestedCount)
	require.EqualValues(t, 2, actual.IssuedCount)
	require.EqualValues(t, 1, actual.MaxPerUserCount)
	grants, total, err := s.ListTemplateGrants(ctx, tpl.ID, CouponGrantFilter{BatchID: batch.ID, UserEmail: "BOB@example.com", Status: CouponStatusAvailable}, 1, 10)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, grants, 1)
	require.Equal(t, "all", grants[0].GrantNote)
	require.Equal(t, other.ID, grants[0].UserID)
	_, err = s.client.ExecContext(ctx, `UPDATE user_coupons SET status='locked' WHERE id=$1`, grants[0].ID)
	require.NoError(t, err)
	thirdCoupons, err := s.ListAvailableCheckoutCoupons(ctx, third.ID)
	require.NoError(t, err)
	require.Len(t, thirdCoupons, 1)
	_, err = s.client.ExecContext(ctx, `UPDATE user_coupons SET status='used' WHERE id=$1`, thirdCoupons[0].ID)
	require.NoError(t, err)
	batch, err = s.RevokeIssueBatch(ctx, batch.ID, 7, "recall")
	require.NoError(t, err)
	require.Zero(t, batch.RevokedCount)
	grants, _, err = s.ListTemplateGrants(ctx, tpl.ID, CouponGrantFilter{BatchID: batch.ID}, 1, 10)
	require.NoError(t, err)
	require.Len(t, grants, 2)
	statuses := []string{grants[0].Status, grants[1].Status}
	require.ElementsMatch(t, []string{CouponStatusUsed, CouponStatusLocked}, statuses)
	templates, number, overall, err := s.ListTemplates(ctx, "active", 1, 10)
	require.NoError(t, err)
	require.EqualValues(t, 1, number)
	require.EqualValues(t, 3, overall.IssuedCount)
	require.EqualValues(t, 1, templates[0].Stats.UsedCount)
	batches, count, err := s.ListIssueBatches(ctx, tpl.ID, 1, 10)
	require.NoError(t, err)
	require.Len(t, batches, 3)
	require.EqualValues(t, 3, count)
}

func TestCouponNotificationsAndExpiry(t *testing.T) {
	ctx := context.Background()
	s := newCouponTestService(t)
	tpl := couponFixtureTemplate(t, s)
	alice := couponFixtureUser(t, s, "alice@example.com", "active")
	bob := couponFixtureUser(t, s, "bob@example.com", "active")
	a := couponFixtureGrant(t, s, tpl.ID, alice.ID)
	b := couponFixtureGrant(t, s, tpl.ID, bob.ID)
	got, err := s.ListUnnotifiedCoupons(ctx, alice.ID)
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.Equal(t, "thank you", got[0].GrantNote)
	require.NoError(t, s.AckNotifiedCoupons(ctx, alice.ID, []int64{a.ID, b.ID}))
	got, err = s.ListUnnotifiedCoupons(ctx, alice.ID)
	require.NoError(t, err)
	require.Empty(t, got)
	got, err = s.ListUnnotifiedCoupons(ctx, bob.ID)
	require.NoError(t, err)
	require.Len(t, got, 1)
	_, err = s.client.ExecContext(ctx, `UPDATE user_coupons SET expires_at=$1 WHERE id=$2`, time.Now().UTC().Add(-time.Minute), b.ID)
	require.NoError(t, err)
	got, total, err := s.ListUserCoupons(ctx, bob.ID, CouponStatusExpired, 1, 10)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Equal(t, CouponStatusExpired, got[0].Status)
	count, err := s.ExpireTimedOutCoupons(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
	batch, err := s.RevokeIssueBatch(ctx, *a.IssueBatchID, 7, "recall")
	require.NoError(t, err)
	require.EqualValues(t, 1, batch.RevokedCount)
	batch, err = s.RevokeIssueBatch(ctx, batch.ID, 7, "retry")
	require.NoError(t, err)
	require.EqualValues(t, 1, batch.RevokedCount)
}

func TestCouponOrderLifecycle(t *testing.T) {
	ctx := context.Background()
	coupons := newCouponTestService(t)
	user := couponFixtureUser(t, coupons, "order@example.com", "active")
	coupon := couponFixtureGrant(t, coupons, couponFixtureTemplate(t, coupons).ID, user.ID)
	s := &PaymentService{entClient: coupons.client, couponService: coupons}
	s.redeemService = &RedeemService{redeemRepo: couponTestRedeemRepo{client: coupons.client}}
	req := CreateOrderRequest{UserID: user.ID, Amount: 100, OrderType: payment.OrderTypeBalance}
	cfg := &PaymentConfig{MaxPendingOrders: 100, BalanceRechargeMultiplier: 1}
	quote, err := quotePaymentCoupon(req, nil, cfg, PaymentInvoiceConfig{}, "CNY", coupon)
	require.NoError(t, err)
	create := func() (*dbent.PaymentOrder, error) {
		return s.createOrderInTx(ctx, req, &User{ID: user.ID, Email: user.Email}, nil, cfg,
			quote.orderAmount, quote.limitAmount, 0, quote.payAmount, quote.bonusAmount, nil, nil, quote)
	}
	type result struct {
		order *dbent.PaymentOrder
		err   error
	}
	start := make(chan struct{})
	results := make(chan result, 8)
	var group sync.WaitGroup
	for range cap(results) {
		group.Go(func() {
			<-start
			order, err := create()
			results <- result{order, err}
		})
	}
	close(start)
	group.Wait()
	close(results)
	var first *dbent.PaymentOrder
	for result := range results {
		if result.err != nil {
			require.ErrorIs(t, result.err, ErrCouponUnavailable)
			continue
		}
		require.Nil(t, first)
		first = result.order
	}
	require.NotNil(t, first)
	orders, err := coupons.client.PaymentOrder.Query().Count(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, orders)
	mapping, err := coupons.GetOrderCouponMap(ctx, []int64{first.ID, 999})
	require.NoError(t, err)
	require.Len(t, mapping, 1)
	require.Equal(t, "thank you", mapping[first.ID].GrantNote)

	_, err = s.cancelCore(ctx, first, OrderStatusCancelled, "user", "cancelled")
	require.NoError(t, err)
	second, err := create()
	require.NoError(t, err)
	// A paid callback can recover the first order after its released coupon was locked by the second.
	require.NoError(t, s.toPaid(ctx, first, "first", first.PayAmount, "test"))
	persisted, err := coupons.client.PaymentOrder.Get(ctx, first.ID)
	require.NoError(t, err)
	require.Equal(t, OrderStatusCompleted, persisted.Status)
	actions, err := coupons.client.PaymentAuditLog.Query().Where(paymentauditlog.ActionEQ("COUPON_CONSUME_CONFLICT_ON_RECOVERY")).Count(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, actions)
	snapshot, err := coupons.GetOrderCoupon(ctx, first.ID)
	require.NoError(t, err)
	require.Equal(t, couponOrderConsumed, snapshot.Status)
	_, err = s.cancelCore(ctx, second, OrderStatusExpired, "system", "expired")
	require.NoError(t, err)
	require.NoError(t, s.toPaid(ctx, second, "second", second.PayAmount, "test"))
	got, _, err := coupons.ListUserCoupons(ctx, user.ID, CouponStatusUsed, 1, 10)
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.Equal(t, second.ID, *got[0].UsedOrderID)
	require.Equal(t, second.OutTradeNo, got[0].UsedOutTradeNo)
	require.EqualValues(t, 10, got[0].UsedDiscountAmount)
	require.EqualValues(t, 90, paymentOrderAmountWithoutBonus(second))

	for _, tc := range []struct {
		order        *dbent.PaymentOrder
		returnCoupon bool
		status       string
	}{
		{first, false, couponOrderRefundedKept}, {second, true, couponOrderRefundedReturned},
	} {
		_, err = s.markRefundOk(ctx, &RefundPlan{OrderID: tc.order.ID, Order: tc.order, RefundAmount: tc.order.Amount, ReturnCoupon: tc.returnCoupon})
		require.NoError(t, err)
		snapshot, err = coupons.GetOrderCoupon(ctx, tc.order.ID)
		require.NoError(t, err)
		require.Equal(t, tc.status, snapshot.Status)
	}
	third, err := create()
	require.NoError(t, err)
	_, err = s.changePendingOrderStatus(ctx, third.ID, OrderStatusFailed)
	require.NoError(t, err)
	got, err = coupons.ListAvailableCheckoutCoupons(ctx, user.ID)
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.NoError(t, s.toPaid(ctx, third, "late-gateway-confirmation", third.PayAmount, "test"))
	snapshot, err = coupons.GetOrderCoupon(ctx, third.ID)
	require.NoError(t, err)
	require.Equal(t, couponOrderConsumed, snapshot.Status)
	snapshot, err = coupons.GetOrderCoupon(ctx, -1)
	require.NoError(t, err)
	require.Nil(t, snapshot)
	require.Equal(t, 409, infraerrors.Code(ErrCouponUnavailable))
}

type couponTestRedeemRepo struct {
	RedeemCodeRepository
	client *dbent.Client
}

func (r couponTestRedeemRepo) GetByCode(ctx context.Context, code string) (*RedeemCode, error) {
	order, err := r.client.PaymentOrder.Query().Where(paymentorder.RechargeCodeEQ(code)).Only(ctx)
	if err != nil {
		return nil, err
	}
	// The recharge was already credited, so a retry only completes the order.
	return &RedeemCode{Code: code, Type: RedeemTypeBalance, Value: order.Amount, Status: StatusUsed, UsedBy: &order.UserID}, nil
}

func TestCouponCreateOrderReleasesAfterGatewayFailure(t *testing.T) {
	ctx := context.Background()
	coupons := newCouponTestService(t)
	user := couponFixtureUser(t, coupons, "gateway@example.com", "active")
	coupon := couponFixtureGrant(t, coupons, couponFixtureTemplate(t, coupons).ID, user.ID)
	var attempts atomic.Int32
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/mapi.php" || r.FormValue("money") != "90.00" {
			t.Errorf("unexpected provider request %s, amount %s", r.URL.Path, r.FormValue("money"))
		}
		if attempts.Add(1) == 1 {
			_, _ = w.Write([]byte(`{"code":-1,"msg":"declined"}`))
			return
		}
		_, _ = w.Write([]byte(`{"code":1,"trade_no":"coupon-trade","payurl":"/checkout"}`))
	}))
	defer gateway.Close()
	settings := &paymentConfigSettingRepoStub{values: map[string]string{SettingPaymentEnabled: "true"}}
	s := &PaymentService{
		entClient: coupons.client, couponService: coupons,
		configService: NewPaymentConfigService(coupons.client, settings, nil),
		userRepo:      couponTestUserRepo{user: User{ID: user.ID, Email: user.Email, Status: user.Status}},
		loadBalancer: couponGatewayTestBalancer{selection: payment.InstanceSelection{
			InstanceID: "1", ProviderKey: payment.TypeEasyPay, SupportedTypes: payment.TypeAlipay,
			Config: map[string]string{"pid": "test", "pkey": "test", "apiBase": gateway.URL,
				"notifyUrl": gateway.URL + "/notify", "returnUrl": gateway.URL + "/result"},
		}},
	}
	req := CreateOrderRequest{UserID: user.ID, Amount: 100, PaymentType: payment.TypeAlipay, UserCouponID: coupon.ID}
	_, err := s.CreateOrder(ctx, req)
	require.Error(t, err)
	failed, err := coupons.client.PaymentOrder.Query().Only(ctx)
	require.NoError(t, err)
	require.Equal(t, OrderStatusFailed, failed.Status)
	snapshot, err := coupons.GetOrderCoupon(ctx, failed.ID)
	require.NoError(t, err)
	require.Equal(t, couponOrderReleased, snapshot.Status)
	available, err := coupons.ListAvailableCheckoutCoupons(ctx, user.ID)
	require.NoError(t, err)
	require.Len(t, available, 1)

	response, err := s.CreateOrder(ctx, req)
	require.NoError(t, err)
	require.EqualValues(t, 2, attempts.Load())
	require.EqualValues(t, 90, response.PayAmount)
	require.EqualValues(t, 100, response.OriginalPayAmount)
	require.EqualValues(t, 10, response.DiscountAmount)
	require.Equal(t, coupon.ID, response.AppliedCoupon.UserCouponID)
	_, err = s.CreateOrder(ctx, req)
	require.ErrorIs(t, err, ErrCouponAlreadyLocked)
	require.EqualValues(t, 2, attempts.Load())
}

type couponTestUserRepo struct {
	UserRepository
	user User
}

func (r couponTestUserRepo) GetByID(context.Context, int64) (*User, error) {
	return &r.user, nil
}

type couponGatewayTestBalancer struct {
	payment.LoadBalancer
	selection payment.InstanceSelection
}

func (b couponGatewayTestBalancer) SelectInstance(context.Context, string, payment.PaymentType, payment.Strategy, float64) (*payment.InstanceSelection, error) {
	return &b.selection, nil
}
