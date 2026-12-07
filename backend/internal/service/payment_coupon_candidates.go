package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
)

type CouponIssueUserFilter struct {
	Keyword             string     `json:"keyword" form:"keyword"`
	Role                string     `json:"role" form:"role"`
	SubscriptionStatus  string     `json:"subscription_status" form:"subscription_status"`
	SubscriptionGroupID int64      `json:"subscription_group_id" form:"subscription_group_id"`
	HasRecharged        *bool      `json:"has_recharged" form:"has_recharged"`
	MinTotalRecharged   *float64   `json:"min_total_recharged" form:"min_total_recharged"`
	MinBalance          *float64   `json:"min_balance" form:"min_balance"`
	RegisteredAfter     *time.Time `json:"registered_after" form:"registered_after"`
	RegisteredBefore    *time.Time `json:"registered_before" form:"registered_before"`
	ActiveWithinDays    *int       `json:"active_within_days" form:"active_within_days"`
	EligibleOnly        bool       `json:"eligible_only" form:"eligible_only"`
}

type CouponIssueCandidate struct {
	ID                       int64      `json:"id"`
	Email                    string     `json:"email"`
	Username                 string     `json:"username"`
	Role                     string     `json:"role"`
	Notes                    string     `json:"notes"`
	Balance                  float64    `json:"balance"`
	TotalRecharged           float64    `json:"total_recharged"`
	CreatedAt                time.Time  `json:"created_at"`
	LastActiveAt             *time.Time `json:"last_active_at"`
	ActiveSubscriptionGroups []string   `json:"active_subscription_groups"`
	Holdings                 int64      `json:"holdings"`
	MaxPerUser               int        `json:"max_per_user"`
	Eligible                 bool       `json:"eligible"`
}

func couponInvalidIssueField(field string) error {
	return errCouponInvalidIssue.WithMetadata(map[string]string{"field": field})
}

func (f CouponIssueUserFilter) validate() error {
	switch {
	case f.Role != "" && f.Role != domain.RoleUser && f.Role != domain.RoleAdmin:
		return couponInvalidIssueField("role")
	case f.SubscriptionStatus != "" && f.SubscriptionStatus != "active" && f.SubscriptionStatus != "none":
		return couponInvalidIssueField("subscription_status")
	case f.SubscriptionGroupID < 0:
		return couponInvalidIssueField("subscription_group_id")
	case !validCouponIssueAmount(f.MinTotalRecharged):
		return couponInvalidIssueField("min_total_recharged")
	case !validCouponIssueAmount(f.MinBalance):
		return couponInvalidIssueField("min_balance")
	case f.ActiveWithinDays != nil && (*f.ActiveWithinDays < 1 || *f.ActiveWithinDays > 3650):
		return couponInvalidIssueField("active_within_days")
	case f.RegisteredAfter != nil && f.RegisteredBefore != nil && f.RegisteredAfter.After(*f.RegisteredBefore):
		return couponInvalidIssueField("registered_after")
	default:
		return nil
	}
}

func validCouponIssueAmount(value *float64) bool {
	return value == nil || (*value >= 0 && !math.IsInf(*value, 0))
}

func couponBind(args *[]any, value any) string {
	*args = append(*args, value)
	return fmt.Sprintf("$%d", len(*args))
}

// Match the active subscription predicate in userSubscriptionRepository.ListActiveByUserID.
const couponActiveSubscriptionSQL = `us.deleted_at IS NULL AND us.status='active' AND us.expires_at > `

