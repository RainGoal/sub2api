//go:build integration

package repository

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
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func TestPaymentInvoicePostgresLifecycle(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db := newInvoiceTestDatabase(t, ctx)
	repo := NewPaymentInvoiceRepository(db)
	notifications := &invoiceTestNotifier{}
	inv := service.NewPaymentInvoiceService(repo, service.NewPaymentInvoiceConfigService(nil, nil, nil), notifications)
	page := pagination.DefaultPagination()
	_, err := db.ExecContext(ctx, `INSERT INTO users VALUES (1,'owner@example.com'), (2,'other@example.com');
INSERT INTO payment_provider_instances VALUES (1, 'Invoice EasyPay');
INSERT INTO payment_orders (id, user_id, status, out_trade_no, pay_amount, payment_type, provider_instance_id, paid_at) VALUES
  (1,1,'COMPLETED','R1',0.10,'alipay','1',NOW()), (2,1,'COMPLETED','S1',0.20,'alipay','1',NOW()),
  (3,1,'COMPLETED','R2',25,'alipay','1',NOW()), (4,1,'PAID','R3',36,'alipay','1',NOW()),
  (5,2,'COMPLETED','R4',47,'alipay','1',NOW()), (6,1,'REFUND_PENDING','R5',60,'alipay','1',NOW()),
  (7,1,'REFUND_FAILED','R6',61,'alipay','1',NOW());
INSERT INTO payment_order_invoices (order_id, user_id, order_type, invoice_type, tax_rate, invoice_amount_cny) VALUES
  (1,1,'balance','normal',6,0.10), (2,1,'subscription','normal',3,0.20), (3,1,'balance','special',8,25),
  (4,1,'balance','normal',6,36), (5,2,'balance','normal',6,47), (6,1,'balance','normal',6,60), (7,1,'balance','normal',6,61);`)
	require.NoError(t, err)

	fields := service.InvoiceTitleFields{TitleType: "company", TitleName: "Invoice Test Company", TaxID: "123456789ABCDEFGHI", ReceiverEmail: "receiver@example.com"}
	title, err := inv.CreateTitle(ctx, 1, service.InvoiceTitleInput{InvoiceType: "normal", InvoiceTitleFields: fields, IsDefault: true})
	require.NoError(t, err)
	otherFields := fields
	otherFields.TitleName = "Other Company"
	otherTitle, err := inv.CreateTitle(ctx, 1, service.InvoiceTitleInput{InvoiceType: "normal", InvoiceTitleFields: otherFields, IsDefault: true})
	require.NoError(t, err)
	specialTitle, err := inv.CreateTitle(ctx, 1, service.InvoiceTitleInput{InvoiceType: "special", InvoiceTitleFields: fields, IsDefault: true})
	require.NoError(t, err)
	titles, err := inv.ListTitles(ctx, 1)
	require.NoError(t, err)
	require.Len(t, titles, 3)
	defaults := make(map[int64]bool, len(titles))
	for _, saved := range titles {
		defaults[saved.ID] = saved.IsDefault
	}
	require.True(t, defaults[otherTitle.ID])
	require.True(t, defaults[specialTitle.ID])
	require.False(t, defaults[title.ID])
	require.ErrorIs(t, inv.DeleteTitle(ctx, 2, title.ID), service.ErrInvoiceTitleNotFound)

	orders, total, err := inv.ListOrders(ctx, 1, service.InvoiceOrderFilter{}, page)
	require.NoError(t, err)
	require.EqualValues(t, 5, total)
	require.Len(t, orders, 5)
	orders, total, err = inv.ListOrders(ctx, 1, service.InvoiceOrderFilter{InvoiceType: "normal", InvoiceStatus: "available", OrderType: "subscription"}, page)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.EqualValues(t, 2, orders[0].OrderID)
	require.Empty(t, orders[0].ProviderName)

	for _, cases := range []struct {
		ids      []int64
		err      error
		orderIDs string
	}{
		{[]int64{1, 3}, service.ErrInvoiceOrdersTypeMismatch, "3"},
		{[]int64{3}, service.ErrInvoiceOrdersTypeMismatch, "3"},
		{[]int64{1, 4}, service.ErrInvoiceOrderUnavailable, "4"},
		{[]int64{1, 5}, service.ErrInvoiceOrderUnavailable, "5"},
		{[]int64{99, 6}, service.ErrInvoiceOrderUnavailable, "6,99"},
	} {
		_, err := inv.SubmitApplication(ctx, 1, "", service.InvoiceApplicationInput{OrderIDs: cases.ids, TitleID: title.ID})
		require.ErrorIs(t, err, cases.err)
		require.Equal(t, cases.orderIDs, infraerrors.FromError(err).Metadata["order_ids"])
	}
	_, err = inv.SubmitApplication(ctx, 1, "", service.InvoiceApplicationInput{OrderIDs: []int64{3, 1}, InvoiceTitleFields: fields})
	require.ErrorIs(t, err, service.ErrInvoiceOrdersTypeMismatch)
	require.Equal(t, "1,3", infraerrors.FromError(err).Metadata["order_ids"])

	// Overlapping transactions lock in the same order even when requests list orders differently.
	type submission struct {
		app *service.InvoiceApplication
		err error
	}
	results := make(chan submission, 2)
	start := make(chan struct{})
	for _, ids := range [][]int64{{1, 2}, {2, 1}} {
		go func(ids []int64) {
			<-start
			app, err := inv.SubmitApplication(ctx, 1, "", service.InvoiceApplicationInput{OrderIDs: ids, TitleID: title.ID})
			results <- submission{app: app, err: err}
		}(ids)
	}
	close(start)
	first, second := <-results, <-results
	if first.err != nil {
		first, second = second, first
	}
	require.NoError(t, first.err)
	require.ErrorIs(t, second.err, service.ErrInvoiceOrderOccupied)
	require.Equal(t, "1,2", infraerrors.FromError(second.err).Metadata["order_ids"])
	app := first.app
	require.Equal(t, 0.30, app.TotalAmountCNY)
	require.Len(t, app.Orders, 2)
	require.Empty(t, app.Orders[0].ProviderName)
	require.Equal(t, "owner@example.com", app.UserEmail)
	_, err = db.ExecContext(ctx, `INSERT INTO invoice_application_orders (application_id, order_id, invoice_amount_cny) VALUES ($1, 1, 0.10)`, app.ID)
	var duplicate *pq.Error
	require.ErrorAs(t, err, &duplicate)
	require.Equal(t, "uq_invoice_app_orders_active_order", duplicate.Constraint)
	_, err = inv.GetApplication(ctx, 2, app.ID)
	require.ErrorIs(t, err, service.ErrInvoiceApplicationNotFound)
	require.NoError(t, inv.DeleteTitle(ctx, 1, title.ID))
	loaded, err := inv.GetApplication(ctx, 1, app.ID)
	require.NoError(t, err)
	require.Equal(t, fields, loaded.InvoiceTitleFields)
	refundErr := infoForInvoiceRefund(t, inv.CheckOrderRefundAllowed(ctx, 1))
	require.Equal(t, app.ApplicationNo, refundErr["application_no"])
	require.Equal(t, fmt.Sprint(app.ID), refundErr["application_id"])
	require.Equal(t, service.InvoiceStatusPending, refundErr["invoice_status"])

	revised, err := inv.RequestApplicationRevision(ctx, 9, app.ID, "Update bank information")
	require.NoError(t, err)
	require.Equal(t, service.InvoiceStatusRevisionRequired, revised.Status)
	require.Equal(t, []string{fields.ReceiverEmail}, notifications.revision)
	require.True(t, revised.Orders[0].IsActive)
	resubmitted, err := inv.ReviseApplication(ctx, 1, app.ID, service.InvoiceApplicationInput{TitleID: otherTitle.ID})
	require.NoError(t, err)
	require.Equal(t, otherFields.TitleName, resubmitted.TitleName)
	require.Equal(t, service.InvoiceStatusPending, resubmitted.Status)
	require.Empty(t, resubmitted.RevisionReason)

	withdrawn, err := inv.CancelApplication(ctx, 1, app.ID)
	require.NoError(t, err)
	require.Equal(t, service.InvoiceStatusCancelled, withdrawn.Status)
	require.False(t, withdrawn.Orders[0].IsActive)
	require.False(t, withdrawn.Orders[1].IsActive)
	require.NoError(t, inv.CheckOrderRefundAllowed(ctx, 1))
	orders, total, err = inv.ListOrders(ctx, 1, service.InvoiceOrderFilter{InvoiceStatus: "available", InvoiceType: "normal"}, page)
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.Len(t, orders, 2)

	app, err = inv.SubmitApplication(ctx, 1, "", service.InvoiceApplicationInput{OrderIDs: []int64{1, 2}, TitleID: otherTitle.ID})
	require.NoError(t, err)
	processing, err := inv.AcceptApplication(ctx, 9, app.ID)
	require.NoError(t, err)
	require.Equal(t, service.InvoiceStatusProcessing, processing.Status)
	require.Equal(t, "Invoice EasyPay", processing.Orders[0].ProviderName)
	_, err = inv.CancelApplication(ctx, 1, app.ID)
	require.ErrorIs(t, err, service.ErrInvoiceInvalidStatus)
	fileExpiry := time.Now().Add(-time.Minute)
	storage := service.InvoiceFileStorage{
		Source: service.InvoiceStorageCustom, Bucket: "invoice-test", Endpoint: "https://s3.example.com",
		Region: "auto", ForcePathStyle: true,
	}
	require.NoError(t, inv.SaveApplicationFile(ctx, app.ID, service.InvoiceFile{
		ObjectKey: "invoices/preissued.pdf", Name: "secret.pdf", UploadedAt: fileExpiry.Add(-time.Hour), ExpiresAt: &fileExpiry, Storage: storage,
	}))
	loaded, err = inv.GetApplication(ctx, 1, app.ID)
	require.NoError(t, err)
	require.Empty(t, loaded.ObjectKey)
	issued, err := inv.IssueApplication(ctx, 9, app.ID, service.InvoiceIssueInput{InvoiceNumber: "FAC-123", AdminRemark: "finance"})
	require.NoError(t, err)
	require.Equal(t, service.InvoiceStatusIssued, issued.Status)
	require.NotNil(t, issued.IssuedAt)
	require.Equal(t, []string{fields.ReceiverEmail}, notifications.issued)
	external := "https://invoice.example.com/pdf"
	updated, err := inv.IssueApplication(ctx, 9, app.ID, service.InvoiceIssueInput{ExternalURL: &external})
	require.NoError(t, err)
	require.Equal(t, issued.IssuedAt, updated.IssuedAt)
	require.Equal(t, issued.InvoiceNumber, updated.InvoiceNumber)
	require.Equal(t, issued.AdminRemark, updated.AdminRemark)
	require.Len(t, notifications.issued, 1)
	loaded, err = inv.GetApplication(ctx, 1, app.ID)
	require.NoError(t, err)
	require.Empty(t, loaded.AdminRemark)
	require.Nil(t, loaded.ProcessedBy)
	require.Equal(t, storage, loaded.Storage)
	require.True(t, loaded.FileExpired)
	require.True(t, loaded.HasExternalURL)
	require.Equal(t, "INVOICE_REFUND_BLOCKED", infraerrors.Reason(inv.CheckOrderRefundAllowed(ctx, 1)))

	counts, err := inv.CountApplicationsByStatus(ctx, service.InvoiceApplicationFilter{UserEmail: "OWNER@", TitleName: "123456789ABC"})
	require.NoError(t, err)
	require.EqualValues(t, 1, counts[service.InvoiceStatusIssued])
	require.EqualValues(t, 1, counts[service.InvoiceStatusCancelled])
	listed, total, err := inv.ListApplications(ctx, 0, service.InvoiceApplicationFilter{Status: "issued", ApplicationNo: app.ApplicationNo}, page)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, listed, 1)

	redFlushed, err := inv.RedFlushApplication(ctx, 9, app.ID, "Refund settlement")
	require.NoError(t, err)
	require.Equal(t, service.InvoiceStatusRedFlushed, redFlushed.Status)
	require.NotNil(t, redFlushed.RedFlushedAt)
	require.False(t, redFlushed.Orders[0].IsActive)
	require.NoError(t, inv.CheckOrderRefundAllowed(ctx, 1))
	require.ErrorIs(t, inv.SaveApplicationFile(ctx, app.ID, service.InvoiceFile{}), service.ErrInvoiceInvalidStatus)
	_, err = db.ExecContext(ctx, `UPDATE payment_orders SET status='REFUNDED' WHERE id=1`)
	require.NoError(t, err)
	orders, _, err = inv.ListOrders(ctx, 1, service.InvoiceOrderFilter{InvoiceStatus: "refunded"}, page)
	require.NoError(t, err)
	require.Len(t, orders, 3)

	// A submission that starts while a refund claim is uncommitted must wait
	// for the order lock and validate the committed refund status afterward.
	refund, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = refund.Rollback() }()
	_, err = refund.ExecContext(ctx, `UPDATE payment_orders SET status='REFUND_REQUESTED' WHERE id=2`)
	require.NoError(t, err)
	require.NoError(t, inv.CheckOrderRefundAllowed(ctx, 2))
	go func() {
		app, err := inv.SubmitApplication(ctx, 1, "", service.InvoiceApplicationInput{OrderIDs: []int64{2}, TitleID: otherTitle.ID})
		results <- submission{app: app, err: err}
	}()
	waitForInvoiceSQLLock(t, ctx, db, "%FOR UPDATE OF o%")
	require.NoError(t, refund.Commit())
	blocked := <-results
	require.ErrorIs(t, blocked.err, service.ErrInvoiceOrderUnavailable)

	// Pause a real submission after it has linked the order, before commit.
	// A real refund executing concurrently must see the committed link after waiting.
	gate, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = gate.Rollback() }()
	_, err = gate.ExecContext(ctx, `SELECT pg_advisory_xact_lock(917403)`)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `CREATE FUNCTION pause_invoice_test_submission() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  PERFORM pg_advisory_xact_lock(917403);
  RETURN NEW;
END;
$$;
CREATE TRIGGER pause_invoice_test_submission AFTER INSERT ON invoice_application_orders
FOR EACH ROW EXECUTE FUNCTION pause_invoice_test_submission();`)
	require.NoError(t, err)
	go func() {
		app, err := inv.SubmitApplication(ctx, 1, "", service.InvoiceApplicationInput{OrderIDs: []int64{3}, TitleID: specialTitle.ID})
		results <- submission{app: app, err: err}
	}()
	waitForInvoiceSQLLock(t, ctx, db, "%INSERT INTO invoice_application_orders%")
	entClient := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	payment := service.ProvidePaymentService(entClient, nil, nil, nil, nil, nil, nil, nil, nil, nil, inv, nil)
	refundResult := make(chan error, 1)
	go func() {
		_, err := payment.ExecuteRefund(ctx, &service.RefundPlan{OrderID: 3, Order: &dbent.PaymentOrder{ID: 3, Status: service.OrderStatusCompleted}})
		refundResult <- err
	}()
	waitForInvoiceSQLLock(t, ctx, db, `%UPDATE "payment_orders"%`)
	require.NoError(t, gate.Commit())
	created := <-results
	require.NoError(t, created.err)
	refundErr = infoForInvoiceRefund(t, <-refundResult)
	require.Equal(t, created.app.ApplicationNo, refundErr["application_no"])
	var status string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT status FROM payment_orders WHERE id = 3`).Scan(&status))
	require.Equal(t, service.OrderStatusCompleted, status)
}

func waitForInvoiceSQLLock(t *testing.T, ctx context.Context, db *sql.DB, pattern string) {
	t.Helper()
	require.Eventually(t, func() bool {
		var waiting bool
		err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE application_name = current_setting('application_name')
AND wait_event_type = 'Lock' AND query LIKE $1)`, pattern).Scan(&waiting)
		return err == nil && waiting
	}, 5*time.Second, 20*time.Millisecond)
}

