package service

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/mail"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
)

const (
	InvoiceStatusPending          = "pending"
	InvoiceStatusProcessing       = "processing"
	InvoiceStatusRevisionRequired = "revision_required"
	InvoiceStatusIssued           = "issued"
	InvoiceStatusCancelled        = "cancelled"
	InvoiceStatusRedFlushed       = "red_flushed"
	InvoiceStatusAvailable        = "available"
	InvoiceStatusRefunded         = "refunded"
)

var (
	ErrInvoiceApplicationNotFound = infraerrors.NotFound("INVOICE_APPLICATION_NOT_FOUND", "invoice application not found")
	ErrInvoiceTitleNotFound       = infraerrors.NotFound("INVOICE_TITLE_NOT_FOUND", "invoice title not found")
	ErrInvoiceInvalidStatus       = infraerrors.Conflict("INVOICE_INVALID_STATUS", "invoice application status does not allow this operation")
	ErrInvoiceOrderUnavailable    = infraerrors.BadRequest("INVOICE_ORDER_UNAVAILABLE", "only completed invoice orders owned by the user can be selected")
	ErrInvoiceOrdersTypeMismatch  = infraerrors.BadRequest("INVOICE_ORDERS_TYPE_MISMATCH", "orders of different invoice types cannot be combined")
	ErrInvoiceOrderOccupied       = infraerrors.Conflict("INVOICE_ORDER_ALREADY_OCCUPIED", "an order is already linked to an active invoice application")
	invoiceTaxIDPattern           = regexp.MustCompile(`^(?:[A-Z0-9]{15}|[A-Z0-9]{18}|[A-Z0-9]{20})$`)
)

type InvoiceTitleFields struct {
	TitleType      string `json:"title_type"`
	TitleName      string `json:"title_name"`
	TaxID          string `json:"tax_id"`
	ReceiverEmail  string `json:"receiver_email"`
	CompanyAddress string `json:"company_address"`
	CompanyPhone   string `json:"company_phone"`
	BankName       string `json:"bank_name"`
	BankAccount    string `json:"bank_account"`
}

type InvoiceTitleInput struct {
	InvoiceType string `json:"invoice_type"`
	InvoiceTitleFields
	IsDefault bool `json:"is_default"`
}

