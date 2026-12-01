//go:build unit

package service

import (
	"context"
	"database/sql"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

type refundInvoiceRepository struct {
	PaymentInvoiceRepository
	client *dbent.Client
}

func (r refundInvoiceRepository) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return r.client.QueryContext(ctx, query, args...)
}

func TestInvoiceRefundChecksBeforePreparingAndDuringExecute(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)
	for _, query := range []string{
		"CREATE TABLE invoice_applications (id INTEGER PRIMARY KEY, status TEXT NOT NULL, application_no TEXT NOT NULL)",
		"CREATE TABLE invoice_application_orders (application_id INTEGER, order_id INTEGER, is_active BOOLEAN)",
		"INSERT INTO invoice_applications (id, status, application_no) VALUES (1, 'pending', 'INV-REFUND-1')",
	} {
		_, err := client.ExecContext(ctx, query)
		require.NoError(t, err)
	}
	user, err := client.User.Create().SetEmail("invoice-refund@example.com").SetUsername("invoice-refund").SetPasswordHash("hash").Save(ctx)
	require.NoError(t, err)
	order, err := client.PaymentOrder.Create().SetUserID(user.ID).SetUserEmail(user.Email).SetUserName(user.Username).
		SetAmount(90).SetPayAmount(100).SetFeeRate(0).SetRechargeCode("invoice_refund_order").SetOutTradeNo("invoice_refund_order").
		SetPaymentType(payment.TypeAlipay).SetPaymentTradeNo("").SetOrderType(payment.OrderTypeBalance).
		SetStatus(OrderStatusCompleted).SetExpiresAt(time.Now().Add(time.Hour)).SetPaidAt(time.Now()).
		SetClientIP("127.0.0.1").SetSrcHost("example.com").Save(ctx)
	require.NoError(t, err)
	_, err = client.ExecContext(ctx, "INSERT INTO invoice_application_orders (application_id, order_id, is_active) VALUES (1, $1, TRUE)", order.ID)
	require.NoError(t, err)
	svc := &PaymentService{
		entClient: client, invoiceService: NewPaymentInvoiceService(refundInvoiceRepository{client: client}, nil, nil),
	}
	err = svc.RequestRefund(ctx, order.ID, user.ID, "refund")
	require.Equal(t, "INVOICE_REFUND_BLOCKED", infraerrors.Reason(err))
	_, _, err = svc.PrepareRefund(ctx, order.ID, 0, "", false, false)
	require.Equal(t, "INVOICE_REFUND_BLOCKED", infraerrors.Reason(err))

	_, err = client.ExecContext(ctx, "UPDATE invoice_applications SET status = 'issued' WHERE id = 1")
	require.NoError(t, err)
	plan := &RefundPlan{OrderID: order.ID, Order: order, RefundAmount: order.Amount, GatewayAmount: order.PayAmount}
	_, err = svc.ExecuteRefund(ctx, plan)
	require.Equal(t, "INVOICE_REFUND_BLOCKED", infraerrors.Reason(err))
	require.Equal(t, InvoiceStatusIssued, infraerrors.FromError(err).Metadata["invoice_status"])
	require.Equal(t, "1", infraerrors.FromError(err).Metadata["application_id"])
	require.Equal(t, "INV-REFUND-1", infraerrors.FromError(err).Metadata["application_no"])
	current, err := client.PaymentOrder.Get(ctx, order.ID)
	require.NoError(t, err)
	require.Equal(t, OrderStatusCompleted, current.Status)

	_, err = client.ExecContext(ctx, "UPDATE invoice_applications SET status = 'red_flushed' WHERE id = 1")
	require.NoError(t, err)
	_, err = client.ExecContext(ctx, "UPDATE invoice_application_orders SET is_active = FALSE")
	require.NoError(t, err)
	result, err := svc.ExecuteRefund(ctx, plan)
	require.NoError(t, err)
	require.True(t, result.Success)
	current, err = client.PaymentOrder.Get(ctx, order.ID)
	require.NoError(t, err)
	require.Equal(t, OrderStatusRefunded, current.Status)
}
