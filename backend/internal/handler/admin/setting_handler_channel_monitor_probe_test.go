//go:build unit

package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler/dto"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestUpdateChannelMonitorProbeSettings(t *testing.T) {
	h, repo := newStepUpSwitchTestHandler(t, map[string]string{})
	timeoutKey := service.SettingKeyChannelMonitorProbeAttemptTimeoutSeconds
	switchesKey := service.SettingKeyChannelMonitorProbeMaxAccountSwitches
	thresholdKey := service.SettingKeyChannelMonitorDegradedThresholdSeconds

	rec := doUpdateSettings(t, h, map[string]any{}, nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NotContains(t, repo.values, timeoutKey)
	require.NotContains(t, repo.values, switchesKey)
	require.NotContains(t, repo.values, thresholdKey)

	rec = doUpdateSettings(t, h, map[string]any{timeoutKey: 30, switchesKey: 0, thresholdKey: 1}, nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, "30", repo.values[timeoutKey])
	require.Equal(t, "0", repo.values[switchesKey])
	require.Equal(t, "1", repo.values[thresholdKey])
	var result struct {
		Data dto.SystemSettings `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
	require.Equal(t, 30, result.Data.ChannelMonitorProbeAttemptTimeoutSeconds)
	require.Equal(t, 0, result.Data.ChannelMonitorProbeMaxAccountSwitches)
	require.Equal(t, 1, result.Data.ChannelMonitorDegradedThresholdSeconds)

	rec = doUpdateSettings(t, h, map[string]any{timeoutKey: nil, thresholdKey: 120}, nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rt := h.settingService.GetChannelMonitorRuntime(context.Background())
	require.Equal(t, 30, rt.ProbeAttemptTimeoutSeconds)
	require.Equal(t, 0, rt.ProbeMaxAccountSwitches)
	require.Equal(t, 120, rt.DegradedThresholdSeconds)
}

func TestUpdateChannelMonitorProbeSettingsRejectsOutOfRange(t *testing.T) {
	h, repo := newStepUpSwitchTestHandler(t, map[string]string{})
	for key, values := range map[string][]int{
		service.SettingKeyChannelMonitorProbeAttemptTimeoutSeconds: {0, 2, 31},
		service.SettingKeyChannelMonitorProbeMaxAccountSwitches:    {-1, 11},
		service.SettingKeyChannelMonitorDegradedThresholdSeconds:   {0, 121},
	} {
		for _, value := range values {
			rec := doUpdateSettings(t, h, map[string]any{key: value}, nil)
			require.Equal(t, http.StatusBadRequest, rec.Code, "%s=%d: %s", key, value, rec.Body.String())
			require.NotContains(t, repo.values, key)
		}
	}
}

func TestChannelMonitorProbeSettingsAreAudited(t *testing.T) {
	before := &service.SystemSettings{
		ChannelMonitorProbeAttemptTimeoutSeconds: 10,
		ChannelMonitorProbeMaxAccountSwitches:    2,
		ChannelMonitorDegradedThresholdSeconds:   12,
	}
	after := *before
	after.ChannelMonitorProbeAttemptTimeoutSeconds = 20
	after.ChannelMonitorProbeMaxAccountSwitches = 0
	after.ChannelMonitorDegradedThresholdSeconds = 30
	require.ElementsMatch(t, []string{
		service.SettingKeyChannelMonitorProbeAttemptTimeoutSeconds,
		service.SettingKeyChannelMonitorProbeMaxAccountSwitches,
		service.SettingKeyChannelMonitorDegradedThresholdSeconds,
	}, diffSettings(before, &after, nil, nil, UpdateSettingsRequest{}))
}