type InvoiceTitle struct {
	ID int64 `json:"id"`
	InvoiceTitleInput
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type InvoiceApplicationInput struct {
	OrderIDs []int64 `json:"order_ids"`
	TitleID  int64   `json:"title_id"`
	InvoiceTitleFields
}

type InvoiceIssueInput struct {
	InvoiceNumber string  `json:"invoice_number"`
	ExternalURL   *string `json:"external_url"`
	AdminRemark   string  `json:"admin_remark"`
}

type InvoiceApplication struct {
	ID             int64   `json:"id"`
	ApplicationNo  string  `json:"application_no"`
	UserID         int64   `json:"user_id"`
	UserEmail      string  `json:"user_email"`
	InvoiceType    string  `json:"invoice_type"`
	TotalAmountCNY float64 `json:"total_amount_cny"`
	OrderCount     int     `json:"order_count"`
	Status         string  `json:"status"`
	InvoiceNumber  string  `json:"invoice_number"`
	InvoiceTitleFields
	InvoiceFile
	FileExpired      bool                      `json:"file_expired"`
	ExternalURL      string                    `json:"-"`
	AdminExternalURL string                    `json:"external_url,omitempty"`
	HasExternalURL   bool                      `json:"has_external_url"`
	RevisionReason   string                    `json:"revision_reason"`
	CancelReason     string                    `json:"cancel_reason"`
	AdminRemark      string                    `json:"admin_remark,omitempty"`
	ProcessedBy      *int64                    `json:"processed_by,omitempty"`
	ProcessedAt      *time.Time                `json:"processed_at"`
	IssuedAt         *time.Time                `json:"issued_at"`
	RedFlushedAt     *time.Time                `json:"red_flushed_at"`
	CreatedAt        time.Time                 `json:"created_at"`
	UpdatedAt        time.Time                 `json:"updated_at"`
	Orders           []InvoiceApplicationOrder `json:"orders,omitempty"`
}

type InvoiceOrder struct {
	OrderID          int64      `json:"order_id"`
	OutTradeNo       string     `json:"out_trade_no"`
	OrderType        string     `json:"order_type"`
	InvoiceType      string     `json:"invoice_type"`
	TaxRate          float64    `json:"tax_rate"`
	MatchBaseCNY     float64    `json:"match_base_cny"`
	TaxDeductUSD     float64    `json:"tax_deduct_usd"`
	TaxSurchargeCNY  float64    `json:"tax_surcharge_cny"`
	InvoiceAmountCNY float64    `json:"invoice_amount_cny"`
	BonusKeepPercent float64    `json:"bonus_keep_percent"`
	PayAmount        float64    `json:"pay_amount"`
	PaymentType      string     `json:"payment_type"`
	ProviderName     string     `json:"provider_name,omitempty"`
	PaidAt           *time.Time `json:"paid_at"`
	CreatedAt        time.Time  `json:"created_at"`
	InvoiceStatus    string     `json:"invoice_status,omitempty"`
	ApplicationID    *int64     `json:"application_id,omitempty"`
}

type InvoiceApplicationOrder struct {
	InvoiceOrder
	IsActive bool `json:"is_active"`
}

type InvoiceOrderFilter struct {
	InvoiceType   string
	InvoiceStatus string
	OrderType     string
}

type InvoiceApplicationFilter struct {
	Status        string
	InvoiceType   string
	UserEmail     string
	ApplicationNo string
	TitleName     string
}

type InvoiceApplicationChange struct {
	FromStatuses []string
	Status       string
	AdminID      int64
	Title        *InvoiceTitleFields
	Issue        *InvoiceIssueInput
	Reason       string
}

type PaymentInvoiceRepository interface {
	ListOrders(context.Context, int64, InvoiceOrderFilter, pagination.PaginationParams) ([]InvoiceOrder, int64, error)
	ListTitles(context.Context, int64) ([]InvoiceTitle, error)
	GetTitle(context.Context, int64, int64) (*InvoiceTitle, error)
	SaveTitle(context.Context, int64, int64, InvoiceTitleInput) (*InvoiceTitle, error)
	DeleteTitle(context.Context, int64, int64) error
	ListApplications(context.Context, int64, InvoiceApplicationFilter, pagination.PaginationParams) ([]InvoiceApplication, int64, error)
	CountApplicationsByStatus(context.Context, InvoiceApplicationFilter) (map[string]int64, error)
	GetApplication(context.Context, int64, int64) (*InvoiceApplication, error)
	CreateApplication(context.Context, *InvoiceApplication, []int64) error
	ChangeApplication(context.Context, int64, int64, InvoiceApplicationChange) (*InvoiceApplication, string, error)
	SaveApplicationFile(context.Context, int64, InvoiceFile) error
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

type InvoiceNotifier interface {
	NotifyInvoiceIssued(context.Context, *InvoiceApplication)
	NotifyInvoiceRevisionRequired(context.Context, *InvoiceApplication)
}

type PaymentInvoiceService struct {
	repo     PaymentInvoiceRepository
	config   *PaymentInvoiceConfigService
	notifier InvoiceNotifier
}

func NewPaymentInvoiceService(repo PaymentInvoiceRepository, config *PaymentInvoiceConfigService, notifier InvoiceNotifier) *PaymentInvoiceService {
	return &PaymentInvoiceService{repo: repo, config: config, notifier: notifier}
}

func (s *PaymentInvoiceService) ListOrders(ctx context.Context, userID int64, filter InvoiceOrderFilter, page pagination.PaginationParams) ([]InvoiceOrder, int64, error) {
	orders, total, err := s.repo.ListOrders(ctx, userID, filter, page)
	for i := range orders {
		orders[i].ProviderName = ""
	}
	return orders, total, err
}

func (s *PaymentInvoiceService) ListTitles(ctx context.Context, userID int64) ([]InvoiceTitle, error) {
	return s.repo.ListTitles(ctx, userID)
}

func (s *PaymentInvoiceService) CreateTitle(ctx context.Context, userID int64, input InvoiceTitleInput) (*InvoiceTitle, error) {
	return s.UpdateTitle(ctx, userID, 0, input)
}

func (s *PaymentInvoiceService) UpdateTitle(ctx context.Context, userID, id int64, input InvoiceTitleInput) (*InvoiceTitle, error) {
	input.InvoiceTitleFields = input.normalized()
	if err := ValidateInvoiceTitleFields(input.InvoiceType, input.InvoiceTitleFields); err != nil {
		return nil, err
	}
	return s.repo.SaveTitle(ctx, userID, id, input)
}

func (s *PaymentInvoiceService) DeleteTitle(ctx context.Context, userID, id int64) error {
	return s.repo.DeleteTitle(ctx, userID, id)
}

func (s *PaymentInvoiceService) ListApplications(ctx context.Context, userID int64, filter InvoiceApplicationFilter, page pagination.PaginationParams) ([]InvoiceApplication, int64, error) {
	items, total, err := s.repo.ListApplications(ctx, userID, filter, page)
	now := time.Now()
	for i := range items {
		items[i].prepareResponse(userID, now)
	}
	return items, total, err
}

func (s *PaymentInvoiceService) CountApplicationsByStatus(ctx context.Context, filter InvoiceApplicationFilter) (map[string]int64, error) {
	return s.repo.CountApplicationsByStatus(ctx, filter)
}

func (s *PaymentInvoiceService) GetApplication(ctx context.Context, userID, id int64) (*InvoiceApplication, error) {
	app, err := s.repo.GetApplication(ctx, userID, id)
	if err == nil {
		app.prepareResponse(userID, time.Now())
	}
	return app, err
}

func (app *InvoiceApplication) prepareResponse(userID int64, now time.Time) {
	if userID != 0 {
		app.AdminRemark = ""
		app.ProcessedBy = nil
		for i := range app.Orders {
			app.Orders[i].ProviderName = ""
		}
		if app.Status != InvoiceStatusIssued {
			app.InvoiceFile = InvoiceFile{}
			app.ExternalURL = ""
		}
	} else {
		app.AdminExternalURL = app.ExternalURL
	}
	app.HasExternalURL = app.ExternalURL != ""
	app.FileExpired = app.ObjectKey != "" && app.ExpiresAt != nil && !now.Before(*app.ExpiresAt)
}

func (s *PaymentInvoiceService) SubmitApplication(ctx context.Context, userID int64, userEmail string, input InvoiceApplicationInput) (*InvoiceApplication, error) {
	cfg, err := s.config.GetAdminConfig(ctx)
	if err != nil {
		return nil, err
	}
	maxOrders := cfg.MaxOrdersPerApplication
	if len(input.OrderIDs) > maxOrders {
		return nil, infraerrors.BadRequest("INVOICE_ORDERS_LIMIT_EXCEEDED", "too many orders for one invoice application").WithMetadata(map[string]string{"max_orders": fmt.Sprint(maxOrders)})
	}
	if len(input.OrderIDs) == 0 {
		return nil, ErrInvoiceOrderUnavailable.WithMetadata(InvoiceOrderIDsMetadata(nil))
	}
	orderIDs := slices.Clone(input.OrderIDs)
	slices.Sort(orderIDs)
	if orderIDs[0] <= 0 || len(slices.Compact(orderIDs)) != len(orderIDs) {
		return nil, infraerrors.BadRequest("INVOICE_INVALID_ORDER_IDS", "order IDs must be positive and unique")
	}
	fields, templateType, err := s.resolveTitle(ctx, userID, input)
	if err != nil {
		return nil, err
	}
	var suffix [10]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return nil, fmt.Errorf("generate invoice application number: %w", err)
	}
	app := &InvoiceApplication{
		ApplicationNo:      "INV" + time.Now().UTC().Format("20060102") + strings.ToUpper(hex.EncodeToString(suffix[:])),
		UserID:             userID,
		UserEmail:          strings.TrimSpace(userEmail),
		InvoiceType:        templateType,
		InvoiceTitleFields: fields,
	}
	if err := s.repo.CreateApplication(ctx, app, orderIDs); err != nil {
		return nil, err
	}
	app.prepareResponse(userID, time.Now())
	return app, nil
}

func (s *PaymentInvoiceService) ReviseApplication(ctx context.Context, userID, id int64, input InvoiceApplicationInput) (*InvoiceApplication, error) {
	if len(input.OrderIDs) > 0 {
		return nil, infraerrors.BadRequest("INVOICE_INVALID_ORDER_IDS", "the selected orders cannot change during revision")
	}
	app, err := s.GetApplication(ctx, userID, id)
	if err != nil {
		return nil, err
	}
	if app.Status != InvoiceStatusRevisionRequired {
		return nil, ErrInvoiceInvalidStatus
	}
	fields, templateType, err := s.resolveTitle(ctx, userID, input)
	if err != nil {
		return nil, err
	}
	if templateType != "" && templateType != app.InvoiceType {
		orderIDs := make([]int64, len(app.Orders))
		for i, order := range app.Orders {
			orderIDs[i] = order.OrderID
		}
		return nil, ErrInvoiceOrdersTypeMismatch.WithMetadata(InvoiceOrderIDsMetadata(orderIDs))
	}
	if err := ValidateInvoiceTitleFields(app.InvoiceType, fields); err != nil {
		return nil, err
	}
	return s.changeApplication(ctx, userID, id, InvoiceApplicationChange{
		FromStatuses: []string{InvoiceStatusRevisionRequired}, Status: InvoiceStatusPending, Title: &fields,
	})
}

func (s *PaymentInvoiceService) resolveTitle(ctx context.Context, userID int64, input InvoiceApplicationInput) (InvoiceTitleFields, string, error) {
	if input.TitleID == 0 {
		return input.normalized(), "", nil
	}
	title, err := s.repo.GetTitle(ctx, userID, input.TitleID)
	if err != nil {
		return InvoiceTitleFields{}, "", err
	}
	return title.InvoiceTitleFields, title.InvoiceType, nil
}

func InvoiceOrderIDsMetadata(ids []int64) map[string]string {
	values := make([]string, len(ids))
	for i, id := range ids {
		values[i] = strconv.FormatInt(id, 10)
	}
	return map[string]string{"order_ids": strings.Join(values, ",")}
}

func (f InvoiceTitleFields) normalized() InvoiceTitleFields {
	f.TitleType = strings.TrimSpace(f.TitleType)
	f.TitleName = strings.TrimSpace(f.TitleName)
	f.TaxID = strings.ToUpper(strings.TrimSpace(f.TaxID))
	f.ReceiverEmail = strings.TrimSpace(f.ReceiverEmail)
	f.CompanyAddress = strings.TrimSpace(f.CompanyAddress)
	f.CompanyPhone = strings.TrimSpace(f.CompanyPhone)
	f.BankName = strings.TrimSpace(f.BankName)
	f.BankAccount = strings.TrimSpace(f.BankAccount)
	return f
}

func ValidateInvoiceTitleFields(invoiceType string, fields InvoiceTitleFields) error {
	if invoiceType != InvoiceTypeNormal && invoiceType != InvoiceTypeSpecial {
		return infraerrors.BadRequest("INVOICE_INVALID_TYPE", "invalid invoice type")
	}
	if fields.TitleType != "company" && (invoiceType == InvoiceTypeSpecial || fields.TitleType != "personal") {
		return infraerrors.BadRequest("INVOICE_INVALID_TITLE", "special invoices require a company title, and normal invoices require a company or personal title")
	}
	if fields.TitleName == "" {
		return infraerrors.BadRequest("INVOICE_INVALID_TITLE", "title name is required")
	}
	if fields.TitleType == "company" && !invoiceTaxIDPattern.MatchString(fields.TaxID) {
		return infraerrors.BadRequest("INVOICE_INVALID_TITLE", "company tax ID must be 15, 18, or 20 letters and digits")
	}
	addr, err := mail.ParseAddress(fields.ReceiverEmail)
	if err != nil || addr.Name != "" || addr.Address != fields.ReceiverEmail {
		return infraerrors.BadRequest("INVOICE_INVALID_TITLE", "a valid receiver email address is required")
	}
	for _, field := range []struct {
		text string
		max  int
	}{
		{fields.TitleName, 200}, {fields.TaxID, 64}, {fields.ReceiverEmail, 255}, {fields.CompanyAddress, 300},
		{fields.CompanyPhone, 64}, {fields.BankName, 200}, {fields.BankAccount, 64},
	} {
		if strings.ContainsRune(field.text, 0) || utf8.RuneCountInString(field.text) > field.max {
			return infraerrors.BadRequest("INVOICE_INVALID_TITLE", "invoice title fields exceed their valid length or contain invalid characters")
		}
	}
	return nil
}

func (s *PaymentInvoiceService) CancelApplication(ctx context.Context, userID, id int64) (*InvoiceApplication, error) {
	return s.changeApplication(ctx, userID, id, InvoiceApplicationChange{
		FromStatuses: []string{InvoiceStatusPending, InvoiceStatusRevisionRequired}, Status: InvoiceStatusCancelled,
	})
}

func (s *PaymentInvoiceService) AcceptApplication(ctx context.Context, adminID, id int64) (*InvoiceApplication, error) {
	return s.changeApplication(ctx, 0, id, InvoiceApplicationChange{
		FromStatuses: []string{InvoiceStatusPending}, Status: InvoiceStatusProcessing, AdminID: adminID,
	})
}

func (s *PaymentInvoiceService) RequestApplicationRevision(ctx context.Context, adminID, id int64, reason string) (*InvoiceApplication, error) {
	reason, err := validateInvoiceReason(reason, true)
	if err != nil {
		return nil, err
	}
	return s.changeApplication(ctx, 0, id, InvoiceApplicationChange{
		FromStatuses: []string{InvoiceStatusPending, InvoiceStatusProcessing}, Status: InvoiceStatusRevisionRequired, AdminID: adminID, Reason: reason,
	})
}

func (s *PaymentInvoiceService) IssueApplication(ctx context.Context, adminID, id int64, input InvoiceIssueInput) (*InvoiceApplication, error) {
	input.InvoiceNumber = strings.TrimSpace(input.InvoiceNumber)
	input.AdminRemark = strings.TrimSpace(input.AdminRemark)
	if strings.ContainsRune(input.InvoiceNumber, 0) || utf8.RuneCountInString(input.InvoiceNumber) > 100 ||
		strings.ContainsRune(input.AdminRemark, 0) || utf8.RuneCountInString(input.AdminRemark) > 4000 {
		return nil, infraerrors.BadRequest("INVOICE_INVALID_ISSUE", "invalid invoice number or admin remark")
	}
	if input.ExternalURL != nil {
		trimmed := strings.TrimSpace(*input.ExternalURL)
		if trimmed != "" {
			parsed, err := url.Parse(trimmed)
			if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Hostname() == "" || parsed.User != nil || len(trimmed) > 8192 {
				return nil, infraerrors.BadRequest("INVOICE_INVALID_EXTERNAL_URL", "invoice download link must be an HTTP or HTTPS URL")
			}
		}
		input.ExternalURL = &trimmed
	}
	return s.changeApplication(ctx, 0, id, InvoiceApplicationChange{
		FromStatuses: []string{InvoiceStatusPending, InvoiceStatusProcessing, InvoiceStatusIssued}, Status: InvoiceStatusIssued, AdminID: adminID, Issue: &input,
	})
}

func (s *PaymentInvoiceService) AdminCancelApplication(ctx context.Context, adminID, id int64, reason string) (*InvoiceApplication, error) {
	reason, err := validateInvoiceReason(reason, false)
	if err != nil {
		return nil, err
	}
	return s.changeApplication(ctx, 0, id, InvoiceApplicationChange{
		FromStatuses: []string{InvoiceStatusPending, InvoiceStatusProcessing, InvoiceStatusRevisionRequired}, Status: InvoiceStatusCancelled, AdminID: adminID, Reason: reason,
	})
}

func (s *PaymentInvoiceService) RedFlushApplication(ctx context.Context, adminID, id int64, reason string) (*InvoiceApplication, error) {
	reason, err := validateInvoiceReason(reason, true)
	if err != nil {
		return nil, err
	}
	return s.changeApplication(ctx, 0, id, InvoiceApplicationChange{
		FromStatuses: []string{InvoiceStatusIssued}, Status: InvoiceStatusRedFlushed, AdminID: adminID, Reason: reason,
	})
}

func validateInvoiceReason(reason string, required bool) (string, error) {
	reason = strings.TrimSpace(reason)
	if (required && reason == "") || strings.ContainsRune(reason, 0) || utf8.RuneCountInString(reason) > 4000 {
		return "", infraerrors.BadRequest("INVOICE_INVALID_REASON", "a valid reason is required")
	}
	return reason, nil
}

func (s *PaymentInvoiceService) changeApplication(ctx context.Context, userID, id int64, change InvoiceApplicationChange) (*InvoiceApplication, error) {
	app, previousStatus, err := s.repo.ChangeApplication(ctx, userID, id, change)
	if err != nil {
		return nil, err
	}
	if s.notifier != nil && previousStatus != app.Status {
		switch app.Status {
		case InvoiceStatusIssued:
			s.notifier.NotifyInvoiceIssued(ctx, app)
		case InvoiceStatusRevisionRequired:
			s.notifier.NotifyInvoiceRevisionRequired(ctx, app)
		}
	}
	app.prepareResponse(userID, time.Now())
	return app, nil
}

func (s *PaymentInvoiceService) SaveApplicationFile(ctx context.Context, id int64, file InvoiceFile) error {
	return s.repo.SaveApplicationFile(ctx, id, file)
}

type invoiceRefundQueryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func (s *PaymentInvoiceService) CheckOrderRefundAllowed(ctx context.Context, orderID int64) error {
	return CheckInvoiceOrderRefundAllowed(ctx, s.repo, orderID)
}

// CheckInvoiceOrderRefundAllowed may run against the refund transaction after it locks the payment order.
func CheckInvoiceOrderRefundAllowed(ctx context.Context, queryer invoiceRefundQueryer, orderID int64) error {
	rows, err := queryer.QueryContext(ctx, `SELECT a.status, a.id, a.application_no FROM invoice_application_orders ao
JOIN invoice_applications a ON a.id = ao.application_id
WHERE ao.order_id = $1 AND ao.is_active = TRUE`, orderID)
	if err != nil {
		return fmt.Errorf("check invoice refund eligibility: %w", err)
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		return rows.Err()
	}
	var status, applicationNo string
	var applicationID int64
	if err := rows.Scan(&status, &applicationID, &applicationNo); err != nil {
		return fmt.Errorf("scan invoice refund eligibility: %w", err)
	}
	metadata := map[string]string{
		"order_id": strconv.FormatInt(orderID, 10), "invoice_status": status,
		"application_id": strconv.FormatInt(applicationID, 10), "application_no": applicationNo,
	}
	if status == InvoiceStatusIssued {
		return infraerrors.Conflict("INVOICE_REFUND_BLOCKED", "an invoice has been issued for this order; void it before refunding").WithMetadata(metadata)
	}
	return infraerrors.Conflict("INVOICE_REFUND_BLOCKED", "cancel the active invoice application before refunding").WithMetadata(metadata)
}
