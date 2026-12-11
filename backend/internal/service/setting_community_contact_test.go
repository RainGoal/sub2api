//go:build unit

package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestCommunityContactNormalizesOptionalLocalizedFields(t *testing.T) {
	value, err := normalizeCommunityContact(CommunityContactSettings{
		GroupName:   CommunityLocalizedText{ZhCN: " 社群 ", EnUS: " "},
		Description: CommunityLocalizedText{ZhCN: "\n使用交流\n"},
		GroupNumber: " 10000001 ",
		InviteURL:   " https://community.example/invite ",
		QRImageURL:  " /community/qr.png?v=1 ",
	})
	require.NoError(t, err)
	require.Equal(t, "社群", value.GroupName.ZhCN)
	require.Empty(t, value.GroupName.EnUS)
	require.Equal(t, "使用交流", value.Description.ZhCN)
	require.Equal(t, "10000001", value.GroupNumber)
	require.Equal(t, "https://community.example/invite", value.InviteURL)
	require.Equal(t, "/community/qr.png?v=1", value.QRImageURL)
	_, err = normalizeCommunityContact(CommunityContactSettings{})
	require.NoError(t, err)
}

func TestCommunityContactAcceptsSafeURLs(t *testing.T) {
	for _, address := range []string{"", "http://community.example/invite", "https://community.example/invite?key=one#group", "HTTPS://community.example/invite"} {
		t.Run(address, func(t *testing.T) {
			_, err := normalizeCommunityContact(CommunityContactSettings{InviteURL: address, QRImageURL: address})
			require.NoError(t, err)
		})
	}
	_, err := normalizeCommunityContact(CommunityContactSettings{QRImageURL: "/community/qr.png"})
	require.NoError(t, err)
}

func TestCommunityContactRejectsUnsafeURLs(t *testing.T) {
	for _, address := range []string{
		"javascript:alert(1)", "data:image/png;base64,test", "file:///qr.png",
		"//outside.example/qr.png", "/\\outside.example/qr.png", "qr.png",
		"https:outside.example", "https://name:pass@outside.example/qr.png",
		"https://outside.example\\qr.png", "https://out\nside.example/qr.png",
		"https:///qr.png", "https://outside.example/%zz",
	} {
		t.Run(address, func(t *testing.T) {
			_, err := normalizeCommunityContact(CommunityContactSettings{InviteURL: address})
			require.Error(t, err)
			_, err = normalizeCommunityContact(CommunityContactSettings{QRImageURL: address})
			require.Error(t, err)
		})
	}
	_, err := normalizeCommunityContact(CommunityContactSettings{InviteURL: "/community/invite"})
	require.Error(t, err)
}

func TestCommunityContactRejectsInvalidNumbersAndOversizedCopy(t *testing.T) {
	for _, value := range []CommunityContactSettings{
		{GroupNumber: "team\nname"}, {GroupNumber: "team\r"}, {GroupNumber: "\tteam"},
		{GroupNumber: "team\u0085name"}, {GroupNumber: strings.Repeat("群", 65)},
		{GroupName: CommunityLocalizedText{ZhCN: strings.Repeat("群", 121)}},
		{GroupName: CommunityLocalizedText{EnUS: strings.Repeat("n", 121)}},
		{Description: CommunityLocalizedText{ZhCN: strings.Repeat("文", 1001)}},
		{Description: CommunityLocalizedText{EnUS: strings.Repeat("d", 1001)}},
		{InviteURL: "https://community.example/" + strings.Repeat("a", 2048)},
		{QRImageURL: "/" + strings.Repeat("a", 2048)},
	} {
		_, err := normalizeCommunityContact(value)
		require.Error(t, err)
	}
	_, err := normalizeCommunityContact(CommunityContactSettings{GroupName: CommunityLocalizedText{ZhCN: strings.Repeat("😀", 120)}})
	require.NoError(t, err, "limits count Unicode characters rather than UTF-8 bytes")
	for _, number := range []string{"1000abc", "１２３４５", "微信号", "contact@example.com", "@telegram", strings.Repeat("群", 64)} {
		value, err := normalizeCommunityContact(CommunityContactSettings{GroupNumber: " " + number + " "})
		require.NoError(t, err)
		require.Equal(t, number, value.GroupNumber)
	}
}

