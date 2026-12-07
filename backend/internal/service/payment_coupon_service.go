package service

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"entgo.io/ent/dialect"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/shopspring/decimal"
)

const (
	CouponScopeSubscription    = "subscription"
	CouponScopeBalance         = "balance"
	CouponScopeAll             = "all"
	CouponDiscountPercent      = "percent"
	CouponDiscountFixedAmount  = "fixed_amount"
	CouponCurrencyAny          = "ANY"
	CouponValidityFixedRange   = "fixed_range"
	CouponValidityRelativeDays = "relative_days"
	CouponStatusActive         = "active"
	CouponStatusDisabled       = "disabled"
	CouponStatusAvailable      = "available"
	CouponStatusLocked         = "locked"
	CouponStatusUsed           = "used"
	CouponStatusExpired        = "expired"
	CouponStatusRevoked        = "revoked"
	CouponTargetSpecificUsers  = "specific_users"
	CouponTargetAllActiveUsers = "all_active_users"
	CouponTargetFilteredUsers  = "filtered_users"
)

var (
	errCouponTemplateNotFound = infraerrors.NotFound("COUPON_TEMPLATE_NOT_FOUND", "coupon template not found")
	errCouponInvalidTemplate  = infraerrors.BadRequest("COUPON_INVALID_TEMPLATE", "invalid coupon template")
	errCouponRulesImmutable   = infraerrors.Conflict("COUPON_TEMPLATE_RULES_IMMUTABLE", "coupon rules cannot be changed after issuance")
	errCouponInvalidIssue     = infraerrors.BadRequest("COUPON_INVALID_ISSUE", "invalid coupon issue request")
	errCouponTemplateLocked   = infraerrors.Conflict("COUPON_TEMPLATE_HAS_LOCKED_COUPONS", "wait for pending orders to finish or cancel them before deleting this template")
	errCouponTemplateInUse    = infraerrors.Conflict("COUPON_TEMPLATE_HAS_AVAILABLE_COUPONS", "revoke unused coupons or choose to revoke them when deleting this template")
)

type PaymentCouponService struct {
	client *dbent.Client
}

func NewPaymentCouponService(client *dbent.Client) *PaymentCouponService {
	return &PaymentCouponService{client: client}
}

type CouponTemplateInput struct {
	Code                   string     `json:"code"`
	Name                   string     `json:"name"`
	Description            string     `json:"description"`
	Scope                  string     `json:"scope"`
	PlanIDs                []int64    `json:"plan_ids"`
	DiscountType           string     `json:"discount_type"`
	DiscountValue          float64    `json:"discount_value"`
	MaxDiscountAmount      *float64   `json:"max_discount_amount"`
	MinOrderAmount         float64    `json:"min_order_amount"`
	Currency               string     `json:"currency"`
	StackWithRechargeBonus bool       `json:"stack_with_recharge_bonus"`
	StackWithInvoice       *bool      `json:"stack_with_invoice"`
	ValidityType           string     `json:"validity_type"`
	ValidFrom              *time.Time `json:"valid_from"`
	ValidUntil             *time.Time `json:"valid_until"`
	ValidDays              *int       `json:"valid_days"`
	MaxPerUser             int        `json:"max_per_user"`
	Status                 string     `json:"status"`
}

type CouponTemplate struct {
	CouponTemplateInput
	ID        int64       `json:"id"`
	CreatedBy *int64      `json:"created_by"`
	CreatedAt time.Time   `json:"created_at"`
	UpdatedAt time.Time   `json:"updated_at"`
	Stats     CouponStats `json:"stats"`
	PlanNames []string    `json:"plan_names"`
}

type CouponStats struct {
	IssuedCount                   int64           `json:"issued_count"`
	AvailableCount                int64           `json:"available_count"`
	UnexpiredAvailableCount       int64           `json:"unexpired_available_count"`
	LockedCount                   int64           `json:"locked_count"`
	UsedCount                     int64           `json:"used_count"`
	RevokedCount                  int64           `json:"revoked_count"`
	HasOrderHistory               bool            `json:"has_order_history"`
	TotalDiscountAmountByCurrency CurrencyAmounts `json:"total_discount_amount_by_currency"`
}

type couponDB interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

type couponScanner interface {
	Scan(...any) error
}

