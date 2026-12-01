package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
	"github.com/shopspring/decimal"
)

type paymentInvoiceRepository struct {
	*sql.DB
}

func NewPaymentInvoiceRepository(db *sql.DB) service.PaymentInvoiceRepository {
	return &paymentInvoiceRepository{DB: db}
}

const invoiceOrderStateSQL = `CASE WHEN o.status <> 'COMPLETED' THEN 'refunded' ELSE COALESCE(a.status, 'available') END`

const invoiceOrderListFrom = ` FROM payment_order_invoices s
JOIN payment_orders o ON o.id = s.order_id
LEFT JOIN invoice_application_orders ao ON ao.order_id = o.id AND ao.is_active = TRUE
LEFT JOIN invoice_applications a ON a.id = ao.application_id`

const invoiceOrderProviderJoin = ` LEFT JOIN payment_provider_instances p ON p.id::text = o.provider_instance_id`

const invoiceOrderColumns = `o.id, o.out_trade_no, s.order_type, s.invoice_type, s.tax_rate, s.match_base_cny,
s.tax_deduct_usd, s.tax_surcharge_cny, s.bonus_keep_percent, o.pay_amount, o.payment_type,
COALESCE(NULLIF(p.name, ''), o.provider_key, ''), o.paid_at, o.created_at`

