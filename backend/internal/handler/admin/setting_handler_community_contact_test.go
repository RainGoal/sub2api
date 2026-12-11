//go:build unit

package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func readCommunityContactResponse(t *testing.T, rec *httptest.ResponseRecorder) service.CommunityContactSettings {
	t.Helper()
	var response struct {
		Data struct {
			CommunityContact *service.CommunityContactSettings `json:"community_contact"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &response))
	require.NotNil(t, response.Data.CommunityContact)
	return *response.Data.CommunityContact
}

func TestSettingsCommunityContactRoundTripAndCacheInvalidation(t *testing.T) {
	h, repo := newStepUpSwitchTestHandler(t, map[string]string{service.SettingKeyContactInfo: "Existing support"})
	want := service.CommunityContactSettings{
		GroupName:   service.CommunityLocalizedText{ZhCN: "测试交流群", EnUS: "Test community"},
		Description: service.CommunityLocalizedText{ZhCN: "使用交流", EnUS: "Community discussion"},
		GroupNumber: "10000001", InviteURL: "https://community.example/invite", QRImageURL: "/community/qr.png",
	}
	invalidated := false
	h.settingService.SetOnUpdateCallback(func() { invalidated = true })
	rec := doUpdateSettings(t, h, map[string]any{"community_contact": want}, nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, want, readCommunityContactResponse(t, rec))
	require.True(t, invalidated, "saving must invalidate the existing settings/HTML cache")
	require.Equal(t, "Existing support", repo.values[service.SettingKeyContactInfo])
	stored, err := json.Marshal(want)
	require.NoError(t, err)
	require.JSONEq(t, string(stored), repo.values[service.SettingKeyCommunityContact])
	public, err := h.settingService.GetPublicSettings(context.Background())
	require.NoError(t, err)
	require.Equal(t, want, public.CommunityContact)
	rec = httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/admin/settings", nil)
	h.GetSettings(c)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, want, readCommunityContactResponse(t, rec))
}

func TestSettingsCommunityContactOmittedOrNullPreservesStoredValue(t *testing.T) {
	for _, stored := range []string{
		`{ "group_number": "10000001", "invite_url": "https://community.example/invite" }`,
		`{ "notice": {"en-US":"Events"}, "items": [{"id":"chat","group_number":"10000001"}] }`,
	} {
		for _, body := range []map[string]any{{"site_name": "Updated site"}, {"community_contact": nil}} {
			h, repo := newStepUpSwitchTestHandler(t, map[string]string{service.SettingKeyCommunityContact: stored})
			rec := doUpdateSettings(t, h, body, nil)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			require.Equal(t, stored, repo.values[service.SettingKeyCommunityContact], "omitted configuration must not be rewritten")
			require.Equal(t, "10000001", readCommunityContactResponse(t, rec).GroupNumber)
		}
	}
}

func TestSettingsCommunityContactMultipleItemsRoundTrip(t *testing.T) {
	h, repo := newStepUpSwitchTestHandler(t, nil)
	value := json.RawMessage(`{"notice":{"en-US":" **Events** "},"group_number":"old","items":[
		{"id":"email","group_number":" team@example.com ","sort_order":3},
		{"id":"disabled","group_number":"1234","enabled":false,"sort_order":-1},
		{"id":"chat","title":{"en-US":" Chat "},"qr_image_url":" /qr.png ","sort_order":1,"default_for":["sidebar","general","sidebar"]}
	]}`)
	rec := doUpdateSettings(t, h, map[string]any{"community_contact": value}, nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	saved := readCommunityContactResponse(t, rec)
	require.Equal(t, "**Events**", saved.Notice.EnUS)
	require.Len(t, saved.Items, 3)
	require.False(t, saved.Items[0].Enabled)
	require.Equal(t, "chat", saved.Items[1].ID)
	require.True(t, saved.Items[1].Enabled)
	require.Equal(t, []string{"sidebar", "general"}, saved.Items[1].DefaultFor)
	require.Equal(t, "team@example.com", saved.Items[2].GroupNumber)
	require.Equal(t, "Chat", saved.GroupName.EnUS)
	require.Equal(t, "/qr.png", saved.QRImageURL)
	require.Empty(t, saved.GroupNumber)
	raw, err := json.Marshal(saved)
	require.NoError(t, err)
	require.JSONEq(t, string(raw), repo.values[service.SettingKeyCommunityContact])
	require.Contains(t, rec.Body.String(), `"enabled":false`)
	require.Contains(t, rec.Body.String(), `"enabled":true`)
	public, err := h.settingService.GetPublicSettings(context.Background())
	require.NoError(t, err)
	require.Equal(t, saved, public.CommunityContact)
}

func TestSettingsCommunityContactExplicitEmptyObjectClearsConfiguration(t *testing.T) {
	h, repo := newStepUpSwitchTestHandler(t, map[string]string{service.SettingKeyCommunityContact: `{"notice":{"en-US":"Events"},"items":[{"group_number":"10000001"}],"group_number":"10000001"}`})
	rec := doUpdateSettings(t, h, map[string]any{"community_contact": map[string]any{}}, nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, service.CommunityContactSettings{}, readCommunityContactResponse(t, rec))
	var stored service.CommunityContactSettings
	require.NoError(t, json.Unmarshal([]byte(repo.values[service.SettingKeyCommunityContact]), &stored))
	require.Equal(t, service.CommunityContactSettings{}, stored)
	public, err := h.settingService.GetPublicSettings(context.Background())
	require.NoError(t, err)
	require.Equal(t, service.CommunityContactSettings{}, public.CommunityContact)
}

func TestSettingsCommunityContactRejectsInvalidConfigurationBeforeWriting(t *testing.T) {
	for _, value := range []service.CommunityContactSettings{
		{GroupNumber: "two\nlines"}, {InviteURL: "javascript:alert(1)"},
		{InviteURL: "https://name:pass@outside.example/invite"}, {QRImageURL: "//outside.example/qr.png"},
		{QRImageURL: "/\\outside.example/qr.png"},
		{Items: []service.CommunityContactItem{{DefaultFor: []string{"unknown"}}}},
		{Items: []service.CommunityContactItem{{QRImageURL: "//outside.example/qr.png"}}},
	} {
		h, repo := newStepUpSwitchTestHandler(t, map[string]string{
			service.SettingKeySiteName: "Existing site", service.SettingKeyCommunityContact: `{"group_number":"10000001"}`,
		})
		invalidated := false
		h.settingService.SetOnUpdateCallback(func() { invalidated = true })
		rec := doUpdateSettings(t, h, map[string]any{"site_name": "Do not save", "community_contact": value}, nil)
		require.Equal(t, http.StatusBadRequest, rec.Code)
		require.Contains(t, rec.Body.String(), "INVALID_COMMUNITY_CONTACT")
		require.Equal(t, "Existing site", repo.values[service.SettingKeySiteName])
		require.Equal(t, `{"group_number":"10000001"}`, repo.values[service.SettingKeyCommunityContact])
		require.False(t, invalidated)
	}
}

func TestSettingsCommunityContactChangeIsAudited(t *testing.T) {
	before := &service.SystemSettings{}
	after := &service.SystemSettings{CommunityContact: service.CommunityContactSettings{GroupNumber: "10000001"}}
	require.Contains(t, diffSettings(before, after, nil, nil, UpdateSettingsRequest{}), "community_contact")
	require.NotContains(t, diffSettings(after, after, nil, nil, UpdateSettingsRequest{}), "community_contact")
	after.CommunityContact.Items = []service.CommunityContactItem{{ID: "chat", Enabled: true, DefaultFor: []string{"general"}}}
	changed := &service.SystemSettings{CommunityContact: after.CommunityContact}
	changed.CommunityContact.Items = []service.CommunityContactItem{{ID: "chat", Enabled: true, DefaultFor: []string{"sidebar"}}}
	require.Contains(t, diffSettings(after, changed, nil, nil, UpdateSettingsRequest{}), "community_contact")
	changed.CommunityContact.Items[0].DefaultFor = []string{"general"}
	require.NotContains(t, diffSettings(after, changed, nil, nil, UpdateSettingsRequest{}), "community_contact")
	changed.CommunityContact.Notice.EnUS = "Events"
	require.Contains(t, diffSettings(after, changed, nil, nil, UpdateSettingsRequest{}), "community_contact")
}

func TestSettingsCommunityContactRejectsWrongJSONTypes(t *testing.T) {
	for _, value := range []any{
		"text", []string{}, map[string]any{"group_name": "text"}, map[string]any{"group_number": 123},
		json.RawMessage(`{"items":[null]}`), json.RawMessage(`{"items":[{"enabled":"false"}]}`),
	} {
		h, repo := newStepUpSwitchTestHandler(t, map[string]string{service.SettingKeyCommunityContact: `{"group_number":"10000001"}`})
		rec := doUpdateSettings(t, h, map[string]any{"community_contact": value}, nil)
		require.Equal(t, http.StatusBadRequest, rec.Code)
		require.Equal(t, `{"group_number":"10000001"}`, repo.values[service.SettingKeyCommunityContact])
	}
}
