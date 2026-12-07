package service

import (
	"context"
	"fmt"
	"math"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/stretchr/testify/require"
)

func couponFilterValue[T any](value T) *T { return &value }

func TestListCouponIssueCandidatesFilters(t *testing.T) {
	ctx := context.Background()
	s := newCouponTestService(t)
	tpl := couponFixtureTemplate(t, s)
	now := time.Now().UTC().Truncate(time.Second)
	registered := now.AddDate(0, 0, -10)
	lastActive := now.Add(-time.Hour)
	expires := now.AddDate(0, 0, 30)
	pro, err := s.client.Group.Create().SetName("Pro").SetSubscriptionType("subscription").Save(ctx)
	require.NoError(t, err)
	extra, err := s.client.Group.Create().SetName("Extra").SetSubscriptionType("subscription").Save(ctx)
	require.NoError(t, err)
	extraExpired, err := s.client.Group.Create().SetName("Expired").SetSubscriptionType("subscription").Save(ctx)
	require.NoError(t, err)

	newUser := func(name string) *dbent.UserCreate {
		return s.client.User.Create().SetEmail(name + "@example.com").SetUsername(name).
			SetPasswordHash("test").SetRole("admin").SetNotes("coupon%candidate").SetBalance(21).
			SetTotalRecharged(42).SetCreatedAt(registered).SetLastActiveAt(lastActive)
	}
	subscribe := func(userID, groupID int64, ends time.Time, deletedAt *time.Time) {
		t.Helper()
		_, err := s.client.UserSubscription.Create().SetUserID(userID).SetGroupID(groupID).
			SetStartsAt(registered).SetExpiresAt(ends).SetNillableDeletedAt(deletedAt).Save(ctx)
		require.NoError(t, err)
	}
	createWithSubscription := func(builder *dbent.UserCreate, groupID int64, ends time.Time, deletedAt *time.Time) *dbent.User {
		t.Helper()
		user, err := builder.Save(ctx)
		require.NoError(t, err)
		subscribe(user.ID, groupID, ends, deletedAt)
		return user
	}

	match := createWithSubscription(newUser("match"), pro.ID, expires, nil)
	subscribe(match.ID, extra.ID, expires, nil)
	subscribe(match.ID, extraExpired.ID, now.Add(-time.Hour), nil)
	held := createWithSubscription(newUser("held"), pro.ID, expires, nil)
	couponFixtureGrant(t, s, tpl.ID, held.ID)
	createWithSubscription(newUser("wrong-keyword").SetNotes("couponcandidate"), pro.ID, expires, nil)
	createWithSubscription(newUser("wrong-role").SetRole("user"), pro.ID, expires, nil)
	expiredSub := createWithSubscription(newUser("expired-sub"), pro.ID, now.Add(-time.Hour), nil)
	deletedSub := createWithSubscription(newUser("deleted-sub"), pro.ID, expires, &now)
	createWithSubscription(newUser("wrong-group"), extra.ID, expires, nil)
	unrecharged := createWithSubscription(newUser("unrecharged").SetTotalRecharged(0), pro.ID, expires, nil)
	createWithSubscription(newUser("low-recharge").SetTotalRecharged(5), pro.ID, expires, nil)
	createWithSubscription(newUser("low-balance").SetBalance(10), pro.ID, expires, nil)
	createWithSubscription(newUser("registered-early").SetCreatedAt(now.AddDate(0, 0, -12)), pro.ID, expires, nil)
	createWithSubscription(newUser("registered-late").SetCreatedAt(now), pro.ID, expires, nil)
	createWithSubscription(newUser("active-too-long-ago").SetLastActiveAt(now.AddDate(0, 0, -9)), pro.ID, expires, nil)
	createWithSubscription(newUser("disabled").SetStatus("disabled"), pro.ID, expires, nil)
	createWithSubscription(newUser("deleted").SetDeletedAt(now), pro.ID, expires, nil)

	filter := CouponIssueUserFilter{
		Keyword: "%Candidate", Role: "admin", SubscriptionStatus: "active", SubscriptionGroupID: pro.ID,
		HasRecharged: couponFilterValue(true), MinTotalRecharged: couponFilterValue(42.0), MinBalance: couponFilterValue(21.0),
		RegisteredAfter: &registered, RegisteredBefore: &registered, ActiveWithinDays: couponFilterValue(7), EligibleOnly: true,
	}
	items, total, err := s.ListIssueCandidates(ctx, tpl.ID, filter, 1, 20)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, items, 1)
	item := items[0]
	require.Equal(t, match.ID, item.ID)
	require.Equal(t, match.Email, item.Email)
	require.Equal(t, match.Username, item.Username)
	require.Equal(t, "admin", item.Role)
	require.Equal(t, "coupon%candidate", item.Notes)
	require.Equal(t, 21.0, item.Balance)
	require.Equal(t, 42.0, item.TotalRecharged)
	require.True(t, item.CreatedAt.Equal(registered))
	require.NotNil(t, item.LastActiveAt)
	require.True(t, item.LastActiveAt.Equal(lastActive))
	require.ElementsMatch(t, []string{"Pro", "Extra"}, item.ActiveSubscriptionGroups)
	require.Zero(t, item.Holdings)
	require.Equal(t, 1, item.MaxPerUser)
	require.True(t, item.Eligible)

	filter.EligibleOnly = false
	items, total, err = s.ListIssueCandidates(ctx, tpl.ID, filter, 1, 1)
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.Len(t, items, 1)
	require.Equal(t, held.ID, items[0].ID)
	require.EqualValues(t, 1, items[0].Holdings)
	require.False(t, items[0].Eligible)
	items, total, err = s.ListIssueCandidates(ctx, tpl.ID, filter, 2, 1)
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.Len(t, items, 1)
	require.Equal(t, match.ID, items[0].ID)

	items, total, err = s.ListIssueCandidates(ctx, tpl.ID, CouponIssueUserFilter{SubscriptionStatus: "none"}, 1, 20)
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.Len(t, items, 2)
	require.Equal(t, deletedSub.ID, items[0].ID)
	require.Equal(t, expiredSub.ID, items[1].ID)
	require.Empty(t, items[0].ActiveSubscriptionGroups)
	require.Empty(t, items[1].ActiveSubscriptionGroups)

	items, total, err = s.ListIssueCandidates(ctx, tpl.ID, CouponIssueUserFilter{SubscriptionStatus: "none", SubscriptionGroupID: pro.ID}, 1, 20)
	require.NoError(t, err)
	require.Zero(t, total)
	require.Empty(t, items)

	items, total, err = s.ListIssueCandidates(ctx, tpl.ID, CouponIssueUserFilter{HasRecharged: couponFilterValue(false)}, 1, 20)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, items, 1)
	require.Equal(t, unrecharged.ID, items[0].ID)

	items, total, err = s.ListIssueCandidates(ctx, tpl.ID, CouponIssueUserFilter{Keyword: fmt.Sprint(match.ID)}, 1, 20)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, items, 1)
	require.Equal(t, match.ID, items[0].ID)
}

