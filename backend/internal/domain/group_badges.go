package domain

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// GroupBadge is the complete admin-editable presentation metadata for a group.
type GroupBadge struct {
	Text      string     `json:"text"`
	TextEn    string     `json:"text_en,omitempty"`
	Tone      string     `json:"tone"`
	IsNew     bool       `json:"is_new,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

type GroupBadges []GroupBadge

// UserGroupBadge contains only the localized fields exposed to users.
type UserGroupBadge struct {
	Text      string     `json:"text"`
	Tone      string     `json:"tone"`
	IsNew     bool       `json:"is_new,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

// Normalize validates a copy and returns a non-nil slice for JSONB storage.
func (badges GroupBadges) Normalize() (GroupBadges, error) {
	if len(badges) > 3 {
		return nil, fmt.Errorf("a group may have at most 3 badges")
	}
	out := make(GroupBadges, len(badges))
	for i, badge := range badges {
		badge.Text = strings.TrimSpace(badge.Text)
		badge.TextEn = strings.TrimSpace(badge.TextEn)
		if n := utf8.RuneCountInString(badge.Text); n < 1 || n > 12 {
			return nil, fmt.Errorf("badge %d text must be between 1 and 12 characters", i+1)
		}
		if utf8.RuneCountInString(badge.TextEn) > 20 {
			return nil, fmt.Errorf("badge %d text_en must be at most 20 characters", i+1)
		}
		if badge.Tone == "" {
			badge.Tone = "neutral"
		}
		switch badge.Tone {
		case "accent", "ok", "info", "warn", "neutral":
		default:
			return nil, fmt.Errorf("badge %d has invalid tone %q", i+1, badge.Tone)
		}
		if badge.ExpiresAt != nil {
			utc := badge.ExpiresAt.UTC()
			badge.ExpiresAt = &utc
		}
		out[i] = badge
	}
	return out, nil
}

// Active returns an independent copy of the badges that have not expired.
func (badges GroupBadges) Active(now time.Time) GroupBadges {
	out := make(GroupBadges, 0, len(badges))
	for _, badge := range badges {
		if badge.ExpiresAt != nil {
			if !badge.ExpiresAt.After(now) {
				continue
			}
			expiresAt := *badge.ExpiresAt
			badge.ExpiresAt = &expiresAt
		}
		out = append(out, badge)
	}
	return out
}

// LocalizeActive follows the same preferred Accept-Language selection as GroupI18n.
// Neither the source badges nor their timestamps are modified.
func (badges GroupBadges) LocalizeActive(acceptLanguage string, now time.Time) []UserGroupBadge {
	primary, _, _ := strings.Cut(preferredLanguage(acceptLanguage), "-")
	english := strings.EqualFold(primary, "en")
	out := make([]UserGroupBadge, 0, len(badges))
	for _, badge := range badges.Active(now) {
		text := badge.Text
		if english {
			if badge.TextEn != "" {
				text = badge.TextEn
			} else if preset, ok := groupBadgeEnglishPresets[badge.Text]; ok {
				text = preset
			}
		}
		out = append(out, UserGroupBadge{Text: text, Tone: badge.Tone, IsNew: badge.IsNew, ExpiresAt: badge.ExpiresAt})
	}
	return out
}

var groupBadgeEnglishPresets = map[string]string{
	"上新": "New", "推荐": "Featured", "特惠": "Promo",
	"高稳": "Stable", "官转": "Official", "热门": "Hot",
}
