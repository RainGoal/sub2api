package service

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// CommunityLocalizedText keeps public community copy readable in both clients.
// Empty translations are permitted so clients can use their localized defaults.
type CommunityLocalizedText struct {
	ZhCN string `json:"zh-CN"`
	EnUS string `json:"en-US"`
}

type CommunityContactItem struct {
	ID          string                 `json:"id"`
	Title       CommunityLocalizedText `json:"title"`
	Tag         CommunityLocalizedText `json:"tag,omitempty"`
	Badge       CommunityLocalizedText `json:"badge,omitempty"`
	Description CommunityLocalizedText `json:"description"`
	NumberLabel CommunityLocalizedText `json:"number_label,omitempty"`
	GroupNumber string                 `json:"group_number"`
	InviteURL   string                 `json:"invite_url"`
	QRImageURL  string                 `json:"qr_image_url"`
	DefaultFor  []string               `json:"default_for,omitempty"`
	Enabled     bool                   `json:"enabled"`
	SortOrder   int                    `json:"sort_order"`
}

func (item *CommunityContactItem) UnmarshalJSON(data []byte) error {
	type itemJSON CommunityContactItem
	value := &itemJSON{Enabled: true}
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	if value == nil {
		return fmt.Errorf("community contact item must be an object")
	}
	*item = CommunityContactItem(*value)
	return nil
}

// CommunityContactSettings includes the legacy fields consumed by older clients.
type CommunityContactSettings struct {
	Notice      CommunityLocalizedText `json:"notice,omitempty"`
	Items       []CommunityContactItem `json:"items,omitempty"`
	GroupName   CommunityLocalizedText `json:"group_name"`
	Description CommunityLocalizedText `json:"description"`
	GroupNumber string                 `json:"group_number"`
	InviteURL   string                 `json:"invite_url"`
	QRImageURL  string                 `json:"qr_image_url"`
}

func (c CommunityContactSettings) Equal(other CommunityContactSettings) bool {
	return reflect.DeepEqual(c, other)
}

func normalizeCommunityContact(value CommunityContactSettings) (CommunityContactSettings, error) {
	const path = "community_contact"
	if err := normalizeCommunityLocalizedText(path+".notice", &value.Notice, 500); err != nil {
		return CommunityContactSettings{}, err
	}
	if len(value.Items) == 0 {
		value.Items = nil
		if err := normalizeCommunityLocalizedText(path+".group_name", &value.GroupName, 120); err != nil {
			return CommunityContactSettings{}, err
		}
		if err := normalizeCommunityLocalizedText(path+".description", &value.Description, 1000); err != nil {
			return CommunityContactSettings{}, err
		}
		if err := normalizeCommunityChannels(path, &value.GroupNumber, &value.InviteURL, &value.QRImageURL); err != nil {
			return CommunityContactSettings{}, err
		}
		return value, nil
	}

	items, err := normalizeCommunityItems(value.Items)
	if err != nil {
		return CommunityContactSettings{}, err
	}
	result := CommunityContactSettings{Notice: value.Notice, Items: items}
	for _, item := range items {
		if item.Enabled && (item.GroupNumber != "" || item.InviteURL != "" || item.QRImageURL != "") {
			result.GroupName, result.Description = item.Title, item.Description
			result.GroupNumber, result.InviteURL, result.QRImageURL = item.GroupNumber, item.InviteURL, item.QRImageURL
			break
		}
	}
	return result, nil
}

var communityContactID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

func normalizeCommunityItems(items []CommunityContactItem) ([]CommunityContactItem, error) {
	if len(items) > 12 {
		return nil, fmt.Errorf("community_contact.items must not exceed 12 entries")
	}
	items = slices.Clone(items)
	used := make(map[string]bool, len(items))
	for i := range items {
		item := &items[i]
		item.ID = strings.TrimSpace(item.ID)
		if item.ID == "" {
			continue
		}
		if !communityContactID.MatchString(item.ID) {
			return nil, fmt.Errorf("community_contact.items[%d].id must use 1 to 64 letters, digits, underscores or hyphens", i)
		}
		if used[item.ID] {
			return nil, fmt.Errorf("community_contact.items[%d].id must be unique", i)
		}
		used[item.ID] = true
	}
	nextID := 1
	for i := range items {
		item := &items[i]
		for item.ID == "" {
			id := fmt.Sprintf("item-%d", nextID)
			nextID++
			if !used[id] {
				item.ID = id
			}
		}
		if err := normalizeCommunityItem(fmt.Sprintf("community_contact.items[%d]", i), item); err != nil {
			return nil, err
		}
	}
	slices.SortStableFunc(items, func(a, b CommunityContactItem) int {
		return cmp.Compare(a.SortOrder, b.SortOrder)
	})
	for i := range items {
		items[i].SortOrder = i
	}
	return items, nil
}