func TestCouponIssueUserFilterValidation(t *testing.T) {
	ctx := context.Background()
	s := newCouponTestService(t)
	tpl := couponFixtureTemplate(t, s)
	now := time.Now().UTC()
	yesterday := now.AddDate(0, 0, -1)
	tests := []struct {
		name   string
		filter CouponIssueUserFilter
	}{
		{"invalid role", CouponIssueUserFilter{Role: "superadmin"}},
		{"invalid subscription status", CouponIssueUserFilter{SubscriptionStatus: "expired"}},
		{"negative cumulative recharge", CouponIssueUserFilter{MinTotalRecharged: couponFilterValue(-1.0)}},
		{"infinite cumulative recharge", CouponIssueUserFilter{MinTotalRecharged: couponFilterValue(math.Inf(1))}},
		{"negative balance", CouponIssueUserFilter{MinBalance: couponFilterValue(-1.0)}},
		{"NaN balance", CouponIssueUserFilter{MinBalance: couponFilterValue(math.NaN())}},
		{"zero active days", CouponIssueUserFilter{ActiveWithinDays: couponFilterValue(0)}},
		{"too many active days", CouponIssueUserFilter{ActiveWithinDays: couponFilterValue(3651)}},
		{"inverted registration range", CouponIssueUserFilter{RegisteredAfter: &now, RegisteredBefore: &yesterday}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := s.ListIssueCandidates(ctx, tpl.ID, tt.filter, 1, 10)
			require.ErrorIs(t, err, errCouponInvalidIssue)
			in := CouponIssueInput{TargetType: CouponTargetFilteredUsers, Filter: &tt.filter}
			_, err = s.PreviewIssueCoupons(ctx, tpl.ID, in)
			require.ErrorIs(t, err, errCouponInvalidIssue)
			_, _, err = s.IssueCoupons(ctx, tpl.ID, 1, in)
			require.ErrorIs(t, err, errCouponInvalidIssue)
		})
	}
}

