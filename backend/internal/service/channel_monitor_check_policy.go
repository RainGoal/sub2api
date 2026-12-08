package service

import "time"

type monitorProbeCheckPolicy struct {
	MonitorProbePolicy
	degradedThreshold time.Duration
}

func (r ChannelMonitorRuntime) probeCheckPolicy() monitorProbeCheckPolicy {
	return (monitorProbeCheckPolicy{
		MonitorProbePolicy: MonitorProbePolicy{
			AttemptTimeout:     time.Duration(r.ProbeAttemptTimeoutSeconds) * time.Second,
			MaxAccountSwitches: r.ProbeMaxAccountSwitches,
		},
		degradedThreshold: time.Duration(r.DegradedThresholdSeconds) * time.Second,
	}).withDefaults()
}

func (p monitorProbeCheckPolicy) withDefaults() monitorProbeCheckPolicy {
	if p.MonitorProbePolicy == (MonitorProbePolicy{}) {
		p.MonitorProbePolicy = defaultMonitorProbePolicy()
	}
	if p.degradedThreshold == 0 {
		p.degradedThreshold = monitorDegradedThreshold
	}
	return p
}

func (p monitorProbeCheckPolicy) headerTimeout() time.Duration {
	return min(time.Duration(1+p.MaxAccountSwitches)*p.AttemptTimeout+monitorProbeHeaderBuffer, monitorProbeHeaderLimit)
}

func (p monitorProbeCheckPolicy) requestTimeout() time.Duration {
	return p.headerTimeout() + monitorProbeBodyBuffer
}
