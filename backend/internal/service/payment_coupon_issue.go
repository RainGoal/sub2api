package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"entgo.io/ent/dialect"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/lib/pq"
)

type CouponIssueInput struct {
	TargetType         string                 `json:"target_type"`
	UserIDs            []int64                `json:"user_ids"`
	Identifiers        []string               `json:"identifiers"`
	Filter             *CouponIssueUserFilter `json:"filter"`
	ExcludeUserIDs     []int64                `json:"exclude_user_ids"`
	ExcludeIdentifiers []string               `json:"exclude_identifiers"`
	GrantNote          string                 `json:"grant_note"`
	Remark             string                 `json:"remark"`
}

type CouponIssuePreview struct {
	RequestedCount            int64    `json:"requested_count"`
	IssuedCount               int64    `json:"issued_count"`
	SkippedCount              int64    `json:"skipped_count"`
	InactiveCount             int64    `json:"inactive_count"`
	MaxPerUserCount           int64    `json:"max_per_user_count"`
	MissingIdentifiers        []string `json:"missing_identifiers"`
	ExcludedCount             int64    `json:"excluded_count"`
	MissingExcludeIdentifiers []string `json:"missing_exclude_identifiers"`
}

type CouponIssueBatch struct {
	ID             int64      `json:"id"`
	TemplateID     int64      `json:"template_id"`
	TargetType     string     `json:"target_type"`
	RequestedCount int64      `json:"requested_count"`
	IssuedCount    int64      `json:"issued_count"`
	SkippedCount   int64      `json:"skipped_count"`
	GrantNote      string     `json:"grant_note"`
	Remark         string     `json:"remark"`
	IssuedBy       int64      `json:"issued_by"`
	RevokedCount   int64      `json:"revoked_count"`
	RevokedBy      *int64     `json:"revoked_by"`
	RevokedAt      *time.Time `json:"revoked_at"`
	CreatedAt      time.Time  `json:"created_at"`
}

const couponBatchColumns = `id, template_id, target_type, requested_count, issued_count, skipped_count, grant_note, remark, issued_by, revoked_count, revoked_by, revoked_at, created_at`

func scanCouponBatch(row couponScanner) (CouponIssueBatch, error) {
	var b CouponIssueBatch
	err := row.Scan(&b.ID, &b.TemplateID, &b.TargetType, &b.RequestedCount, &b.IssuedCount, &b.SkippedCount,
		&b.GrantNote, &b.Remark, &b.IssuedBy, &b.RevokedCount, &b.RevokedBy, &b.RevokedAt, &b.CreatedAt)
	return b, err
}

func (in *CouponIssueInput) validate() error {
	in.GrantNote = strings.TrimSpace(in.GrantNote)
	if utf8.RuneCountInString(in.GrantNote) > 200 {
		return couponInvalidIssueField("grant_note")
	}
	switch in.TargetType {
	case CouponTargetSpecificUsers:
		return nil
	case CouponTargetAllActiveUsers:
	case CouponTargetFilteredUsers:
		if in.Filter == nil {
			return couponInvalidIssueField("filter")
		}
		if err := in.Filter.validate(); err != nil {
			return err
		}
	default:
		return couponInvalidIssueField("target_type")
	}
	const maxExclusions = 2000
	if len(in.ExcludeUserIDs)+len(in.ExcludeIdentifiers) > maxExclusions {
		return errCouponInvalidIssue.WithMetadata(map[string]string{"field": "exclude_identifiers", "max": strconv.Itoa(maxExclusions)})
	}
	return nil
}

func (in CouponIssueInput) scopeFilter() CouponIssueUserFilter {
	if in.TargetType == CouponTargetFilteredUsers && in.Filter != nil {
		return *in.Filter
	}
	return CouponIssueUserFilter{}
}

type couponIssueTarget struct {
	id       int64
	email    string
	status   string
	holdings int64
}

const couponHoldingsSQL = `(SELECT COUNT(*) FROM user_coupons c WHERE c.template_id=$1 AND c.user_id=u.id AND c.status<>'revoked')`
const couponActiveUsersSQL = ` FROM users u WHERE u.deleted_at IS NULL AND u.status='active'`

func couponIssueIdentifiers(ids []int64, identifiers []string) []string {
	targets := make([]string, 0, len(ids)+len(identifiers))
	seen := make(map[string]bool)
	add := func(value string) {
		value = strings.ToLower(strings.TrimSpace(value))
		if id, err := strconv.ParseInt(value, 10, 64); err == nil && id > 0 {
			value = strconv.FormatInt(id, 10)
		}
		if value != "" && !seen[value] {
			seen[value] = true
			targets = append(targets, value)
		}
	}
	for _, id := range ids {
		add(strconv.FormatInt(id, 10))
	}
	for _, identifier := range identifiers {
		add(identifier)
	}
	return targets
}