func couponQuery[T any](ctx context.Context, db couponDB, scan func(couponScanner) (T, error), query string, args ...any) ([]T, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	result := make([]T, 0)
	for rows.Next() {
		item, err := scan(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func couponOne[T any](ctx context.Context, db couponDB, scan func(couponScanner) (T, error), query string, args ...any) (T, error) {
	rows, err := couponQuery(ctx, db, scan, query, args...)
	var empty T
	if err != nil {
		return empty, err
	}
	if len(rows) == 0 {
		return empty, sql.ErrNoRows
	}
	return rows[0], nil
}

func couponInt64(row couponScanner) (int64, error) {
	var value int64
	err := row.Scan(&value)
	return value, err
}

func couponPlaceholders(first, count int) string {
	params := make([]string, count)
	for i := range params {
		params[i] = fmt.Sprintf("$%d", first+i)
	}
	return strings.Join(params, ", ")
}

func couponPage(page, pageSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	return min(pageSize, 100), int(min(int64(page-1), 2147483647/int64(min(pageSize, 100)))) * min(pageSize, 100)
}

func (s *PaymentCouponService) inTx(ctx context.Context, fn func(*dbent.Tx) error) error {
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

const couponTemplateColumns = `id, code, name, description, scope, plan_ids, discount_type, discount_value,
	max_discount_amount, min_order_amount, currency, stack_with_recharge_bonus, stack_with_invoice,
	validity_type, valid_from, valid_until, valid_days, max_per_user, status, created_by, created_at, updated_at`

func couponTemplateScanFields(t *CouponTemplate, plans *[]byte) []any {
	return []any{&t.ID, &t.Code, &t.Name, &t.Description, &t.Scope, plans, &t.DiscountType, &t.DiscountValue,
		&t.MaxDiscountAmount, &t.MinOrderAmount, &t.Currency, &t.StackWithRechargeBonus, &t.StackWithInvoice,
		&t.ValidityType, &t.ValidFrom, &t.ValidUntil, &t.ValidDays, &t.MaxPerUser, &t.Status, &t.CreatedBy, &t.CreatedAt, &t.UpdatedAt}
}

func scanCouponTemplate(row couponScanner) (CouponTemplate, error) {
	var t CouponTemplate
	var plans []byte
	if err := row.Scan(couponTemplateScanFields(&t, &plans)...); err != nil {
		return t, err
	}
	return t, json.Unmarshal(plans, &t.PlanIDs)
}

func couponInvalidTemplate(field string) error {
	return errCouponInvalidTemplate.WithMetadata(map[string]string{"field": field})
}

func couponMoneyValid(value float64) bool {
	if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value >= 1e18 {
		return false
	}
	d := decimal.NewFromFloat(value)
	return d.Equal(d.Round(2))
}

func (in *CouponTemplateInput) normalize() {
	in.Code = strings.TrimSpace(in.Code)
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	in.PlanIDs = append([]int64{}, in.PlanIDs...)
	slices.Sort(in.PlanIDs)
	in.PlanIDs = slices.Compact(in.PlanIDs)
	if in.Currency == "" {
		in.Currency = "CNY"
	}
	if in.StackWithInvoice == nil {
		useInvoice := true
		in.StackWithInvoice = &useInvoice
	}
	if in.ValidityType == "" {
		in.ValidityType = CouponValidityFixedRange
	}
	if in.Status == "" {
		in.Status = CouponStatusActive
	}
}

func validateCouponTemplate(ctx context.Context, db couponDB, in CouponTemplateInput) error {
	switch {
	case in.Name == "" || utf8.RuneCountInString(in.Name) > 120:
		return couponInvalidTemplate("name")
	case utf8.RuneCountInString(in.Code) > 64:
		return couponInvalidTemplate("code")
	case in.Scope != CouponScopeSubscription && in.Scope != CouponScopeBalance && in.Scope != CouponScopeAll:
		return couponInvalidTemplate("scope")
	case len(in.PlanIDs) > 0 && in.Scope != CouponScopeSubscription:
		return couponInvalidTemplate("plan_ids")
	case in.DiscountType != CouponDiscountPercent && in.DiscountType != CouponDiscountFixedAmount:
		return couponInvalidTemplate("discount_type")
	case !couponMoneyValid(in.DiscountValue) || in.DiscountValue == 0 || (in.DiscountType == CouponDiscountPercent && in.DiscountValue >= 100):
		return couponInvalidTemplate("discount_value")
	case !couponMoneyValid(in.MinOrderAmount):
		return couponInvalidTemplate("min_order_amount")
	case in.MaxDiscountAmount != nil && !couponMoneyValid(*in.MaxDiscountAmount):
		return couponInvalidTemplate("max_discount_amount")
	case in.Currency != "CNY" && in.Currency != "USD" && in.Currency != CouponCurrencyAny:
		return couponInvalidTemplate("currency")
	case in.Currency == CouponCurrencyAny && (in.DiscountType == CouponDiscountFixedAmount || in.MinOrderAmount > 0 || (in.MaxDiscountAmount != nil && *in.MaxDiscountAmount > 0)):
		return couponInvalidTemplate("currency")
	case in.MaxPerUser < 1 || in.MaxPerUser > 100:
		return couponInvalidTemplate("max_per_user")
	case in.Status != CouponStatusActive && in.Status != CouponStatusDisabled:
		return couponInvalidTemplate("status")
	}
	switch in.ValidityType {
	case CouponValidityFixedRange:
		if in.ValidFrom != nil && in.ValidUntil != nil && !in.ValidUntil.After(*in.ValidFrom) {
			return couponInvalidTemplate("valid_until")
		}
		if in.ValidDays != nil {
			return couponInvalidTemplate("valid_days")
		}
	case CouponValidityRelativeDays:
		if in.ValidDays == nil || *in.ValidDays < 1 || *in.ValidDays > 3650 {
			return couponInvalidTemplate("valid_days")
		}
		if in.ValidFrom != nil || in.ValidUntil != nil {
			return couponInvalidTemplate("validity_type")
		}
	default:
		return couponInvalidTemplate("validity_type")
	}
	if len(in.PlanIDs) > 0 {
		args := make([]any, 0, len(in.PlanIDs))
		for _, id := range in.PlanIDs {
			if id <= 0 {
				return couponInvalidTemplate("plan_ids")
			}
			args = append(args, id)
		}
		count, err := couponOne(ctx, db, couponInt64, `SELECT COUNT(*) FROM subscription_plans WHERE id IN (`+couponPlaceholders(1, len(args))+`)`, args...)
		if err != nil {
			return err
		}
		if count != int64(len(args)) {
			return couponInvalidTemplate("plan_ids")
		}
	}
	return nil
}

func (in CouponTemplateInput) ruleArgs() []any {
	plans, _ := json.Marshal(in.PlanIDs)
	return []any{in.Code, in.Name, in.Description, in.Scope, string(plans), in.DiscountType, in.DiscountValue,
		in.MaxDiscountAmount, in.MinOrderAmount, in.Currency, in.StackWithRechargeBonus, *in.StackWithInvoice,
		in.ValidityType, in.ValidFrom, in.ValidUntil, in.ValidDays, in.MaxPerUser, in.Status}
}

func (s *PaymentCouponService) CreateTemplate(ctx context.Context, adminID int64, in CouponTemplateInput) (*CouponTemplate, error) {
	in.normalize()
	if in.Code == "" {
		var random [3]byte
		if _, err := rand.Read(random[:]); err != nil {
			return nil, err
		}
		in.Code = "CPN-" + time.Now().UTC().Format("20060102") + "-" + strings.ToUpper(hex.EncodeToString(random[:]))
	}
	if in.MaxPerUser == 0 {
		in.MaxPerUser = 1
	}
	var result CouponTemplate
	err := s.inTx(ctx, func(tx *dbent.Tx) error {
		if err := validateCouponTemplate(ctx, tx, in); err != nil {
			return err
		}
		now := time.Now().UTC()
		var err error
		result, err = couponOne(ctx, tx, scanCouponTemplate, `INSERT INTO payment_coupon_templates
			(code, name, description, scope, plan_ids, discount_type, discount_value, max_discount_amount, min_order_amount,
			 currency, stack_with_recharge_bonus, stack_with_invoice, validity_type, valid_from, valid_until, valid_days,
			 max_per_user, status, created_by, created_at, updated_at)
			VALUES (`+couponPlaceholders(1, 21)+`) ON CONFLICT (code) DO NOTHING RETURNING `+couponTemplateColumns,
			append(in.ruleArgs(), adminID, now, now)...)
		if errors.Is(err, sql.ErrNoRows) {
			return infraerrors.Conflict("COUPON_TEMPLATE_CODE_EXISTS", "coupon template code already exists")
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func (s *PaymentCouponService) UpdateTemplate(ctx context.Context, id int64, in CouponTemplateInput) (*CouponTemplate, error) {
	in.normalize()
	err := s.inTx(ctx, func(tx *dbent.Tx) error {
		old, err := lockCouponTemplate(ctx, tx, id)
		if err != nil {
			return err
		}
		if in.Code == "" {
			in.Code = old.Code
		}
		hasGrants, err := couponOne(ctx, tx, couponInt64, `SELECT COUNT(*) FROM user_coupons WHERE template_id = $1`, id)
		if err != nil {
			return err
		}
		if hasGrants > 0 {
			if !sameCouponRules(old.CouponTemplateInput, in) {
				return errCouponRulesImmutable
			}
			// A referenced plan may have been removed since the original validation.
			if in.Name == "" || utf8.RuneCountInString(in.Name) > 120 {
				return couponInvalidTemplate("name")
			}
			if in.MaxPerUser < 1 || in.MaxPerUser > 100 {
				return couponInvalidTemplate("max_per_user")
			}
			if in.Status != CouponStatusActive && in.Status != CouponStatusDisabled {
				return couponInvalidTemplate("status")
			}
			_, err = tx.ExecContext(ctx, `UPDATE payment_coupon_templates
				SET name=$1, description=$2, status=$3, max_per_user=$4, updated_at=$5 WHERE id=$6`,
				in.Name, in.Description, in.Status, in.MaxPerUser, time.Now().UTC(), id)
			return err
		}
		if err := validateCouponTemplate(ctx, tx, in); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE payment_coupon_templates
			SET code=$1, name=$2, description=$3, scope=$4, plan_ids=$5, discount_type=$6, discount_value=$7,
				max_discount_amount=$8, min_order_amount=$9, currency=$10, stack_with_recharge_bonus=$11,
				stack_with_invoice=$12, validity_type=$13, valid_from=$14, valid_until=$15, valid_days=$16,
				max_per_user=$17, status=$18, updated_at=$19 WHERE id=$20`, append(in.ruleArgs(), time.Now().UTC(), id)...)
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.GetTemplate(ctx, id)
}

func sameCouponRules(a, b CouponTemplateInput) bool {
	return a.Code == b.Code && a.Scope == b.Scope && slices.Equal(a.PlanIDs, b.PlanIDs) &&
		a.DiscountType == b.DiscountType && a.DiscountValue == b.DiscountValue &&
		equalCouponValue(a.MaxDiscountAmount, b.MaxDiscountAmount) && a.MinOrderAmount == b.MinOrderAmount &&
		a.Currency == b.Currency && a.StackWithRechargeBonus == b.StackWithRechargeBonus && equalCouponValue(a.StackWithInvoice, b.StackWithInvoice) &&
		a.ValidityType == b.ValidityType && sameCouponTime(a.ValidFrom, b.ValidFrom) &&
		sameCouponTime(a.ValidUntil, b.ValidUntil) && equalCouponValue(a.ValidDays, b.ValidDays)
}

func equalCouponValue[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func sameCouponTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

func lockCouponTemplate(ctx context.Context, tx *dbent.Tx, id int64) (CouponTemplate, error) {
	// A write lock serializes issuance and rule updates for this template on both dialects.
	t, err := couponOne(ctx, tx, scanCouponTemplate, `UPDATE payment_coupon_templates SET id=id WHERE id=$1 AND deleted_at IS NULL RETURNING `+couponTemplateColumns, id)
	if errors.Is(err, sql.ErrNoRows) {
		err = errCouponTemplateNotFound
	}
	return t, err
}

type DeleteCouponTemplateInput struct {
	RevokeAvailable bool   `json:"revoke_available"`
	Reason          string `json:"reason"`
}

type DeleteCouponTemplateResult struct {
	ID           int64  `json:"id"`
	Mode         string `json:"mode"`
	RevokedCount int64  `json:"revoked_count"`
}

const couponUnexpiredAvailableSQL = `status='available' AND (expires_at IS NULL OR expires_at > $1)`

func (s *PaymentCouponService) DeleteTemplate(ctx context.Context, templateID, adminID int64, input DeleteCouponTemplateInput) (*DeleteCouponTemplateResult, error) {
	result := DeleteCouponTemplateResult{ID: templateID}
	err := s.inTx(ctx, func(tx *dbent.Tx) error {
		if err := lockCouponTemplateForDeletion(ctx, tx, templateID); err != nil {
			return err
		}
		now := time.Now().UTC()
		var lockedCount, availableCount, usedCount int64
		var hasOrderHistory bool
		_, err := couponOne(ctx, tx, func(row couponScanner) (struct{}, error) {
			return struct{}{}, row.Scan(&availableCount, &lockedCount, &usedCount, &hasOrderHistory)
		}, `SELECT COUNT(CASE WHEN `+couponUnexpiredAvailableSQL+` THEN 1 END),
			COUNT(CASE WHEN status='locked' THEN 1 END), COUNT(CASE WHEN status='used' THEN 1 END),
			EXISTS (SELECT 1 FROM payment_order_coupons WHERE template_id=$2)
			FROM user_coupons WHERE template_id=$2`, now, templateID)
		if err != nil {
			return err
		}
		if lockedCount > 0 {
			return errCouponTemplateLocked.WithMetadata(map[string]string{"locked_count": strconv.FormatInt(lockedCount, 10)})
		}
		if availableCount > 0 {
			if !input.RevokeAvailable {
				return errCouponTemplateInUse.WithMetadata(map[string]string{"available_count": strconv.FormatInt(availableCount, 10)})
			}
			result.RevokedCount, err = revokeCouponsForTemplateDeletion(ctx, tx, templateID, adminID, now, strings.TrimSpace(input.Reason))
			if err != nil {
				return err
			}
		}
		if usedCount > 0 || hasOrderHistory {
			result.Mode = "soft"
			_, err = tx.ExecContext(ctx, `UPDATE payment_coupon_templates SET status='disabled', deleted_at=$1, updated_at=$1 WHERE id=$2`, now, templateID)
			return err
		}
		result.Mode = "hard"
		for _, query := range []string{
			`DELETE FROM user_coupons WHERE template_id=$1`,
			`DELETE FROM payment_coupon_issue_batches WHERE template_id=$1`,
			`DELETE FROM payment_coupon_templates WHERE id=$1`,
		} {
			if _, err := tx.ExecContext(ctx, query, templateID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func lockCouponTemplateForDeletion(ctx context.Context, tx *dbent.Tx, templateID int64) error {
	query := `SELECT id FROM payment_coupon_templates WHERE id=$1 AND deleted_at IS NULL FOR UPDATE`
	if tx.Client().Driver().Dialect() == dialect.SQLite {
		query = `UPDATE payment_coupon_templates SET id=id WHERE id=$1 AND deleted_at IS NULL RETURNING id`
	}
	_, err := couponOne(ctx, tx, couponInt64, query, templateID)
	if errors.Is(err, sql.ErrNoRows) {
		return errCouponTemplateNotFound
	}
	return err
}

func revokeCouponsForTemplateDeletion(ctx context.Context, tx *dbent.Tx, templateID, adminID int64, now time.Time, reason string) (int64, error) {
	if reason == "" {
		reason = "template deleted by admin"
	}
	counts := make(map[int64]int64)
	batchIDs, err := couponQuery(ctx, tx, func(row couponScanner) (sql.NullInt64, error) {
		var id sql.NullInt64
		err := row.Scan(&id)
		return id, err
	}, `UPDATE user_coupons SET status='revoked', revoked_at=$1, updated_at=$1, revoked_by=$2, revoke_reason=$3
		WHERE template_id=$4 AND `+couponUnexpiredAvailableSQL+` RETURNING issue_batch_id`, now, adminID, reason, templateID)
	if err != nil {
		return 0, err
	}
	for _, id := range batchIDs {
		if id.Valid {
			counts[id.Int64]++
		}
	}
	for batchID, count := range counts {
		if _, err := tx.ExecContext(ctx, `UPDATE payment_coupon_issue_batches SET revoked_count=revoked_count+$1,
			revoked_by=$2, revoked_at=$3 WHERE id=$4`, count, adminID, now, batchID); err != nil {
			return 0, err
		}
	}
	return int64(len(batchIDs)), nil
}

func (s *PaymentCouponService) SetTemplateStatus(ctx context.Context, id int64, status string) (*CouponTemplate, error) {
	if status != CouponStatusActive && status != CouponStatusDisabled {
		return nil, couponInvalidTemplate("status")
	}
	if _, err := s.client.ExecContext(ctx, `UPDATE payment_coupon_templates SET status=$1, updated_at=$2 WHERE id=$3 AND deleted_at IS NULL`,
		status, time.Now().UTC(), id); err != nil {
		return nil, err
	}
	return s.GetTemplate(ctx, id)
}

func (s *PaymentCouponService) GetTemplate(ctx context.Context, id int64) (*CouponTemplate, error) {
	t, err := couponOne(ctx, s.client, scanCouponTemplate, `SELECT `+couponTemplateColumns+` FROM payment_coupon_templates WHERE id=$1 AND deleted_at IS NULL`, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errCouponTemplateNotFound
	}
	if err != nil {
		return nil, err
	}
	stats, err := s.couponStats(ctx, []int64{id})
	if err != nil {
		return nil, err
	}
	t.Stats = stats[id]
	names, err := s.couponPlanNames(ctx, t.PlanIDs)
	if err != nil {
		return nil, err
	}
	t.PlanNames = matchingCouponPlanNames(t.PlanIDs, names)
	return &t, nil
}

func (s *PaymentCouponService) ListTemplates(ctx context.Context, status string, page, pageSize int) ([]CouponTemplate, int64, CouponStats, error) {
	items, total, summary, err := s.ListTemplatesFiltered(ctx, CouponTemplateFilter{Status: status}, page, pageSize)
	return items, total, summary.CouponStats, err
}

type CouponTemplateFilter struct {
	Status  string
	Scope   string
	Keyword string
}

type CouponTemplateSummary struct {
	CouponStats
	ActiveTemplateCount int64 `json:"active_template_count"`
}

func couponKeywordPattern(keyword string) string {
	return "%" + strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(strings.ToLower(keyword)) + "%"
}

func (s *PaymentCouponService) ListTemplatesFiltered(ctx context.Context, filters CouponTemplateFilter, page, pageSize int) ([]CouponTemplate, int64, CouponTemplateSummary, error) {
	filter := " WHERE deleted_at IS NULL"
	var args []any
	status := strings.TrimSpace(filters.Status)
	if status != "" && status != "all" {
		if status != CouponStatusActive && status != CouponStatusDisabled {
			return nil, 0, CouponTemplateSummary{}, couponInvalidTemplate("status")
		}
		filter += couponEqualFilter(&args, "status", status)
	}
	if scope := strings.TrimSpace(filters.Scope); scope != "" {
		if scope != CouponScopeSubscription && scope != CouponScopeBalance && scope != CouponScopeAll {
			return nil, 0, CouponTemplateSummary{}, couponInvalidTemplate("scope")
		}
		filter += couponEqualFilter(&args, "scope", scope)
	}
	if keyword := strings.TrimSpace(filters.Keyword); keyword != "" {
		filter += fmt.Sprintf(" AND (LOWER(code) LIKE $%d ESCAPE '!' OR LOWER(name) LIKE $%d ESCAPE '!')", len(args)+1, len(args)+1)
		args = append(args, couponKeywordPattern(keyword))
	}
	total, err := couponOne(ctx, s.client, couponInt64, "SELECT COUNT(*) FROM payment_coupon_templates"+filter, args...)
	if err != nil {
		return nil, 0, CouponTemplateSummary{}, err
	}
	limit, offset := couponPage(page, pageSize)
	clause := " ORDER BY created_at DESC, id DESC LIMIT " + fmt.Sprintf("$%d OFFSET $%d", len(args)+1, len(args)+2)
	items, err := couponQuery(ctx, s.client, scanCouponTemplate, "SELECT "+couponTemplateColumns+" FROM payment_coupon_templates"+filter+clause, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, CouponTemplateSummary{}, err
	}
	ids := make([]int64, 0, len(items)+1)
	ids = append(ids, 0)
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	stats, err := s.couponStats(ctx, ids)
	if err != nil {
		return nil, 0, CouponTemplateSummary{}, err
	}
	active, err := couponOne(ctx, s.client, couponInt64, `SELECT COUNT(*) FROM payment_coupon_templates WHERE status='active' AND deleted_at IS NULL`)
	if err != nil {
		return nil, 0, CouponTemplateSummary{}, err
	}
	var planIDs []int64
	for _, item := range items {
		planIDs = append(planIDs, item.PlanIDs...)
	}
	names, err := s.couponPlanNames(ctx, planIDs)
	if err != nil {
		return nil, 0, CouponTemplateSummary{}, err
	}
	for i := range items {
		items[i].Stats = stats[items[i].ID]
		items[i].PlanNames = matchingCouponPlanNames(items[i].PlanIDs, names)
	}
	return items, total, CouponTemplateSummary{CouponStats: stats[0], ActiveTemplateCount: active}, nil
}

func (s *PaymentCouponService) couponStats(ctx context.Context, ids []int64) (map[int64]CouponStats, error) {
	stats := make(map[int64]CouponStats, len(ids))
	args := make([]any, 0, len(ids))
	includeOverall := false
	for _, id := range ids {
		stats[id] = CouponStats{TotalDiscountAmountByCurrency: make(CurrencyAmounts)}
		if id == 0 {
			includeOverall = true
		} else {
			args = append(args, id)
		}
	}
	const countsSQL = `, COUNT(*),
		COUNT(CASE WHEN ` + couponUnexpiredAvailableSQL + ` AND starts_at <= $1 THEN 1 END),
		COUNT(CASE WHEN ` + couponUnexpiredAvailableSQL + ` THEN 1 END),
		COUNT(CASE WHEN status='locked' THEN 1 END), COUNT(CASE WHEN status='used' THEN 1 END),
		COUNT(CASE WHEN status='revoked' THEN 1 END) FROM user_coupons`
	const discountSQL = `, currency, SUM(CASE WHEN status IN ('consumed','refunded_kept','refunded_returned')
		THEN discount_amount END) FROM payment_order_coupons`
	const visibleTemplatesSQL = ` WHERE template_id IN (SELECT id FROM payment_coupon_templates WHERE deleted_at IS NULL)`
	var countQueries, discountQueries []string
	if includeOverall {
		countQueries = append(countQueries, "SELECT 0"+countsSQL+visibleTemplatesSQL)
		discountQueries = append(discountQueries, "SELECT 0"+discountSQL+visibleTemplatesSQL+" GROUP BY currency")
	}
	if len(args) > 0 {
		countQueries = append(countQueries, "SELECT template_id"+countsSQL+visibleTemplatesSQL+
			" AND template_id IN ("+couponPlaceholders(2, len(args))+") GROUP BY template_id")
		discountQueries = append(discountQueries, "SELECT template_id"+discountSQL+visibleTemplatesSQL+
			" AND template_id IN ("+couponPlaceholders(1, len(args))+") GROUP BY template_id,currency")
	}
	type statusCount struct {
		id int64
		CouponStats
	}
	counts, err := couponQuery(ctx, s.client, func(row couponScanner) (statusCount, error) {
		var v statusCount
		err := row.Scan(&v.id, &v.IssuedCount, &v.AvailableCount, &v.UnexpiredAvailableCount, &v.LockedCount, &v.UsedCount, &v.RevokedCount)
		return v, err
	}, strings.Join(countQueries, " UNION ALL "), append([]any{time.Now().UTC()}, args...)...)
	if err != nil {
		return nil, err
	}
	for _, row := range counts {
		row.TotalDiscountAmountByCurrency = stats[row.id].TotalDiscountAmountByCurrency
		stats[row.id] = row.CouponStats
	}
	type currencyTotal struct {
		id       int64
		currency string
		total    sql.NullFloat64
	}
	totals, err := couponQuery(ctx, s.client, func(row couponScanner) (currencyTotal, error) {
		var v currencyTotal
		err := row.Scan(&v.id, &v.currency, &v.total)
		return v, err
	}, strings.Join(discountQueries, " UNION ALL "), args...)
	if err != nil {
		return nil, err
	}
	for _, row := range totals {
		value := stats[row.id]
		value.HasOrderHistory = true
		if row.total.Valid {
			value.TotalDiscountAmountByCurrency[row.currency] = row.total.Float64
		}
		stats[row.id] = value
	}
	return stats, nil
}