func TestCommunityContactSortsItemsAndMirrorsFirstEnabledChannel(t *testing.T) {
	value := parseCommunityContact(`{
		"notice":{"zh-CN":"  **活动**  ","en-US":" Announcements "},
		"group_name":{"en-US":"Stale"},"invite_url":"bad legacy URL",
		"items":[
			{"id":" item-1 ","title":{"en-US":" Later "},"group_number":"@other","sort_order":10},
			{"title":{"en-US":"Disabled"},"group_number":"1234","enabled":false,"sort_order":-3},
			{"title":{"en-US":"Empty"},"sort_order":-2},
			{"id":"chat","title":{"en-US":" Chat "},"tag":{"en-US":" Discussion "},"badge":{"en-US":" Events "},
			 "description":{"en-US":" Hello "},"number_label":{"en-US":" Email "},
			 "group_number":" chat@example.com ","invite_url":" https://example.com/chat ","qr_image_url":" /community/qr.png ",
			 "default_for":["sidebar","general","sidebar"],"sort_order":-2}
		]
	}`)
	require.Equal(t, CommunityLocalizedText{ZhCN: "**活动**", EnUS: "Announcements"}, value.Notice)
	require.Len(t, value.Items, 4)
	require.Equal(t, "item-2", value.Items[0].ID)
	require.False(t, value.Items[0].Enabled)
	require.Equal(t, "item-3", value.Items[1].ID)
	require.Equal(t, "chat", value.Items[2].ID)
	require.Equal(t, "item-1", value.Items[3].ID)
	for i, item := range value.Items {
		require.Equal(t, i, item.SortOrder)
	}
	chat := value.Items[2]
	require.True(t, chat.Enabled)
	require.Equal(t, []string{"sidebar", "general"}, chat.DefaultFor)
	require.Equal(t, "Discussion", chat.Tag.EnUS)
	require.Equal(t, "Events", chat.Badge.EnUS)
	require.Equal(t, "Email", chat.NumberLabel.EnUS)
	require.Equal(t, chat.Title, value.GroupName)
	require.Equal(t, chat.Description, value.Description)
	require.Equal(t, chat.GroupNumber, value.GroupNumber)
	require.Equal(t, chat.InviteURL, value.InviteURL)
	require.Equal(t, chat.QRImageURL, value.QRImageURL)
	normalized, err := normalizeCommunityContact(value)
	require.NoError(t, err)
	require.True(t, value.Equal(normalized))
}

func TestCommunityContactClearsMirrorWhenNoItemCanBeUsed(t *testing.T) {
	value := parseCommunityContact(`{"group_number":"1234","group_name":{"en-US":"Old"},
		"items":[{"id":"disabled","group_number":"1234","enabled":false},{"id":"empty","title":{"en-US":"Empty"}}]}`)
	require.Len(t, value.Items, 2)
	require.Equal(t, CommunityContactSettings{Items: value.Items}, value)
}

