package domain

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestGroupBadgesNormalize(t *testing.T) {
	expires := time.Date(2026, 12, 9, 10, 0, 0, 0, time.FixedZone("UTC+8", 8*60*60))
	in := GroupBadges{{Text: " 上新 ", TextEn: " New ", IsNew: true, ExpiresAt: &expires}}
	out, err := in.Normalize()
	require.NoError(t, err)
	require.Equal(t, "上新", out[0].Text)
	require.Equal(t, "New", out[0].TextEn)
	require.Equal(t, "neutral", out[0].Tone)
	require.True(t, out[0].IsNew)
	require.Equal(t, time.UTC, out[0].ExpiresAt.Location())
	require.True(t, expires.Equal(*out[0].ExpiresAt))
	require.Equal(t, " 上新 ", in[0].Text)
	require.NotSame(t, in[0].ExpiresAt, out[0].ExpiresAt)
	for _, tone := range []string{"accent", "ok", "info", "warn", "neutral"} {
		out, err := (GroupBadges{{Text: strings.Repeat("中", 12), TextEn: strings.Repeat("英", 20), Tone: tone}}).Normalize()
		require.NoError(t, err)
		require.Equal(t, tone, out[0].Tone)
	}
	for _, in := range []GroupBadges{nil, {}} {
		out, err := in.Normalize()
		require.NoError(t, err)
		require.NotNil(t, out)
		encoded, err := json.Marshal(out)
		require.NoError(t, err)
		require.JSONEq(t, "[]", string(encoded))
	}
}

func TestGroupBadgesNormalizeRejectsInvalid(t *testing.T) {
	tests := []struct {
		name   string
		badges GroupBadges
	}{
		{"too many", GroupBadges{{Text: "一"}, {Text: "二"}, {Text: "三"}, {Text: "四"}}},
		{"empty", GroupBadges{{Text: ""}}},
		{"blank", GroupBadges{{Text: " \t\n "}}},
		{"long chinese", GroupBadges{{Text: strings.Repeat("中", 13)}}},
		{"long english", GroupBadges{{Text: "推荐", TextEn: strings.Repeat("a", 21)}}},
		{"invalid tone", GroupBadges{{Text: "推荐", Tone: "danger"}}},
		{"case sensitive tone", GroupBadges{{Text: "推荐", Tone: "Accent"}}},
		{"blank tone is invalid", GroupBadges{{Text: "推荐", Tone: " "}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := tt.badges.Normalize()
			require.Error(t, err)
		})
	}
}

func TestGroupBadgesActive(t *testing.T) {
	now := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	past, future := now.Add(-time.Nanosecond), now.Add(time.Nanosecond)
	badges := GroupBadges{
		{Text: "永久", Tone: "neutral"},
		{Text: "过去", ExpiresAt: &past},
		{Text: "边界", ExpiresAt: &now},
		{Text: "未来", ExpiresAt: &future, IsNew: true},
	}
	active := badges.Active(now)
	require.Len(t, active, 2)
	require.Equal(t, "永久", active[0].Text)
	require.Equal(t, "未来", active[1].Text)
	require.NotSame(t, &future, active[1].ExpiresAt)
	active[0].Text = "改写"
	*active[1].ExpiresAt = past
	require.Equal(t, "永久", badges[0].Text)
	require.Equal(t, future, *badges[3].ExpiresAt)
	localized := badges.LocalizeActive("en", now)
	require.Len(t, localized, 2)
	require.Equal(t, "未来", localized[1].Text)
	require.True(t, localized[1].IsNew)
	require.Equal(t, future, *localized[1].ExpiresAt)
}

func TestGroupBadgesLocalizeActiveLanguages(t *testing.T) {
	badges := GroupBadges{{Text: "推荐", TextEn: "Chosen", Tone: "accent"}, {Text: "自定义", Tone: "info"}}
	for _, tt := range []struct{ language, expected string }{
		{"", "推荐"}, {"zh-CN", "推荐"}, {"fr", "推荐"},
		{"en", "Chosen"}, {"EN-gb", "Chosen"}, {"en_US", "Chosen"},
		{"zh;q=0.5,en-US;q=0.9", "Chosen"}, {"en;q=0.5,zh;q=0.9", "推荐"},
		{"zh;q=0.8,en;q=0.8", "推荐"}, {"en;q=0,zh;q=0.1", "推荐"},
		{"*;q=1,en;q=0.5", "Chosen"}, {"en;q=invalid,zh", "推荐"},
	} {
		t.Run(tt.language, func(t *testing.T) {
			out := badges.LocalizeActive(tt.language, time.Now())
			require.Len(t, out, 2)
			require.Equal(t, tt.expected, out[0].Text)
			require.Equal(t, "accent", out[0].Tone)
			require.Equal(t, "自定义", out[1].Text)
		})
	}
	require.Equal(t, "推荐", badges[0].Text)
}

func TestGroupBadgesLocalizePresetFallbacks(t *testing.T) {
	for _, tt := range []struct{ text, english string }{
		{"上新", "New"}, {"推荐", "Featured"}, {"特惠", "Promo"},
		{"高稳", "Stable"}, {"官转", "Official"}, {"热门", "Hot"}, {"自定义", "自定义"},
	} {
		t.Run(tt.text, func(t *testing.T) {
			badges := GroupBadges{{Text: tt.text, Tone: "ok"}}
			require.Equal(t, tt.english, badges.LocalizeActive("en-US", time.Now())[0].Text)
			require.Equal(t, tt.text, badges.LocalizeActive("zh-CN", time.Now())[0].Text)
		})
	}
	for _, badges := range []GroupBadges{nil, {}} {
		require.Empty(t, badges.LocalizeActive("en", time.Now()))
	}
}