func resolveCouponIssueUsers(ctx context.Context, db couponDB, templateID int64, targets []string) ([]couponIssueTarget, []string, error) {
	matches := make(map[string]couponIssueTarget)
	// Keep placeholders within both database dialects' parameter limits.
	for first := 0; first < len(targets); first += 500 {
		chunk := targets[first:min(first+500, len(targets))]
		args := []any{templateID}
		for _, target := range chunk {
			args = append(args, target)
		}
		params := couponPlaceholders(2, len(chunk))
		users, err := couponQuery(ctx, db, func(row couponScanner) (couponIssueTarget, error) {
			var u couponIssueTarget
			err := row.Scan(&u.id, &u.email, &u.status, &u.holdings)
			return u, err
		}, `SELECT u.id, LOWER(u.email), u.status, `+couponHoldingsSQL+` FROM users u WHERE u.deleted_at IS NULL
			AND (CAST(u.id AS TEXT) IN (`+params+`) OR LOWER(u.email) IN (`+params+`)) ORDER BY u.id`, args...)
		if err != nil {
			return nil, nil, err
		}
		for _, user := range users {
			matches[strconv.FormatInt(user.id, 10)] = user
			if _, exists := matches[user.email]; !exists {
				matches[user.email] = user
			}
		}
	}
	resolved := make(map[int64]bool)
	users := make([]couponIssueTarget, 0, len(targets))
	missing := []string{}
	for _, identifier := range targets {
		user, found := matches[identifier]
		switch {
		case !found:
			missing = append(missing, identifier)
		case resolved[user.id]:
			continue
		default:
			resolved[user.id] = true
			users = append(users, user)
		}
	}
	return users, missing, nil
}

type couponIssuePlan struct {
	preview     CouponIssuePreview
	eligibleIDs []int64
	excludedIDs []int64
}

func couponIssueExclusionSQL(args *[]any, ids []int64) string {
	if len(ids) == 0 {
		return "FALSE"
	}
	params := couponPlaceholders(len(*args)+1, len(ids))
	for _, id := range ids {
		*args = append(*args, id)
	}
	return `u.id IN (` + params + `)`
}

func previewCouponIssue(ctx context.Context, db couponDB, t CouponTemplate, in CouponIssueInput, now time.Time) (couponIssuePlan, error) {
	plan := couponIssuePlan{preview: CouponIssuePreview{MissingIdentifiers: []string{}, MissingExcludeIdentifiers: []string{}}}
	if t.Status != CouponStatusActive {
		return plan, infraerrors.Conflict("COUPON_TEMPLATE_DISABLED", "coupon template is disabled")
	}
	if in.TargetType != CouponTargetSpecificUsers {
		targets := couponIssueIdentifiers(in.ExcludeUserIDs, in.ExcludeIdentifiers)
		users, missing, err := resolveCouponIssueUsers(ctx, db, t.ID, targets)
		if err != nil {
			return plan, err
		}
		for _, user := range users {
			plan.excludedIDs = append(plan.excludedIDs, user.id)
		}
		filter := in.scopeFilter()
		args := []any{t.ID, t.MaxPerUser}
		eligible := couponHoldingsSQL + ` < $2`
		eligibilityFilter := ""
		if filter.EligibleOnly {
			eligibilityFilter = eligible
		}
		where := couponIssueUsersWhere(filter, now, &args, eligibilityFilter)
		excluded := couponIssueExclusionSQL(&args, plan.excludedIDs)
		preview, err := couponOne(ctx, db, func(row couponScanner) (CouponIssuePreview, error) {
			v := plan.preview
			err := row.Scan(&v.RequestedCount, &v.ExcludedCount, &v.IssuedCount)
			return v, err
		}, `SELECT COUNT(*), COUNT(CASE WHEN `+excluded+` THEN 1 END),
			COUNT(CASE WHEN NOT (`+excluded+`) AND `+eligible+` THEN 1 END)`+where, args...)
		preview.MissingExcludeIdentifiers = missing
		preview.SkippedCount = preview.RequestedCount - preview.IssuedCount
		preview.MaxPerUserCount = preview.SkippedCount - preview.ExcludedCount
		plan.preview = preview
		return plan, err
	}
	targets := couponIssueIdentifiers(in.UserIDs, in.Identifiers)
	if len(targets) == 0 {
		return plan, couponInvalidIssueField("identifiers")
	}
	users, missing, err := resolveCouponIssueUsers(ctx, db, t.ID, targets)
	if err != nil {
		return plan, err
	}
	preview := plan.preview
	preview.MissingIdentifiers = missing
	for _, user := range users {
		switch {
		case user.status != CouponStatusActive:
			preview.InactiveCount++
		case user.holdings >= int64(t.MaxPerUser):
			preview.MaxPerUserCount++
		default:
			plan.eligibleIDs = append(plan.eligibleIDs, user.id)
		}
	}
	preview.RequestedCount = int64(len(users) + len(missing))
	preview.IssuedCount = int64(len(plan.eligibleIDs))
	preview.SkippedCount = preview.RequestedCount - preview.IssuedCount
	plan.preview = preview
	return plan, nil
}

