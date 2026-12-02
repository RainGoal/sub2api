//go:build unit

package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func badgeFixture() domain.GroupBadges {
	past, future := time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	return domain.GroupBadges{
		{Text: "上新", TextEn: "Fresh", Tone: "accent", IsNew: true, ExpiresAt: &future},
		{Text: "推荐", Tone: "info"},
		{Text: "已过期", TextEn: "Expired", Tone: "neutral", ExpiresAt: &past},
	}
}

type badgeGroupRepo struct {
	service.GroupRepository
	groups []service.Group
}

func (r badgeGroupRepo) ListActive(context.Context) ([]service.Group, error) { return r.groups, nil }

type badgeUserRepo struct{ service.UserRepository }

func (badgeUserRepo) GetByID(context.Context, int64) (*service.User, error) {
	return &service.User{ID: 1}, nil
}

type badgeSubscriptionRepo struct {
	service.UserSubscriptionRepository
}

func (badgeSubscriptionRepo) ListActiveByUserID(context.Context, int64) ([]service.UserSubscription, error) {
	return nil, nil
}

func badgeRequest(t *testing.T, r http.Handler, path, language string) map[string]json.RawMessage {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Accept-Language", language)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Equal(t, []string{"Origin", "Accept-Language"}, w.Header().Values("Vary"))
	var envelope map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &envelope))
	return envelope
}

func badgeRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Writer.Header().Add("Vary", "Origin") })
	return r
}

func TestGroupResponseVaryDoesNotDuplicateLanguage(t *testing.T) {
	r := badgeRouter()
	r.GET("/groups", func(c *gin.Context) {
		c.Writer.Header().Set("Vary", "Origin, accept-language")
		NewAPIKeyHandler(nil, nil).GetAvailableGroups(c)
	})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/groups", nil))
	require.Equal(t, http.StatusUnauthorized, w.Code)
	require.Equal(t, []string{"Origin, accept-language"}, w.Header().Values("Vary"))
}

func requireUserBadges(t *testing.T, raw json.RawMessage, first, second string) {
	t.Helper()
	var badges []map[string]any
	require.NoError(t, json.Unmarshal(raw, &badges))
	require.Len(t, badges, 2)
	require.Equal(t, first, badges[0]["text"])
	require.Equal(t, second, badges[1]["text"])
	require.Equal(t, "accent", badges[0]["tone"])
	require.Equal(t, true, badges[0]["is_new"])
	require.Contains(t, badges[0], "expires_at")
	require.NotContains(t, badges[0], "text_en")
}

func TestAPIKeyHandlerAvailableGroupsBadgesAndSortOrder(t *testing.T) {
	groupRepo := badgeGroupRepo{groups: []service.Group{{ID: 7, Name: "Group", SortOrder: 23, Badges: badgeFixture()}}}
	svc := service.NewAPIKeyService(nil, badgeUserRepo{}, groupRepo, badgeSubscriptionRepo{}, nil, nil, &config.Config{})
	h := NewAPIKeyHandler(svc, nil)
	r := badgeRouter()
	r.GET("/groups", func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 1})
		h.GetAvailableGroups(c)
	})
	for _, tc := range []struct{ lang, first, second string }{{"en-US,en;q=0.9", "Fresh", "Featured"}, {"zh-CN", "上新", "推荐"}} {
		t.Run(tc.lang, func(t *testing.T) {
			var groups []map[string]json.RawMessage
			require.NoError(t, json.Unmarshal(badgeRequest(t, r, "/groups", tc.lang)["data"], &groups))
			require.Len(t, groups, 1)
			require.JSONEq(t, `23`, string(groups[0]["sort_order"]))
			requireUserBadges(t, groups[0]["badges"], tc.first, tc.second)
		})
	}
}

type badgeChannelRepo struct{ service.ChannelRepository }

func (badgeChannelRepo) ListAll(context.Context) ([]service.Channel, error) {
	return []service.Channel{{ID: 1, Name: "Channel", Status: service.StatusActive, GroupIDs: []int64{7},
		ModelPricing: []service.ChannelModelPricing{{Platform: service.PlatformOpenAI, Models: []string{"gpt-example"}, BillingMode: service.BillingModeToken}},
	}}, nil
}