func TestCouponIssueBulkExclusions(t *testing.T) {
	tests := []struct {
		name                              string
		targetType                        string
		filter                            *CouponIssueUserFilter
		requested, excluded, capped, sent int64
	}{
		{"all active", CouponTargetAllActiveUsers, nil, 6, 3, 1, 2},
		{"filtered", CouponTargetFilteredUsers, &CouponIssueUserFilter{Role: "admin"}, 4, 2, 1, 1},
		{"filtered eligible only", CouponTargetFilteredUsers, &CouponIssueUserFilter{Role: "admin", EligibleOnly: true}, 2, 1, 0, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			s := newCouponTestService(t)
			tpl := couponFixtureTemplate(t, s)
			excludedByID := couponFixtureUser(t, s, "id@example.com", "active")
			excludedByEmail := couponFixtureUser(t, s, "email@example.com", "active")
			capped := couponFixtureUser(t, s, "capped@example.com", "active")
			recipient := couponFixtureUser(t, s, "recipient@example.com", "active")
			otherExcluded := couponFixtureUser(t, s, "other-excluded@example.com", "active")
			otherRecipient := couponFixtureUser(t, s, "other-recipient@example.com", "active")
			disabled := couponFixtureUser(t, s, "disabled@example.com", "disabled")
			deleted := couponFixtureUser(t, s, "deleted@example.com", "active")
			for _, u := range []*dbent.User{excludedByID, excludedByEmail, capped, recipient, disabled, deleted} {
				require.NoError(t, s.client.User.UpdateOneID(u.ID).SetRole("admin").Exec(ctx))
			}
			require.NoError(t, s.client.User.UpdateOneID(deleted.ID).SetDeletedAt(time.Now()).Exec(ctx))
			couponFixtureGrant(t, s, tpl.ID, excludedByID.ID)
			couponFixtureGrant(t, s, tpl.ID, capped.ID)

			input := CouponIssueInput{
				TargetType: tt.targetType, Filter: tt.filter, GrantNote: "Bulk gift",
				ExcludeUserIDs: []int64{excludedByID.ID, otherExcluded.ID, disabled.ID},
				ExcludeIdentifiers: []string{
					" EMAIL@EXAMPLE.COM ", fmt.Sprintf(" +%03d ", excludedByID.ID), "missing@example.com", " MISSING@example.com ",
				},
			}
			preview, err := s.PreviewIssueCoupons(ctx, tpl.ID, input)
			require.NoError(t, err)
			require.Equal(t, tt.requested, preview.RequestedCount)
			require.Equal(t, tt.excluded, preview.ExcludedCount)
			require.Equal(t, tt.capped, preview.MaxPerUserCount)
			require.Equal(t, tt.sent, preview.IssuedCount)
			require.Equal(t, tt.excluded+tt.capped, preview.SkippedCount)
			require.Zero(t, preview.InactiveCount)
			require.Equal(t, []string{"missing@example.com"}, preview.MissingExcludeIdentifiers)
			require.Empty(t, preview.MissingIdentifiers)

			batch, actual, err := s.IssueCoupons(ctx, tpl.ID, 7, input)
			require.NoError(t, err)
			require.Equal(t, preview, actual)
			require.Equal(t, tt.targetType, batch.TargetType)
			require.Equal(t, preview.RequestedCount, batch.RequestedCount)
			require.Equal(t, preview.IssuedCount, batch.IssuedCount)
			require.Equal(t, preview.SkippedCount, batch.SkippedCount)
			grants, total, err := s.ListTemplateGrants(ctx, tpl.ID, CouponGrantFilter{BatchID: batch.ID}, 1, 20)
			require.NoError(t, err)
			require.Equal(t, tt.sent, total)
			var grantedIDs []int64
			for _, grant := range grants {
				grantedIDs = append(grantedIDs, grant.UserID)
				require.Equal(t, "Bulk gift", grant.GrantNote)
			}
			want := []int64{recipient.ID}
			if tt.targetType == CouponTargetAllActiveUsers {
				want = append(want, otherRecipient.ID)
			}
			require.ElementsMatch(t, want, grantedIDs)
		})
	}
}