func (r *paymentInvoiceRepository) ListOrders(ctx context.Context, userID int64, filter service.InvoiceOrderFilter, page pagination.PaginationParams) ([]service.InvoiceOrder, int64, error) {
	where := ` WHERE s.user_id = $1 AND o.user_id = $1
AND o.status IN ('COMPLETED', 'REFUNDED', 'PARTIALLY_REFUNDED', 'REFUND_PENDING', 'REFUNDING', 'REFUND_REQUESTED', 'REFUND_FAILED')`
	args := []any{userID}
	where, args = addInvoiceFilter(where, args, `s.invoice_type = `, filter.InvoiceType)
	where, args = addInvoiceFilter(where, args, `s.order_type = `, filter.OrderType)
	where, args = addInvoiceFilter(where, args, invoiceOrderStateSQL+` = `, filter.InvoiceStatus)
	var total int64
	if err := r.QueryRowContext(ctx, `SELECT COUNT(*)`+invoiceOrderListFrom+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count invoice orders: %w", err)
	}
	query := `SELECT ` + invoiceOrderColumns + `, s.invoice_amount_cny, ` + invoiceOrderStateSQL + `, a.id` +
		invoiceOrderListFrom + invoiceOrderProviderJoin + where + ` ORDER BY s.created_at DESC, s.order_id DESC` + invoicePageSQL(len(args))
	rows, err := r.QueryContext(ctx, query, append(args, page.Limit(), page.Offset())...)
	if err != nil {
		return nil, 0, fmt.Errorf("list invoice orders: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]service.InvoiceOrder, 0)
	for rows.Next() {
		var order service.InvoiceOrder
		if err := rows.Scan(append(invoiceOrderTargets(&order), &order.InvoiceStatus, &order.ApplicationID)...); err != nil {
			return nil, 0, fmt.Errorf("scan invoice order: %w", err)
		}
		items = append(items, order)
	}
	return items, total, rows.Err()
}

func invoiceOrderTargets(order *service.InvoiceOrder) []any {
	return []any{&order.OrderID, &order.OutTradeNo, &order.OrderType, &order.InvoiceType, &order.TaxRate, &order.MatchBaseCNY,
		&order.TaxDeductUSD, &order.TaxSurchargeCNY, &order.BonusKeepPercent, &order.PayAmount, &order.PaymentType,
		&order.ProviderName, &order.PaidAt, &order.CreatedAt, &order.InvoiceAmountCNY}
}

func addInvoiceFilter(where string, args []any, clause, value string) (string, []any) {
	if value = strings.TrimSpace(value); value == "" {
		return where, args
	}
	args = append(args, value)
	return where + ` AND ` + clause + `$` + itoa(len(args)), args
}

func invoicePageSQL(previousArgs int) string {
	return ` LIMIT $` + itoa(previousArgs+1) + ` OFFSET $` + itoa(previousArgs+2)
}

const invoiceTitleFields = `title_type, title_name, tax_id, receiver_email, company_address, company_phone, bank_name, bank_account`

const invoiceTitleColumns = `id, invoice_type, ` + invoiceTitleFields + `, is_default, created_at, updated_at`

func invoiceTitleTargets(fields *service.InvoiceTitleFields) []any {
	return []any{&fields.TitleType, &fields.TitleName, &fields.TaxID, &fields.ReceiverEmail,
		&fields.CompanyAddress, &fields.CompanyPhone, &fields.BankName, &fields.BankAccount}
}

func invoiceTitleValues(fields service.InvoiceTitleFields) []any {
	return []any{fields.TitleType, fields.TitleName, fields.TaxID, fields.ReceiverEmail,
		fields.CompanyAddress, fields.CompanyPhone, fields.BankName, fields.BankAccount}
}

func scanInvoiceTitle(row rowScanner) (*service.InvoiceTitle, error) {
	var title service.InvoiceTitle
	targets := append([]any{&title.ID, &title.InvoiceType}, invoiceTitleTargets(&title.InvoiceTitleFields)...)
	err := row.Scan(append(targets, &title.IsDefault, &title.CreatedAt, &title.UpdatedAt)...)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrInvoiceTitleNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scan invoice title: %w", err)
	}
	return &title, nil
}

func (r *paymentInvoiceRepository) ListTitles(ctx context.Context, userID int64) ([]service.InvoiceTitle, error) {
	rows, err := r.QueryContext(ctx, `SELECT `+invoiceTitleColumns+` FROM invoice_titles WHERE user_id = $1
ORDER BY is_default DESC, updated_at DESC, id DESC`, userID)
	if err != nil {
		return nil, fmt.Errorf("list invoice titles: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]service.InvoiceTitle, 0)
	for rows.Next() {
		title, err := scanInvoiceTitle(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *title)
	}
	return items, rows.Err()
}

func (r *paymentInvoiceRepository) GetTitle(ctx context.Context, userID, id int64) (*service.InvoiceTitle, error) {
	return scanInvoiceTitle(r.QueryRowContext(ctx, `SELECT `+invoiceTitleColumns+` FROM invoice_titles WHERE user_id = $1 AND id = $2`, userID, id))
}

func (r *paymentInvoiceRepository) SaveTitle(ctx context.Context, userID, id int64, input service.InvoiceTitleInput) (*service.InvoiceTitle, error) {
	tx, err := r.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin invoice title save: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	// Serialize writes that can change the default title for a user and invoice type.
	var ownerID int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM users WHERE id = $1 FOR NO KEY UPDATE`, userID).Scan(&ownerID); err != nil {
		return nil, fmt.Errorf("lock invoice title owner: %w", err)
	}
	if input.IsDefault {
		if _, err := tx.ExecContext(ctx, `UPDATE invoice_titles SET is_default = FALSE, updated_at = NOW()
WHERE user_id = $1 AND invoice_type = $2 AND is_default = TRUE AND id <> $3`, userID, input.InvoiceType, id); err != nil {
			return nil, fmt.Errorf("clear previous default invoice title: %w", err)
		}
	}
	args := append([]any{userID, input.InvoiceType, input.IsDefault}, invoiceTitleValues(input.InvoiceTitleFields)...)
	query := `INSERT INTO invoice_titles (user_id, invoice_type, is_default, ` + invoiceTitleFields + `)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`
	if id != 0 {
		query = `UPDATE invoice_titles SET invoice_type = $2, is_default = $3, title_type = $4, title_name = $5,
tax_id = $6, receiver_email = $7, company_address = $8, company_phone = $9, bank_name = $10, bank_account = $11, updated_at = NOW()
WHERE user_id = $1 AND id = $12`
		args = append(args, id)
	}
	title, err := scanInvoiceTitle(tx.QueryRowContext(ctx, query+` RETURNING `+invoiceTitleColumns, args...))
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit invoice title: %w", err)
	}
	return title, nil
}

func (r *paymentInvoiceRepository) DeleteTitle(ctx context.Context, userID, id int64) error {
	res, err := r.ExecContext(ctx, `DELETE FROM invoice_titles WHERE user_id = $1 AND id = $2`, userID, id)
	if err != nil {
		return fmt.Errorf("delete invoice title: %w", err)
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return service.ErrInvoiceTitleNotFound
	}
	return err
}

const invoiceApplicationColumns = `id, application_no, user_id, user_email, invoice_type, ` + invoiceTitleFields + `,
total_amount_cny, order_count, status, invoice_number, file_object_key, file_name, file_content_type, file_size,
file_storage_source, file_storage_bucket, file_storage_endpoint, file_storage_region, file_storage_force_path_style,
file_uploaded_at, file_expires_at, external_url, revision_reason, cancel_reason, admin_remark,
processed_by, processed_at, issued_at, red_flushed_at, created_at, updated_at`

func scanInvoiceApplication(row rowScanner) (*service.InvoiceApplication, error) {
	var app service.InvoiceApplication
	var uploadedAt *time.Time
	targets := append([]any{&app.ID, &app.ApplicationNo, &app.UserID, &app.UserEmail, &app.InvoiceType}, invoiceTitleTargets(&app.InvoiceTitleFields)...)
	err := row.Scan(append(targets,
		&app.TotalAmountCNY, &app.OrderCount, &app.Status, &app.InvoiceNumber, &app.ObjectKey, &app.Name, &app.ContentType, &app.Size,
		&app.Storage.Source, &app.Storage.Bucket, &app.Storage.Endpoint, &app.Storage.Region, &app.Storage.ForcePathStyle,
		&uploadedAt, &app.ExpiresAt, &app.ExternalURL, &app.RevisionReason, &app.CancelReason, &app.AdminRemark,
		&app.ProcessedBy, &app.ProcessedAt, &app.IssuedAt, &app.RedFlushedAt, &app.CreatedAt, &app.UpdatedAt)...)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrInvoiceApplicationNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scan invoice application: %w", err)
	}
	if uploadedAt != nil {
		app.UploadedAt = *uploadedAt
	}
	return &app, nil
}

func invoiceApplicationsWhere(userID int64, filter service.InvoiceApplicationFilter) (string, []any) {
	var args []any
	where := ` WHERE TRUE`
	if userID != 0 {
		args = append(args, userID)
		where += ` AND user_id = $1`
	}
	where, args = addInvoiceFilter(where, args, `status = `, filter.Status)
	where, args = addInvoiceFilter(where, args, `invoice_type = `, filter.InvoiceType)
	if userID == 0 {
		for _, item := range []struct{ filter, clause string }{
			{filter.UserEmail, `user_email ILIKE `},
			{filter.ApplicationNo, `application_no ILIKE `},
		} {
			if keyword := strings.TrimSpace(item.filter); keyword != "" {
				where, args = addInvoiceFilter(where, args, item.clause, "%"+escapeLikePattern(keyword)+"%")
			}
		}
		if keyword := strings.TrimSpace(filter.TitleName); keyword != "" {
			args = append(args, "%"+escapeLikePattern(keyword)+"%")
			param := "$" + itoa(len(args))
			where += ` AND (title_name ILIKE ` + param + ` OR tax_id ILIKE ` + param + `)`
		}
	}
	return where, args
}

func (r *paymentInvoiceRepository) ListApplications(ctx context.Context, userID int64, filter service.InvoiceApplicationFilter, page pagination.PaginationParams) ([]service.InvoiceApplication, int64, error) {
	where, args := invoiceApplicationsWhere(userID, filter)
	var total int64
	if err := r.QueryRowContext(ctx, `SELECT COUNT(*) FROM invoice_applications`+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count invoice applications: %w", err)
	}
	query := `SELECT ` + invoiceApplicationColumns + ` FROM invoice_applications` + where +
		` ORDER BY created_at DESC, id DESC` + invoicePageSQL(len(args))
	rows, err := r.QueryContext(ctx, query, append(args, page.Limit(), page.Offset())...)
	if err != nil {
		return nil, 0, fmt.Errorf("list invoice applications: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]service.InvoiceApplication, 0)
	for rows.Next() {
		app, err := scanInvoiceApplication(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *app)
	}
	return items, total, rows.Err()
}

func (r *paymentInvoiceRepository) CountApplicationsByStatus(ctx context.Context, filter service.InvoiceApplicationFilter) (map[string]int64, error) {
	where, args := invoiceApplicationsWhere(0, filter)
	rows, err := r.QueryContext(ctx, `SELECT status, COUNT(*) FROM invoice_applications`+where+` GROUP BY status`, args...)
	if err != nil {
		return nil, fmt.Errorf("count invoice applications by status: %w", err)
	}
	defer func() { _ = rows.Close() }()
	counts := map[string]int64{
		service.InvoiceStatusPending: 0, service.InvoiceStatusProcessing: 0, service.InvoiceStatusRevisionRequired: 0,
		service.InvoiceStatusIssued: 0, service.InvoiceStatusCancelled: 0, service.InvoiceStatusRedFlushed: 0,
	}
	for rows.Next() {
		var status string
		var count int64
		if err := rows.Scan(&status, &count); err != nil {
			return nil, fmt.Errorf("scan invoice application status count: %w", err)
		}
		counts[status] = count
	}
	return counts, rows.Err()
}

const selectInvoiceApplication = `SELECT ` + invoiceApplicationColumns + ` FROM invoice_applications
WHERE id = $1 AND ($2::bigint = 0 OR user_id = $2)`

func (r *paymentInvoiceRepository) GetApplication(ctx context.Context, userID, id int64) (*service.InvoiceApplication, error) {
	// The application and its links must reflect the same state when a concurrent cancellation releases them.
	tx, err := r.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("begin invoice application read: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	app, err := scanInvoiceApplication(tx.QueryRowContext(ctx, selectInvoiceApplication, id, userID))
	if err != nil {
		return nil, err
	}
	if err := readInvoiceApplicationOrders(ctx, tx, app); err != nil {
		return nil, err
	}
	return app, nil
}

func readInvoiceApplicationOrders(ctx context.Context, tx *sql.Tx, app *service.InvoiceApplication) error {
	query := `SELECT ` + invoiceOrderColumns + `, ao.invoice_amount_cny, ao.is_active FROM invoice_application_orders ao
JOIN payment_orders o ON o.id = ao.order_id JOIN payment_order_invoices s ON s.order_id = ao.order_id` +
		invoiceOrderProviderJoin + ` WHERE ao.application_id = $1 ORDER BY ao.order_id`
	rows, err := tx.QueryContext(ctx, query, app.ID)
	if err != nil {
		return fmt.Errorf("load invoice application orders: %w", err)
	}
	defer func() { _ = rows.Close() }()
	app.Orders = make([]service.InvoiceApplicationOrder, 0, app.OrderCount)
	for rows.Next() {
		var item service.InvoiceApplicationOrder
		if err := rows.Scan(append(invoiceOrderTargets(&item.InvoiceOrder), &item.IsActive)...); err != nil {
			return fmt.Errorf("scan invoice application order: %w", err)
		}
		app.Orders = append(app.Orders, item)
	}
	return rows.Err()
}

func (r *paymentInvoiceRepository) CreateApplication(ctx context.Context, app *service.InvoiceApplication, orderIDs []int64) error {
	tx, err := r.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return fmt.Errorf("begin invoice application: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	total, err := lockInvoiceOrders(ctx, tx, app, orderIDs)
	if err != nil {
		return err
	}
	if err := service.ValidateInvoiceTitleFields(app.InvoiceType, app.InvoiceTitleFields); err != nil {
		return err
	}
	// Fetch occupancy with a fresh snapshot after acquiring the order locks. The
	// preceding SELECT may have waited for a transaction that created those links.
	occupied, err := readInvoiceOrderIDs(ctx, tx, `SELECT order_id FROM invoice_application_orders
WHERE order_id = ANY($1::bigint[]) AND is_active = TRUE ORDER BY order_id`, pq.Array(orderIDs))
	if err != nil {
		return fmt.Errorf("check invoice application occupancy: %w", err)
	}
	if len(occupied) > 0 {
		return service.ErrInvoiceOrderOccupied.WithMetadata(service.InvoiceOrderIDsMetadata(occupied))
	}
	if app.UserEmail == "" {
		if err := tx.QueryRowContext(ctx, `SELECT email FROM users WHERE id = $1`, app.UserID).Scan(&app.UserEmail); err != nil {
			return fmt.Errorf("load invoice applicant email: %w", err)
		}
	}
	args := append([]any{app.ApplicationNo, app.UserID, app.UserEmail, app.InvoiceType, total, len(orderIDs)}, invoiceTitleValues(app.InvoiceTitleFields)...)
	created, err := scanInvoiceApplication(tx.QueryRowContext(ctx, `INSERT INTO invoice_applications
(application_no, user_id, user_email, invoice_type, total_amount_cny, order_count, `+invoiceTitleFields+`)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14) RETURNING `+invoiceApplicationColumns, args...))
	if err != nil {
		return err
	}
	linked, err := readInvoiceOrderIDs(ctx, tx, `INSERT INTO invoice_application_orders (application_id, order_id, invoice_amount_cny)
SELECT $1, order_id, invoice_amount_cny FROM payment_order_invoices WHERE order_id = ANY($2::bigint[])
ON CONFLICT (order_id) WHERE is_active = TRUE DO NOTHING RETURNING order_id`, created.ID, pq.Array(orderIDs))
	if err != nil {
		return fmt.Errorf("link invoice application orders: %w", err)
	}
	if len(linked) != len(orderIDs) {
		occupied := slices.DeleteFunc(slices.Clone(orderIDs), func(id int64) bool {
			return slices.Contains(linked, id)
		})
		return service.ErrInvoiceOrderOccupied.WithMetadata(service.InvoiceOrderIDsMetadata(occupied))
	}
	if err := readInvoiceApplicationOrders(ctx, tx, created); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit invoice application: %w", err)
	}
	*app = *created
	return nil
}

func readInvoiceOrderIDs(ctx context.Context, tx *sql.Tx, query string, args ...any) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func lockInvoiceOrders(ctx context.Context, tx *sql.Tx, app *service.InvoiceApplication, orderIDs []int64) (decimal.Decimal, error) {
	// Refunds use the same payment order row locks before changing payment status.
	// Ordered acquisition also serializes overlapping multi-order invoice requests.
	rows, err := tx.QueryContext(ctx, `SELECT o.id, o.status, s.invoice_type, s.invoice_amount_cny FROM payment_orders o
JOIN payment_order_invoices s ON s.order_id = o.id
WHERE o.id = ANY($1::bigint[]) AND o.user_id = $2 AND s.user_id = $2
ORDER BY o.id FOR UPDATE OF o`, pq.Array(orderIDs), app.UserID)
	if err != nil {
		return decimal.Zero, fmt.Errorf("lock selected invoice orders: %w", err)
	}
	defer func() { _ = rows.Close() }()
	total := decimal.Zero
	available := make(map[int64]bool, len(orderIDs))
	invoiceType := app.InvoiceType
	var mismatched []int64
	for rows.Next() {
		var id int64
		var status, selectedType string
		var amount decimal.Decimal
		if err := rows.Scan(&id, &status, &selectedType, &amount); err != nil {
			return decimal.Zero, fmt.Errorf("scan selected invoice order: %w", err)
		}
		if status != service.OrderStatusCompleted {
			continue
		}
		available[id] = true
		if invoiceType == "" {
			invoiceType = selectedType
		}
		if selectedType != invoiceType {
			mismatched = append(mismatched, id)
		}
		total = total.Add(amount)
	}
	if err := rows.Err(); err != nil {
		return decimal.Zero, err
	}
	if len(available) != len(orderIDs) {
		unavailable := slices.DeleteFunc(slices.Clone(orderIDs), func(id int64) bool { return available[id] })
		return decimal.Zero, service.ErrInvoiceOrderUnavailable.WithMetadata(service.InvoiceOrderIDsMetadata(unavailable))
	}
	if len(mismatched) > 0 {
		if app.InvoiceType == "" {
			mismatched = orderIDs
		}
		return decimal.Zero, service.ErrInvoiceOrdersTypeMismatch.WithMetadata(service.InvoiceOrderIDsMetadata(mismatched))
	}
	app.InvoiceType = invoiceType
	return total, nil
}

func (r *paymentInvoiceRepository) ChangeApplication(ctx context.Context, userID, id int64, change service.InvoiceApplicationChange) (*service.InvoiceApplication, string, error) {
	tx, err := r.BeginTx(ctx, nil)
	if err != nil {
		return nil, "", fmt.Errorf("begin invoice application transition: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	before, err := scanInvoiceApplication(tx.QueryRowContext(ctx, selectInvoiceApplication+` FOR UPDATE`, id, userID))
	if err != nil {
		return nil, "", err
	}
	if !slices.Contains(change.FromStatuses, before.Status) {
		return nil, "", service.ErrInvoiceInvalidStatus
	}
	app, err := updateInvoiceApplication(ctx, tx, before, change)
	if err != nil {
		return nil, "", err
	}
	if change.Status == service.InvoiceStatusCancelled || change.Status == service.InvoiceStatusRedFlushed {
		if _, err := tx.ExecContext(ctx, `UPDATE invoice_application_orders SET is_active = FALSE WHERE application_id = $1 AND is_active = TRUE`, id); err != nil {
			return nil, "", fmt.Errorf("release invoice application orders: %w", err)
		}
	}
	if err := readInvoiceApplicationOrders(ctx, tx, app); err != nil {
		return nil, "", err
	}
	if err := tx.Commit(); err != nil {
		return nil, "", fmt.Errorf("commit invoice application transition: %w", err)
	}
	return app, before.Status, nil
}

func updateInvoiceApplication(ctx context.Context, tx *sql.Tx, app *service.InvoiceApplication, change service.InvoiceApplicationChange) (*service.InvoiceApplication, error) {
	set := `status = $2, updated_at = NOW()`
	args := []any{app.ID, change.Status}
	if change.AdminID > 0 {
		args = append(args, change.AdminID)
		set += `, processed_by = $3, processed_at = NOW()`
	}
	switch change.Status {
	case service.InvoiceStatusPending:
		set += `, revision_reason = '', (title_type, title_name, tax_id, receiver_email, company_address, company_phone, bank_name, bank_account)
= ($3, $4, $5, $6, $7, $8, $9, $10)`
		args = append(args, invoiceTitleValues(*change.Title)...)
	case service.InvoiceStatusRevisionRequired:
		args = append(args, change.Reason)
		set += `, revision_reason = $` + itoa(len(args))
	case service.InvoiceStatusCancelled, service.InvoiceStatusRedFlushed:
		args = append(args, change.Reason)
		set += `, cancel_reason = $` + itoa(len(args))
		if change.Status == service.InvoiceStatusRedFlushed {
			set += `, red_flushed_at = NOW()`
		}
	case service.InvoiceStatusIssued:
		set += `, issued_at = COALESCE(issued_at, NOW())`
		issue := change.Issue
		if app.Status != service.InvoiceStatusIssued || issue.InvoiceNumber != "" {
			args = append(args, issue.InvoiceNumber)
			set += `, invoice_number = $` + itoa(len(args))
		}
		if app.Status != service.InvoiceStatusIssued || issue.AdminRemark != "" {
			args = append(args, issue.AdminRemark)
			set += `, admin_remark = $` + itoa(len(args))
		}
		if issue.ExternalURL != nil {
			args = append(args, *issue.ExternalURL)
			set += `, external_url = $` + itoa(len(args))
		}
	}
	return scanInvoiceApplication(tx.QueryRowContext(ctx, `UPDATE invoice_applications SET `+set+` WHERE id = $1 RETURNING `+invoiceApplicationColumns, args...))
}

func (r *paymentInvoiceRepository) SaveApplicationFile(ctx context.Context, id int64, file service.InvoiceFile) error {
	result, err := r.ExecContext(ctx, `UPDATE invoice_applications SET file_object_key = $2, file_name = $3,
file_content_type = $4, file_size = $5, file_uploaded_at = $6, file_expires_at = $7,
file_storage_source = $8, file_storage_bucket = $9, file_storage_endpoint = $10,
file_storage_region = $11, file_storage_force_path_style = $12, updated_at = NOW()
WHERE id = $1 AND status IN ('pending', 'processing', 'issued')`,
		id, file.ObjectKey, file.Name, file.ContentType, file.Size, file.UploadedAt, file.ExpiresAt,
		file.Storage.Source, file.Storage.Bucket, file.Storage.Endpoint, file.Storage.Region, file.Storage.ForcePathStyle)
	if err != nil {
		return fmt.Errorf("save invoice file metadata: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return service.ErrInvoiceInvalidStatus
	}
	return nil
}