func TestModelPlazaHandlerBadgesSortOrderAndCreatedAt(t *testing.T) {
	created := time.Date(2025, 4, 3, 2, 1, 0, 0, time.UTC)
	groups := badgeGroupRepo{groups: []service.Group{{ID: 7, Name: "Group", Platform: service.PlatformOpenAI, SortOrder: 23, CreatedAt: created, Badges: badgeFixture()}}}
	h := NewModelPlazaHandler(service.NewModelPlazaService(badgeChannelRepo{}, groups, nil, nil, nil), nil,
		service.NewSettingService(plazaVarySettingRepo{}, &config.Config{}), nil)
	r := badgeRouter()
	r.GET("/plaza", h.Get)
	var data struct {
		Groups []map[string]json.RawMessage `json:"groups"`
	}
	require.NoError(t, json.Unmarshal(badgeRequest(t, r, "/plaza", "en")["data"], &data))
	require.Len(t, data.Groups, 1)
	require.JSONEq(t, `23`, string(data.Groups[0]["sort_order"]))
	require.JSONEq(t, `"2025-04-03T02:01:00Z"`, string(data.Groups[0]["created_at"]))
	requireUserBadges(t, data.Groups[0]["badges"], "Fresh", "Featured")
}

func TestModelPlazaBadgesWithoutGroupStillFilterAndLocalize(t *testing.T) {
	past := time.Now().Add(-time.Hour)
	groups := toLocalizedModelPlazaGroups([]service.PlazaGroup{{Badges: []domain.UserGroupBadge{
		{Text: "上新", Tone: "accent", IsNew: true},
		{Text: "过期", Tone: "neutral", ExpiresAt: &past},
	}}}, nil, "en-US")
	require.Len(t, groups[0].Badges, 1)
	require.Equal(t, "New", groups[0].Badges[0].Text)
}

type badgeMonitorRepo struct {
	service.ChannelMonitorRepository
	monitors []*service.ChannelMonitor
}

func (r badgeMonitorRepo) ListEnabled(context.Context) ([]*service.ChannelMonitor, error) {
	return r.monitors, nil
}
func (r badgeMonitorRepo) GetByID(_ context.Context, id int64) (*service.ChannelMonitor, error) {
	for _, m := range r.monitors {
		if m.ID == id {
			return m, nil
		}
	}
	return nil, service.ErrChannelMonitorNotFound
}
func (badgeMonitorRepo) ListLatestForMonitorIDs(context.Context, []int64) (map[int64][]*service.ChannelMonitorLatest, error) {
	return nil, nil
}
func (badgeMonitorRepo) ComputeAvailabilityForMonitors(context.Context, []int64, int) (map[int64][]*service.ChannelMonitorAvailability, error) {
	return nil, nil
}
func (badgeMonitorRepo) ListRecentHistoryForMonitors(context.Context, []int64, map[int64]string, int) (map[int64][]*service.ChannelMonitorHistoryEntry, error) {
	return nil, nil
}
func (badgeMonitorRepo) ListLatestPerModel(context.Context, int64) ([]*service.ChannelMonitorLatest, error) {
	return nil, nil
}
func (badgeMonitorRepo) ComputeAvailability(context.Context, int64, int) ([]*service.ChannelMonitorAvailability, error) {
	return nil, nil
}

func TestChannelMonitorUserHandlerGroupBadgesListAndDetail(t *testing.T) {
	id := int64(7)
	repo := badgeMonitorRepo{monitors: []*service.ChannelMonitor{
		{ID: 1, Name: "Bound", GroupID: &id, GroupBadges: badgeFixture(), Enabled: true},
		{ID: 2, Name: "Unbound", GroupBadges: badgeFixture(), Enabled: true},
	}}
	h := NewChannelMonitorUserHandler(service.NewChannelMonitorService(repo, nil), nil)
	r := badgeRouter()
	r.GET("/monitors", h.List)
	r.GET("/monitors/:id/status", h.GetStatus)
	var list struct {
		Items []map[string]json.RawMessage `json:"items"`
	}
	require.NoError(t, json.Unmarshal(badgeRequest(t, r, "/monitors", "en")["data"], &list))
	require.Len(t, list.Items, 2)
	requireUserBadges(t, list.Items[0]["group_badges"], "Fresh", "Featured")
	require.NotContains(t, list.Items[1], "group_badges")
	for _, tc := range []struct{ lang, first, second string }{{"en", "Fresh", "Featured"}, {"zh", "上新", "推荐"}} {
		var detail map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(badgeRequest(t, r, "/monitors/1/status", tc.lang)["data"], &detail))
		requireUserBadges(t, detail["group_badges"], tc.first, tc.second)
	}
	var unbound map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(badgeRequest(t, r, "/monitors/2/status", "en")["data"], &unbound))
	require.NotContains(t, unbound, "group_badges")
}