func TestCommunityContactRejectsInvalidItemsAndNotice(t *testing.T) {
	for _, tc := range []struct {
		value CommunityContactSettings
		field string
	}{
		{CommunityContactSettings{Notice: CommunityLocalizedText{EnUS: strings.Repeat("😀", 501)}}, "notice.en-US"},
		{CommunityContactSettings{Items: make([]CommunityContactItem, 13)}, "items"},
		{CommunityContactSettings{Items: []CommunityContactItem{{ID: "a"}, {ID: " a "}}}, "items[1].id"},
		{CommunityContactSettings{Items: []CommunityContactItem{{ID: "群"}}}, "items[0].id"},
		{CommunityContactSettings{Items: []CommunityContactItem{{ID: strings.Repeat("a", 65)}}}, "items[0].id"},
		{CommunityContactSettings{Items: []CommunityContactItem{{Title: CommunityLocalizedText{ZhCN: strings.Repeat("群", 121)}}}}, "items[0].title.zh-CN"},
		{CommunityContactSettings{Items: []CommunityContactItem{{Tag: CommunityLocalizedText{EnUS: strings.Repeat("a", 33)}}}}, "items[0].tag.en-US"},
		{CommunityContactSettings{Items: []CommunityContactItem{{Badge: CommunityLocalizedText{ZhCN: strings.Repeat("群", 25)}}}}, "items[0].badge.zh-CN"},
		{CommunityContactSettings{Items: []CommunityContactItem{{NumberLabel: CommunityLocalizedText{EnUS: strings.Repeat("a", 33)}}}}, "items[0].number_label.en-US"},
		{CommunityContactSettings{Items: []CommunityContactItem{{GroupNumber: "test\x00"}}}, "items[0].group_number"},
		{CommunityContactSettings{Items: []CommunityContactItem{{InviteURL: "/community/invite"}}}, "items[0].invite_url"},
		{CommunityContactSettings{Items: []CommunityContactItem{{QRImageURL: "//example.com/qr.png"}}}, "items[0].qr_image_url"},
		{CommunityContactSettings{Items: []CommunityContactItem{{DefaultFor: []string{"general", "invalid"}}}}, "items[0].default_for"},
	} {
		t.Run(tc.field, func(t *testing.T) {
			_, err := normalizeCommunityContact(tc.value)
			require.ErrorContains(t, err, "community_contact."+tc.field)
		})
	}
}

func TestCommunityContactDefaultsFailClosedForMalformedStoredConfiguration(t *testing.T) {
	for _, raw := range []string{"", "null", "{}", "[]", "broken", `{"invite_url":"javascript:alert(1)"}`, `{"group_name":"wrong type"}`} {
		require.Equal(t, CommunityContactSettings{}, parseCommunityContact(raw))
	}
}

func TestCommunityContactPublicAdminAndInjectionReadTheSameStoredObject(t *testing.T) {
	want := CommunityContactSettings{
		GroupName:   CommunityLocalizedText{ZhCN: "测试交流群", EnUS: "Test community"},
		Description: CommunityLocalizedText{ZhCN: "使用交流", EnUS: "Community discussion"},
		GroupNumber: "10000001", InviteURL: "https://community.example/invite", QRImageURL: "/community/qr.png",
	}
	raw, err := json.Marshal(want)
	require.NoError(t, err)
	values := map[string]string{SettingKeyCommunityContact: string(raw), SettingKeyContactInfo: "Existing support contact"}
	publicService := NewSettingService(&settingPublicRepoStub{values: values}, &config.Config{})
	public, err := publicService.GetPublicSettings(context.Background())
	require.NoError(t, err)
	require.Equal(t, want, public.CommunityContact)
	require.Equal(t, values[SettingKeyContactInfo], public.ContactInfo)
	injection, err := publicService.GetPublicSettingsForInjection(context.Background())
	require.NoError(t, err)
	payload, ok := injection.(*PublicSettingsInjectionPayload)
	require.True(t, ok)
	require.Equal(t, want, payload.CommunityContact)
	adminService := NewSettingService(&settingGetAllRepoStub{values: values}, &config.Config{})
	admin, err := adminService.GetAllSettings(context.Background())
	require.NoError(t, err)
	require.Equal(t, want, admin.CommunityContact)
	delete(values, SettingKeyCommunityContact)
	public, err = publicService.GetPublicSettings(context.Background())
	require.NoError(t, err)
	require.Equal(t, CommunityContactSettings{}, public.CommunityContact)
}