func (s *PaymentCouponService) PreviewIssueCoupons(ctx context.Context, templateID int64, in CouponIssueInput) (CouponIssuePreview, error) {
	if err := in.validate(); err != nil {
		return CouponIssuePreview{}, err
	}
	t, err := couponOne(ctx, s.client, scanCouponTemplate, `SELECT `+couponTemplateColumns+` FROM payment_coupon_templates WHERE id=$1 AND deleted_at IS NULL`, templateID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			err = errCouponTemplateNotFound
		}
		return CouponIssuePreview{}, err
	}
	plan, err := previewCouponIssue(ctx, s.client, t, in, time.Now().UTC())
	return plan.preview, err
}

func (s *PaymentCouponService) inCouponIssueTx(ctx context.Context, in CouponIssueInput, fn func(*dbent.Tx) error) error {
	scoped := in.TargetType == CouponTargetFilteredUsers ||
		(in.TargetType == CouponTargetAllActiveUsers && (len(in.ExcludeUserIDs) > 0 || len(in.ExcludeIdentifiers) > 0))
	if !scoped || s.client.Driver().Dialect() != dialect.Postgres {
		return s.inTx(ctx, fn)
	}
	// Preserve the same account, subscription and holdings snapshot for counts and inserts.
	tx, err := s.client.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err = fn(tx); err == nil {
		err = tx.Commit()
	}
	var postgresErr *pq.Error
	if errors.As(err, &postgresErr) && postgresErr.Code == "40001" {
		return infraerrors.Conflict("COUPON_ISSUE_SCOPE_CHANGED", "coupon recipients changed; preview again before issuing")
	}
	return err
}

func (s *PaymentCouponService) IssueCoupons(ctx context.Context, templateID, adminID int64, in CouponIssueInput) (*CouponIssueBatch, CouponIssuePreview, error) {
	if err := in.validate(); err != nil {
		return nil, CouponIssuePreview{}, err
	}
	var batch CouponIssueBatch
	var preview CouponIssuePreview
	err := s.inCouponIssueTx(ctx, in, func(tx *dbent.Tx) error {
		t, err := lockCouponTemplate(ctx, tx, templateID)
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		plan, err := previewCouponIssue(ctx, tx, t, in, now)
		preview = plan.preview
		if err != nil {
			return err
		}
		batchID, err := couponOne(ctx, tx, couponInt64, `INSERT INTO payment_coupon_issue_batches
			(template_id,target_type,requested_count,grant_note,remark,issued_by,created_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`,
			templateID, in.TargetType, preview.RequestedCount, in.GrantNote, in.Remark, adminID, now)
		if err != nil {
			return err
		}
		starts, expires := couponGrantWindow(t, now)
		status := CouponStatusAvailable
		if expires != nil && !expires.After(now) {
			status = CouponStatusExpired
		}
		insert := `INSERT INTO user_coupons
			(template_id,issue_batch_id,user_id,grant_note,starts_at,expires_at,created_at,updated_at,status)
			SELECT $1,$2,u.id,$3,$4,$5,$6,$6,$7`
		args := []any{templateID, batchID, in.GrantNote, starts, expires, now, status}
		var issued int64
		if in.TargetType != CouponTargetSpecificUsers {
			args = append(args, t.MaxPerUser)
			where := couponIssueUsersWhere(in.scopeFilter(), now, &args, couponHoldingsSQL+` < $8`)
			if len(plan.excludedIDs) > 0 {
				where += ` AND NOT (` + couponIssueExclusionSQL(&args, plan.excludedIDs) + `)`
			}
			r, err := tx.ExecContext(ctx, insert+where, args...)
			if err != nil {
				return err
			}
			issued, err = r.RowsAffected()
			if err != nil {
				return err
			}
			if preview.RequestedCount < issued {
				preview.RequestedCount = issued
			}
			preview.MaxPerUserCount = preview.RequestedCount - preview.ExcludedCount - issued
		} else {
			eligible := plan.eligibleIDs
			for first := 0; first < len(eligible); first += 500 {
				chunk := eligible[first:min(first+500, len(eligible))]
				chunkArgs := append([]any{}, args...)
				for _, userID := range chunk {
					chunkArgs = append(chunkArgs, userID)
				}
				r, err := tx.ExecContext(ctx, insert+couponActiveUsersSQL+` AND u.id IN (`+couponPlaceholders(8, len(chunk))+`)`, chunkArgs...)
				if err != nil {
					return err
				}
				count, err := r.RowsAffected()
				if err != nil {
					return err
				}
				issued += count
			}
			preview.InactiveCount += preview.IssuedCount - issued
		}
		preview.IssuedCount = issued
		preview.SkippedCount = preview.RequestedCount - issued
		batch, err = couponOne(ctx, tx, scanCouponBatch, `UPDATE payment_coupon_issue_batches
			SET requested_count=$1,issued_count=$2,skipped_count=$3 WHERE id=$4 RETURNING `+couponBatchColumns,
			preview.RequestedCount, issued, preview.SkippedCount, batchID)
		return err
	})
	if err != nil {
		return nil, preview, err
	}
	return &batch, preview, nil
}