func infoForInvoiceRefund(t *testing.T, err error) map[string]string {
	t.Helper()
	require.Equal(t, "INVOICE_REFUND_BLOCKED", infraerrors.Reason(err))
	return infraerrors.FromError(err).Metadata
}

func newInvoiceTestDatabase(t *testing.T, ctx context.Context) *sql.DB {
	t.Helper()
	dsn := integrationPostgresDSN
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		var err error
		dsn, err = pq.ParseURL(dsn)
		require.NoError(t, err)
	}
	root, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, root.Close()) })
	schema := fmt.Sprintf("sub2api_invoice_test_%d", time.Now().UnixNano())
	_, err = root.ExecContext(ctx, `CREATE SCHEMA `+pq.QuoteIdentifier(schema))
	require.NoError(t, err)
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, cleanupErr := root.ExecContext(cleanupCtx, `DROP SCHEMA `+pq.QuoteIdentifier(schema)+` CASCADE`)
		require.NoError(t, cleanupErr)
	})
	db, err := sql.Open("postgres", dsn+" search_path="+schema+" application_name="+schema)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	_, err = db.ExecContext(ctx, `CREATE TABLE users (id bigint PRIMARY KEY, email text NOT NULL);
CREATE TABLE payment_orders (
  id bigint PRIMARY KEY, user_id bigint NOT NULL, status text NOT NULL, out_trade_no text NOT NULL,
  pay_amount numeric(20,2) NOT NULL, payment_type text NOT NULL, provider_instance_id text, provider_key text,
  paid_at timestamptz, created_at timestamptz NOT NULL DEFAULT NOW(), updated_at timestamptz NOT NULL DEFAULT NOW()
);
CREATE TABLE payment_provider_instances (id bigint PRIMARY KEY, name text NOT NULL);`)
	require.NoError(t, err)
	migration, err := migrations.FS.ReadFile("258_payment_invoices.sql")
	require.NoError(t, err)
	for range 2 {
		_, err = db.ExecContext(ctx, string(migration))
		require.NoError(t, err)
	}
	return db
}

type invoiceTestNotifier struct {
	issued   []string
	revision []string
}

func (n *invoiceTestNotifier) NotifyInvoiceIssued(_ context.Context, app *service.InvoiceApplication) {
	n.issued = append(n.issued, app.ReceiverEmail)
}

func (n *invoiceTestNotifier) NotifyInvoiceRevisionRequired(_ context.Context, app *service.InvoiceApplication) {
	n.revision = append(n.revision, app.ReceiverEmail)
}