func couponIssueUsersWhere(f CouponIssueUserFilter, now time.Time, args *[]any, eligibility string) string {
	where := couponActiveUsersSQL
	if keyword := strings.TrimSpace(f.Keyword); keyword != "" {
		p := couponBind(args, couponKeywordPattern(keyword))
		where += ` AND (LOWER(u.email) LIKE ` + p + ` ESCAPE '!' OR LOWER(u.username) LIKE ` + p +
			` ESCAPE '!' OR LOWER(u.notes) LIKE ` + p + ` ESCAPE '!'`
		if id, err := strconv.ParseInt(strings.TrimPrefix(keyword, "#"), 10, 64); err == nil && id > 0 {
			where += ` OR u.id=` + couponBind(args, id)
		}
		where += `)`
	}
	if f.Role != "" {
		where += ` AND u.role=` + couponBind(args, f.Role)
	}
	if f.SubscriptionStatus != "" || f.SubscriptionGroupID > 0 {
		sub := `EXISTS (SELECT 1 FROM user_subscriptions us WHERE us.user_id=u.id AND ` +
			couponActiveSubscriptionSQL + couponBind(args, now)
		if f.SubscriptionStatus == "none" {
			where += ` AND NOT ` + sub + `)`
		} else if f.SubscriptionGroupID == 0 {
			where += ` AND ` + sub + `)`
		}
		if f.SubscriptionGroupID > 0 {
			where += ` AND ` + sub + ` AND us.group_id=` + couponBind(args, f.SubscriptionGroupID) + `)`
		}
	}
	if f.HasRecharged != nil {
		if *f.HasRecharged {
			where += ` AND u.total_recharged > 0`
		} else {
			where += ` AND u.total_recharged <= 0`
		}
	}
	if f.MinTotalRecharged != nil {
		where += ` AND u.total_recharged >= ` + couponBind(args, *f.MinTotalRecharged)
	}
	if f.MinBalance != nil {
		where += ` AND u.balance >= ` + couponBind(args, *f.MinBalance)
	}
	if f.RegisteredAfter != nil {
		where += ` AND u.created_at >= ` + couponBind(args, f.RegisteredAfter.UTC())
	}
	if f.RegisteredBefore != nil {
		where += ` AND u.created_at <= ` + couponBind(args, f.RegisteredBefore.UTC())
	}
	if f.ActiveWithinDays != nil {
		where += ` AND u.last_active_at >= ` + couponBind(args, now.AddDate(0, 0, -*f.ActiveWithinDays))
	}
	if eligibility != "" {
		where += ` AND ` + eligibility
	}
	return where
}

func (s *PaymentCouponService) ListIssueCandidates(ctx context.Context, templateID int64, filter CouponIssueUserFilter, page, pageSize int) ([]CouponIssueCandidate, int64, error) {
	if err := filter.validate(); err != nil {
		return nil, 0, err
	}
	maxPerUser, err := couponOne(ctx, s.client, couponInt64, `SELECT max_per_user FROM payment_coupon_templates WHERE id=$1 AND deleted_at IS NULL`, templateID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, errCouponTemplateNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	now := time.Now().UTC()
	args := []any{templateID}
	eligibility := ""
	if filter.EligibleOnly {
		eligibility = couponHoldingsSQL + ` < ` + couponBind(&args, maxPerUser)
	}
	if !filter.EligibleOnly {
		args = nil
	}
	from := couponIssueUsersWhere(filter, now, &args, eligibility)
	total, err := couponOne(ctx, s.client, couponInt64, `SELECT COUNT(*)`+from, args...)
	if err != nil {
		return nil, 0, err
	}
	if !filter.EligibleOnly {
		args = []any{templateID}
		from = couponIssueUsersWhere(filter, now, &args, eligibility)
	}
	limit, offset := couponPage(page, pageSize)
	pagination := ` ORDER BY u.id DESC LIMIT ` + couponBind(&args, limit) + ` OFFSET ` + couponBind(&args, offset)
	items, err := couponQuery(ctx, s.client, func(row couponScanner) (CouponIssueCandidate, error) {
		c := CouponIssueCandidate{MaxPerUser: int(maxPerUser), ActiveSubscriptionGroups: []string{}}
		err := row.Scan(&c.ID, &c.Email, &c.Username, &c.Role, &c.Notes, &c.Balance, &c.TotalRecharged, &c.CreatedAt, &c.LastActiveAt, &c.Holdings)
		c.Eligible = c.Holdings < maxPerUser
		return c, err
	}, `SELECT u.id, u.email, u.username, u.role, u.notes, u.balance, u.total_recharged, u.created_at, u.last_active_at, `+
		couponHoldingsSQL+from+pagination, args...)
	if err != nil {
		return nil, 0, err
	}
	if len(items) > 0 {
		if err := s.loadCouponCandidateGroups(ctx, items, now); err != nil {
			return nil, 0, err
		}
	}
	return items, total, nil
}

func (s *PaymentCouponService) loadCouponCandidateGroups(ctx context.Context, items []CouponIssueCandidate, now time.Time) error {
	args := []any{now}
	byID := make(map[int64]*CouponIssueCandidate, len(items))
	for i := range items {
		args = append(args, items[i].ID)
		byID[items[i].ID] = &items[i]
	}
	rows, err := s.client.QueryContext(ctx, `SELECT DISTINCT us.user_id, g.name
		FROM user_subscriptions us JOIN groups g ON g.id=us.group_id AND g.deleted_at IS NULL
		WHERE `+couponActiveSubscriptionSQL+`$1 AND us.user_id IN (`+couponPlaceholders(2, len(items))+`)
		ORDER BY us.user_id, g.name`, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return err
		}
		c := byID[id]
		c.ActiveSubscriptionGroups = append(c.ActiveSubscriptionGroups, name)
	}
	return rows.Err()
}