func TestCouponIssueFilteredLegacySchemaRollsBack(t *testing.T) {
	ctx := context.Background()
	s := newCouponTestServiceWithTargetMigration(t, false)
	tpl := couponFixtureTemplate(t, s)
	couponFixtureUser(t, s, "recipient@example.com", "active")
	in := CouponIssueInput{TargetType: CouponTargetFilteredUsers, Filter: &CouponIssueUserFilter{}}
	preview, err := s.PreviewIssueCoupons(ctx, tpl.ID, in)
	require.NoError(t, err)
	require.EqualValues(t, 1, preview.IssuedCount)
	batch, _, err := s.IssueCoupons(ctx, tpl.ID, 7, in)
	require.ErrorContains(t, err, "CHECK constraint failed")
	require.Nil(t, batch)
	_, total, err := s.ListIssueBatches(ctx, tpl.ID, 1, 20)
	require.NoError(t, err)
	require.Zero(t, total)
	_, total, err = s.ListTemplateGrants(ctx, tpl.ID, CouponGrantFilter{}, 1, 20)
	require.NoError(t, err)
	require.Zero(t, total)
}

func TestCouponIssueExclusionLimitAndLargeList(t *testing.T) {
	ctx := context.Background()
	s := newCouponTestService(t)
	tpl := couponFixtureTemplate(t, s)
	tooMany := CouponIssueInput{
		TargetType: CouponTargetAllActiveUsers, ExcludeUserIDs: make([]int64, 2000), ExcludeIdentifiers: []string{"spare@example.com"},
	}
	_, err := s.PreviewIssueCoupons(ctx, tpl.ID, tooMany)
	require.ErrorIs(t, err, errCouponInvalidIssue)
	_, _, err = s.IssueCoupons(ctx, tpl.ID, 7, tooMany)
	require.ErrorIs(t, err, errCouponInvalidIssue)

	const excludedCount = 520
	builders := make([]*dbent.UserCreate, 0, excludedCount)
	for i := range excludedCount {
		builders = append(builders, s.client.User.Create().SetEmail(fmt.Sprintf("exclude-%d@example.com", i)).SetPasswordHash("test"))
	}
	excluded, err := s.client.User.CreateBulk(builders...).Save(ctx)
	require.NoError(t, err)
	recipient := couponFixtureUser(t, s, "recipient@example.com", "active")
	input := CouponIssueInput{TargetType: CouponTargetAllActiveUsers, ExcludeUserIDs: make([]int64, 0, excludedCount)}
	for _, user := range excluded {
		input.ExcludeUserIDs = append(input.ExcludeUserIDs, user.ID)
	}

	preview, err := s.PreviewIssueCoupons(ctx, tpl.ID, input)
	require.NoError(t, err)
	require.EqualValues(t, excludedCount+1, preview.RequestedCount)
	require.EqualValues(t, excludedCount, preview.ExcludedCount)
	require.EqualValues(t, excludedCount, preview.SkippedCount)
	require.EqualValues(t, 1, preview.IssuedCount)
	require.Empty(t, preview.MissingExcludeIdentifiers)
	batch, actual, err := s.IssueCoupons(ctx, tpl.ID, 7, input)
	require.NoError(t, err)
	require.Equal(t, preview, actual)
	grants, total, err := s.ListTemplateGrants(ctx, tpl.ID, CouponGrantFilter{BatchID: batch.ID}, 1, 20)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, grants, 1)
	require.Equal(t, recipient.ID, grants[0].UserID)
}