func normalizeCommunityItem(path string, item *CommunityContactItem) error {
	for _, field := range []struct {
		name  string
		value *CommunityLocalizedText
		limit int
	}{
		{"title", &item.Title, 120},
		{"tag", &item.Tag, 32},
		{"badge", &item.Badge, 24},
		{"description", &item.Description, 1000},
		{"number_label", &item.NumberLabel, 32},
	} {
		if err := normalizeCommunityLocalizedText(path+"."+field.name, field.value, field.limit); err != nil {
			return err
		}
	}
	if err := normalizeCommunityChannels(path, &item.GroupNumber, &item.InviteURL, &item.QRImageURL); err != nil {
		return err
	}
	var scenes []string
	for _, scene := range item.DefaultFor {
		switch scene {
		case "general", "sidebar", "corporate", "partner":
			if !slices.Contains(scenes, scene) {
				scenes = append(scenes, scene)
			}
		default:
			return fmt.Errorf("%s.default_for contains invalid scene %q", path, scene)
		}
	}
	item.DefaultFor = scenes
	return nil
}

func normalizeCommunityLocalizedText(path string, value *CommunityLocalizedText, limit int) error {
	if err := normalizeCommunityText(path+".zh-CN", &value.ZhCN, limit); err != nil {
		return err
	}
	return normalizeCommunityText(path+".en-US", &value.EnUS, limit)
}

func normalizeCommunityText(path string, value *string, limit int) error {
	*value = strings.TrimSpace(*value)
	if utf8.RuneCountInString(*value) > limit {
		return fmt.Errorf("%s must not exceed %d characters", path, limit)
	}
	return nil
}

func normalizeCommunityChannels(path string, number, inviteURL, qrImageURL *string) error {
	if strings.IndexFunc(*number, func(r rune) bool {
		return unicode.IsControl(r) || r == '\u2028' || r == '\u2029'
	}) >= 0 {
		return fmt.Errorf("%s.group_number must not contain controls or line breaks", path)
	}
	if err := normalizeCommunityText(path+".group_number", number, 64); err != nil {
		return err
	}
	if err := normalizeCommunityText(path+".invite_url", inviteURL, 2048); err != nil {
		return err
	}
	if !validCommunityContactURL(*inviteURL, false) {
		return fmt.Errorf("%s.invite_url must be an absolute HTTP(S) URL without credentials", path)
	}
	if err := normalizeCommunityText(path+".qr_image_url", qrImageURL, 2048); err != nil {
		return err
	}
	if !validCommunityContactURL(*qrImageURL, true) {
		return fmt.Errorf("%s.qr_image_url must be an HTTP(S) URL or a safe root-relative image path", path)
	}
	return nil
}

func validCommunityContactURL(raw string, allowPath bool) bool {
	if raw == "" {
		return true
	}
	if strings.Contains(raw, "\\") || strings.IndexFunc(raw, unicode.IsControl) >= 0 {
		return false
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.User != nil {
		return false
	}
	if allowPath && strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "//") {
		return parsed.Scheme == "" && parsed.Host == ""
	}
	scheme := strings.ToLower(parsed.Scheme)
	return (scheme == "http" || scheme == "https") && parsed.Hostname() != "" &&
		strings.HasPrefix(strings.ToLower(raw), scheme+"://")
}

func parseCommunityContact(raw string) CommunityContactSettings {
	var value CommunityContactSettings
	if strings.TrimSpace(raw) == "" || json.Unmarshal([]byte(raw), &value) != nil {
		return CommunityContactSettings{}
	}
	normalized, err := normalizeCommunityContact(value)
	if err != nil {
		return CommunityContactSettings{}
	}
	return normalized
}
