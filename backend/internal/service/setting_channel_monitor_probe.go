package service

import (
	"strconv"
	"strings"
)

const (
	ChannelMonitorProbeAttemptTimeoutDefaultSeconds = 10
	ChannelMonitorProbeAttemptTimeoutMinSeconds     = 3
	ChannelMonitorProbeAttemptTimeoutMaxSeconds     = 30
	ChannelMonitorProbeMaxAccountSwitchesDefault    = 2
	ChannelMonitorProbeMaxAccountSwitchesMin        = 0
	ChannelMonitorProbeMaxAccountSwitchesMax        = 10
	ChannelMonitorDegradedThresholdDefaultSeconds   = 12
	ChannelMonitorDegradedThresholdMinSeconds       = 1
	ChannelMonitorDegradedThresholdMaxSeconds       = 120
)

func parseChannelMonitorProbeSettings(values map[string]string) (attemptTimeout, maxSwitches, degradedThreshold int) {
	attemptTimeout = parseBoundedMonitorSetting(values[SettingKeyChannelMonitorProbeAttemptTimeoutSeconds],
		ChannelMonitorProbeAttemptTimeoutDefaultSeconds, ChannelMonitorProbeAttemptTimeoutMinSeconds, ChannelMonitorProbeAttemptTimeoutMaxSeconds)
	maxSwitches = parseBoundedMonitorSetting(values[SettingKeyChannelMonitorProbeMaxAccountSwitches],
		ChannelMonitorProbeMaxAccountSwitchesDefault, ChannelMonitorProbeMaxAccountSwitchesMin, ChannelMonitorProbeMaxAccountSwitchesMax)
	degradedThreshold = parseBoundedMonitorSetting(values[SettingKeyChannelMonitorDegradedThresholdSeconds],
		ChannelMonitorDegradedThresholdDefaultSeconds, ChannelMonitorDegradedThresholdMinSeconds, ChannelMonitorDegradedThresholdMaxSeconds)
	return attemptTimeout, maxSwitches, degradedThreshold
}

func parseBoundedMonitorSetting(raw string, fallback, lower, upper int) int {
	value, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return fallback
	}
	return min(max(value, lower), upper)
}
