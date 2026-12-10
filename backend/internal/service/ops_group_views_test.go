package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOpsGroupViewsValidation(t *testing.T) {
	valid := OpsGroupView{ID: " production ", Name: " 核心线上组 ", Platform: " OpenAI ", GroupIDs: []int64{5, 1, 5}}
	got, err := normalizeOpsGroupViews(OpsGroupViewsSettings{
		GroupViews: []OpsGroupView{valid}, DefaultGroupViewID: " production ", PinnedGroupIDs: []int64{5, 1, 1},
	})
	require.NoError(t, err)
	require.Equal(t, OpsGroupView{ID: "production", Name: "核心线上组", Platform: "openai", GroupIDs: []int64{1, 5}}, got.GroupViews[0])
	require.Equal(t, "production", got.DefaultGroupViewID)
	require.Equal(t, []int64{1, 5}, got.PinnedGroupIDs)

	for name, cfg := range map[string]OpsGroupViewsSettings{
		"duplicate view ID": {GroupViews: []OpsGroupView{valid, valid}},
		"unknown default":   {GroupViews: []OpsGroupView{valid}, DefaultGroupViewID: "missing"},
		"nonpositive pin":   {PinnedGroupIDs: []int64{0}},
		"too many pins":     {PinnedGroupIDs: make([]int64, 501)},
		"too many views":    {GroupViews: make([]OpsGroupView, 31)},
		"invalid platform":  {GroupViews: []OpsGroupView{{ID: "core", Name: "Core", Platform: "unknown"}}},
		"invalid view ID":   {GroupViews: []OpsGroupView{{ID: "a/b", Name: "Core"}}},
		"invalid group ID":  {GroupViews: []OpsGroupView{{ID: "core", Name: "Core", GroupIDs: []int64{-1}}}},
		"too many groups":   {GroupViews: []OpsGroupView{{ID: "core", Name: "Core", GroupIDs: make([]int64, 101)}}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := normalizeOpsGroupViews(cfg)
			require.Error(t, err)
		})
	}
}

func TestOpsGroupViewsPersistWithoutOverwritingAdvancedSettings(t *testing.T) {
	ctx := context.Background()
	repo := newRuntimeSettingRepoStub()
	repo.values[SettingKeyOpsAdvancedSettings] = `{"display_alert_events":false,"auto_refresh_interval_seconds":45}`
	svc := &OpsService{settingRepo: repo}
	views := []OpsGroupView{{ID: "core", Name: "Core", GroupIDs: []int64{4, 2}}}
	defaultID := "core"
	saved, err := svc.UpdateOpsGroupViews(ctx, OpsGroupViewsPatch{GroupViews: &views, DefaultGroupViewID: &defaultID})
	require.NoError(t, err)
	saved.GroupViews[0].GroupIDs[0] = 99
	settings, err := svc.GetOpsAdvancedSettings(ctx)
	require.NoError(t, err)
	require.False(t, settings.DisplayAlertEvents)
	require.Equal(t, 45, settings.AutoRefreshIntervalSec)
	require.Equal(t, []int64{2, 4}, settings.GroupViews[0].GroupIDs)

	pins := []int64{4}
	_, err = svc.UpdateOpsGroupViews(ctx, OpsGroupViewsPatch{PinnedGroupIDs: &pins})
	require.NoError(t, err)
	legacy := defaultOpsAdvancedSettings()
	legacy.AutoRefreshIntervalSec = 60
	_, err = svc.UpdateOpsAdvancedSettings(ctx, legacy)
	require.NoError(t, err)

	reloaded := &OpsService{settingRepo: repo}
	require.NoError(t, reloaded.RefreshRuntimeSettings(ctx))
	settings, err = reloaded.GetOpsAdvancedSettings(ctx)
	require.NoError(t, err)
	require.Equal(t, "core", settings.DefaultGroupViewID)
	require.Equal(t, []int64{4}, settings.PinnedGroupIDs)
	require.Equal(t, 60, settings.AutoRefreshIntervalSec)
}