func couponGrantWindow(t CouponTemplate, now time.Time) (time.Time, *time.Time) {
	if t.ValidityType == CouponValidityRelativeDays {
		expires := now.AddDate(0, 0, *t.ValidDays)
		return now, &expires
	}
	if t.ValidFrom != nil {
		now = t.ValidFrom.UTC()
	}
	if t.ValidUntil == nil {
		return now, nil
	}
	expires := t.ValidUntil.UTC()
	return now, &expires
}

func (s *PaymentCouponService) ListIssueBatches(ctx context.Context, templateID int64, page, pageSize int) ([]CouponIssueBatch, int64, error) {
	total, err := couponOne(ctx, s.client, couponInt64, `SELECT COUNT(*) FROM payment_coupon_issue_batches WHERE template_id=$1`, templateID)
	if err != nil {
		return nil, 0, err
	}
	limit, offset := couponPage(page, pageSize)
	batches, err := couponQuery(ctx, s.client, scanCouponBatch, `SELECT `+couponBatchColumns+` FROM payment_coupon_issue_batches
		WHERE template_id=$1 ORDER BY created_at DESC,id DESC LIMIT $2 OFFSET $3`, templateID, limit, offset)
	return batches, total, err
}

func (s *PaymentCouponService) RevokeIssueBatch(ctx context.Context, batchID, adminID int64, reason string) (*CouponIssueBatch, error) {
	var batch CouponIssueBatch
	err := s.inTx(ctx, func(tx *dbent.Tx) error {
		now := time.Now().UTC()
		r, err := tx.ExecContext(ctx, `UPDATE user_coupons SET status='revoked',revoked_by=$1,revoked_at=$2,revoke_reason=$3,updated_at=$2
			WHERE issue_batch_id=$4 AND status='available'`, adminID, now, strings.TrimSpace(reason), batchID)
		if err != nil {
			return err
		}
		count, err := r.RowsAffected()
		if err != nil {
			return err
		}
		batch, err = couponOne(ctx, tx, scanCouponBatch, `UPDATE payment_coupon_issue_batches SET revoked_count=revoked_count+$1,
			revoked_by=CASE WHEN $1>0 OR revoked_at IS NULL THEN $2 ELSE revoked_by END,
			revoked_at=CASE WHEN $1>0 OR revoked_at IS NULL THEN $3 ELSE revoked_at END WHERE id=$4 RETURNING `+couponBatchColumns,
			count, adminID, now, batchID)
		if errors.Is(err, sql.ErrNoRows) {
			return infraerrors.NotFound("COUPON_BATCH_NOT_FOUND", "coupon issue batch not found")
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return &batch, nil
}

func (s *PaymentCouponService) RevokeUserCoupon(ctx context.Context, id, adminID int64, reason string) error {
	r, err := s.client.ExecContext(ctx, `UPDATE user_coupons SET status='revoked',revoked_by=$1,revoked_at=$2,revoke_reason=$3,updated_at=$2
		WHERE id=$4 AND status='available'`, adminID, time.Now().UTC(), strings.TrimSpace(reason), id)
	if err != nil {
		return err
	}
	count, err := r.RowsAffected()
	if err == nil && count != 1 {
		return ErrCouponUnavailable
	}
	return err
}

func couponEqualFilter(args *[]any, column string, value any) string {
	*args = append(*args, value)
	return fmt.Sprintf(" AND %s=$%d", column, len(*args))
}
