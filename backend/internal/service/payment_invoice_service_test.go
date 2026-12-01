package service

import (
	"errors"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

func TestInvoiceTitleValidation(t *testing.T) {
	for _, tc := range []struct {
		name, invoiceType, titleType, taxID, email string
		ok                                         bool
	}{
		{"personal", InvoiceTypeNormal, "personal", "", "receiver@example.com", true},
		{"company 15", InvoiceTypeNormal, "company", strings.Repeat("z", 15), "receiver@example.com", true},
		{"company 18", InvoiceTypeSpecial, "company", strings.Repeat("8", 18), "receiver@example.com", true},
		{"company 20", InvoiceTypeSpecial, "company", strings.Repeat("a", 20), "receiver@example.com", true},
		{"company missing tax ID", InvoiceTypeNormal, "company", "", "receiver@example.com", false},
		{"company invalid tax ID", InvoiceTypeSpecial, "company", strings.Repeat("8", 14) + "-", "receiver@example.com", false},
		{"company invalid tax ID length", InvoiceTypeSpecial, "company", strings.Repeat("8", 16), "receiver@example.com", false},
		{"special personal", InvoiceTypeSpecial, "personal", "", "receiver@example.com", false},
		{"invalid email", InvoiceTypeNormal, "personal", "", "not-an-email", false},
		{"email display name", InvoiceTypeNormal, "personal", "", "User <receiver@example.com>", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fields := InvoiceTitleFields{TitleType: tc.titleType, TitleName: "企业", TaxID: tc.taxID, ReceiverEmail: tc.email}.normalized()
			err := ValidateInvoiceTitleFields(tc.invoiceType, fields)
			if tc.ok {
				require.NoError(t, err)
			} else {
				require.Equal(t, "INVOICE_INVALID_TITLE", infraerrors.Reason(err))
			}
		})
	}
	fields := InvoiceTitleFields{TitleType: "personal", TitleName: strings.Repeat("发", 200), ReceiverEmail: "receiver@example.com"}
	require.NoError(t, ValidateInvoiceTitleFields(InvoiceTypeNormal, fields))
	fields.TitleName += "票"
	require.Equal(t, "INVOICE_INVALID_TITLE", infraerrors.Reason(ValidateInvoiceTitleFields(InvoiceTypeNormal, fields)))
}

func TestSubmitInvoiceOrderIDsValidation(t *testing.T) {
	svc := NewPaymentInvoiceService(nil, NewPaymentInvoiceConfigService(nil, nil, nil), nil)
	for _, tc := range []struct {
		ids    []int64
		reason string
	}{
		{nil, "INVOICE_ORDER_UNAVAILABLE"},
		{make([]int64, 51), "INVOICE_ORDERS_LIMIT_EXCEEDED"},
		{[]int64{2, 1, 2}, "INVOICE_INVALID_ORDER_IDS"},
		{[]int64{0}, "INVOICE_INVALID_ORDER_IDS"},
		{[]int64{-2, 1}, "INVOICE_INVALID_ORDER_IDS"},
	} {
		_, err := svc.SubmitApplication(t.Context(), 1, "", InvoiceApplicationInput{OrderIDs: tc.ids})
		require.Equal(t, tc.reason, infraerrors.Reason(err))
	}
}

func TestInvoiceOrderRefundEligibility(t *testing.T) {
	ctx := t.Context()
	for _, status := range []string{"", InvoiceStatusPending, InvoiceStatusProcessing, InvoiceStatusRevisionRequired, InvoiceStatusIssued} {
		t.Run(status, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer func() { _ = db.Close() }()
			rows := sqlmock.NewRows([]string{"status", "id", "application_no"})
			if status != "" {
				rows.AddRow(status, int64(11), "INV-11")
			}
			mock.ExpectQuery(`SELECT a.status, a.id, a.application_no FROM invoice_application_orders`).WithArgs(int64(72)).WillReturnRows(rows)
			err = CheckInvoiceOrderRefundAllowed(ctx, db, 72)
			if status == "" {
				require.NoError(t, err)
			} else {
				require.Equal(t, "INVOICE_REFUND_BLOCKED", infraerrors.Reason(err))
				require.Equal(t, map[string]string{"order_id": "72", "invoice_status": status, "application_id": "11", "application_no": "INV-11"}, infraerrors.FromError(err).Metadata)
			}
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	unavailable := errors.New("database unavailable")
	mock.ExpectQuery(`SELECT a.status, a.id, a.application_no FROM invoice_application_orders`).WithArgs(int64(72)).WillReturnError(unavailable)
	require.ErrorIs(t, CheckInvoiceOrderRefundAllowed(ctx, db, 72), unavailable)
	require.NoError(t, mock.ExpectationsWereMet())
}
