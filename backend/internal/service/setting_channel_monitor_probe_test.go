//go:build unit

package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestChannelMonitorProbeSettingsParsing(t *testing.T) {
	tests := []struct {
		name   string
		values map[string]string
		want   [3]int
	}{
		{name: "missing", want: [3]int{10, 2, 12}},
		{"invalid", map[string]string{
			SettingKeyChannelMonitorProbeAttemptTimeoutSeconds: "xx",
			SettingKeyChannelMonitorProbeMaxAccountSwitches:    "",
			SettingKeyChannelMonitorDegradedThresholdSeconds:   "2.5",
		}, [3]int{10, 2, 12}},
		{"valid zero switches", map[string]string{
			SettingKeyChannelMonitorProbeAttemptTimeoutSeconds: " 20 ",
			SettingKeyChannelMonitorProbeMaxAccountSwitches:    "0",
			SettingKeyChannelMonitorDegradedThresholdSeconds:   "45",
		}, [3]int{20, 0, 45}},
		{"lower bounds", map[string]string{
			SettingKeyChannelMonitorProbeAttemptTimeoutSeconds: "0",
			SettingKeyChannelMonitorProbeMaxAccountSwitches:    "-1",
			SettingKeyChannelMonitorDegradedThresholdSeconds:   "-10",
		}, [3]int{3, 0, 1}},
		{"upper bounds", map[string]string{
			SettingKeyChannelMonitorProbeAttemptTimeoutSeconds: "45",
			SettingKeyChannelMonitorProbeMaxAccountSwitches:    "11",
			SettingKeyChannelMonitorDegradedThresholdSeconds:   "121",
		}, [3]int{30, 10, 120}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := NewSettingService(&settingPublicRepoStub{values: tt.values}, &config.Config{})
			settings := svc.parseSettings(tt.values)
			require.Equal(t, tt.want, [3]int{settings.ChannelMonitorProbeAttemptTimeoutSeconds,
				settings.ChannelMonitorProbeMaxAccountSwitches, settings.ChannelMonitorDegradedThresholdSeconds})
			rt := svc.GetChannelMonitorRuntime(context.Background())
			require.Equal(t, tt.want, [3]int{rt.ProbeAttemptTimeoutSeconds, rt.ProbeMaxAccountSwitches, rt.DegradedThresholdSeconds})
		})
	}
}

func TestChannelMonitorProbeRuntimeDefaultsOnRepositoryError(t *testing.T) {
	svc := NewSettingService(&settingPublicRepoStub{err: errors.New("settings unavailable")}, &config.Config{})
	rt := svc.GetChannelMonitorRuntime(context.Background())
	require.True(t, rt.ActiveProbesAllowed())
	require.Equal(t, [3]int{10, 2, 12}, [3]int{rt.ProbeAttemptTimeoutSeconds, rt.ProbeMaxAccountSwitches, rt.DegradedThresholdSeconds})
}

func TestChannelMonitorProbeSettingsStayPrivate(t *testing.T) {
	svc := NewSettingService(&settingPublicRepoStub{values: map[string]string{
		SettingKeyChannelMonitorProbeAttemptTimeoutSeconds: "20",
		SettingKeyChannelMonitorProbeMaxAccountSwitches:    "0",
		SettingKeyChannelMonitorDegradedThresholdSeconds:   "45",
	}}, &config.Config{})
	public, err := svc.GetPublicSettings(context.Background())
	require.NoError(t, err)
	injected, err := svc.GetPublicSettingsForInjection(context.Background())
	require.NoError(t, err)
	for _, view := range []any{public, injected} {
		payload, err := json.Marshal(view)
		require.NoError(t, err)
		require.NotContains(t, string(payload), SettingKeyChannelMonitorProbeAttemptTimeoutSeconds)
		require.NotContains(t, string(payload), SettingKeyChannelMonitorProbeMaxAccountSwitches)
		require.NotContains(t, string(payload), SettingKeyChannelMonitorDegradedThresholdSeconds)
	}
}
