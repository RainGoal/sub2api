package dto

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestGroupBadgeUserProjectionAndAdminRawJSON(t *testing.T) {
	now := time.Now().UTC()
	past, future := now.Add(-time.Hour), now.Add(time.Hour)
	g := &service.Group{SortOrder: 19, Badges: domain.GroupBadges{
		{Text: "上新", TextEn: "Fresh", Tone: "accent", IsNew: true, ExpiresAt: &future},
		{Text: "过期", TextEn: "Expired", Tone: "neutral", ExpiresAt: &past},
	}}
	user := GroupFromService(g)
	require.Len(t, user.Badges, 1)
	require.Equal(t, "上新", user.Badges[0].Text)
	user.Localized("en-US")
	require.Equal(t, "Fresh", user.Badges[0].Text)
	raw, err := json.Marshal(user)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "text_en")
	require.NotContains(t, string(raw), "Expired")
	require.Contains(t, string(raw), `"sort_order":19`)

	adminRaw, err := json.Marshal(GroupFromServiceAdmin(g))
	require.NoError(t, err)
	var admin struct {
		Badges    domain.GroupBadges `json:"badges"`
		SortOrder int                `json:"sort_order"`
	}
	require.NoError(t, json.Unmarshal(adminRaw, &admin))
	require.Equal(t, g.Badges, admin.Badges, "admin JSON must override the embedded user projection")
	require.Equal(t, 19, admin.SortOrder)

	empty, err := json.Marshal(GroupFromServiceAdmin(&service.Group{}))
	require.NoError(t, err)
	require.Contains(t, string(empty), `"badges":[]`)
}
