//go:build unit

package service

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

func TestAdminServiceCreateGroupBadges(t *testing.T) {
	for _, simple := range []bool{false, true} {
		repo := &groupRepoStubForAdmin{}
		svc := &adminServiceImpl{groupRepo: repo}
		if simple {
			svc.cfg = &config.Config{RunMode: config.RunModeSimple}
		}
		expires := time.Date(2026, 1, 1, 8, 0, 0, 0, time.FixedZone("UTC+8", 8*60*60))
		_, err := svc.CreateGroup(context.Background(), &CreateGroupInput{
			Name: "group", Platform: PlatformAnthropic, RateMultiplier: 1,
			Badges: domain.GroupBadges{{Text: " 上新 ", TextEn: " New ", IsNew: true, ExpiresAt: &expires}},
		})
		require.NoError(t, err)
		require.Equal(t, "上新", repo.created.Badges[0].Text)
		require.Equal(t, "New", repo.created.Badges[0].TextEn)
		require.Equal(t, "neutral", repo.created.Badges[0].Tone)
		require.True(t, repo.created.Badges[0].IsNew)
		require.Equal(t, time.UTC, repo.created.Badges[0].ExpiresAt.Location())
		// Admin storage must retain expired badges.
		require.True(t, repo.created.Badges[0].ExpiresAt.Before(time.Now()))
	}
}

func TestAdminServiceRejectsInvalidGroupBadges(t *testing.T) {
	for _, badges := range []domain.GroupBadges{
		{{Text: "a"}, {Text: "b"}, {Text: "c"}, {Text: "d"}},
		{{Text: " "}}, {{Text: "推荐", Tone: "invalid"}},
	} {
		repo := &groupRepoStubForAdmin{getByID: &Group{ID: 1, Name: "group", Platform: PlatformAnthropic, Status: StatusActive, RateMultiplier: 1}}
		svc := &adminServiceImpl{groupRepo: repo}
		_, err := svc.CreateGroup(context.Background(), &CreateGroupInput{Name: "group", Platform: PlatformAnthropic, RateMultiplier: 1, Badges: badges})
		require.Error(t, err)
		require.Equal(t, int32(http.StatusBadRequest), infraerrors.FromError(err).Code)
		require.Equal(t, "INVALID_GROUP_BADGES", infraerrors.FromError(err).Reason)
		require.Nil(t, repo.created)
		_, err = svc.UpdateGroup(context.Background(), 1, &UpdateGroupInput{Badges: &badges})
		require.Error(t, err)
		require.Equal(t, int32(http.StatusBadRequest), infraerrors.FromError(err).Code)
		require.Nil(t, repo.updated)
	}
}

func TestAdminServiceUpdateGroupBadges(t *testing.T) {
	for _, simple := range []bool{false, true} {
		for _, mode := range []string{"omitted", "replace", "clear"} {
			t.Run(mode, func(t *testing.T) {
				repo := &groupRepoStubForAdmin{getByID: &Group{ID: 1, Name: "group", Platform: PlatformAnthropic, Status: StatusActive, RateMultiplier: 1, Badges: domain.GroupBadges{{Text: "推荐", Tone: "accent"}}}}
				svc := &adminServiceImpl{groupRepo: repo}
				if simple {
					svc.cfg = &config.Config{RunMode: config.RunModeSimple}
				}
				input := &UpdateGroupInput{}
				switch mode {
				case "replace":
					next := domain.GroupBadges{{Text: " 高稳 ", Tone: "ok"}}
					input.Badges = &next
				case "clear":
					next := domain.GroupBadges{}
					input.Badges = &next
				}
				_, err := svc.UpdateGroup(context.Background(), 1, input)
				require.NoError(t, err)
				switch mode {
				case "omitted":
					require.Equal(t, "推荐", repo.updated.Badges[0].Text)
				case "replace":
					require.Equal(t, "高稳", repo.updated.Badges[0].Text)
				case "clear":
					require.NotNil(t, repo.updated.Badges)
					require.Empty(t, repo.updated.Badges)
				}
			})
		}
	}
}

func TestCloneGroupForDuplicateCopiesOnlyActiveBadges(t *testing.T) {
	past, future := time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	source := &Group{Badges: domain.GroupBadges{
		{Text: "过期", ExpiresAt: &past}, {Text: "上新", TextEn: "New", IsNew: true, ExpiresAt: &future}, {Text: "永久"},
	}}
	clone := cloneGroupForDuplicate(source, "badges-op")
	require.Len(t, clone.Badges, 2)
	require.Equal(t, "上新", clone.Badges[0].Text)
	require.Equal(t, "New", clone.Badges[0].TextEn)
	require.True(t, clone.Badges[0].IsNew)
	require.Equal(t, "永久", clone.Badges[1].Text)
	clone.Badges[0].Text = "changed"
	*clone.Badges[0].ExpiresAt = past
	require.Equal(t, "上新", source.Badges[1].Text)
	require.Equal(t, future, *source.Badges[1].ExpiresAt)
}
