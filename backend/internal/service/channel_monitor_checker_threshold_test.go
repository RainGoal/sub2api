package service

import (
	"fmt"
	"testing"
	"time"
)

func TestChannelMonitorDegradedThreshold(t *testing.T) {
	tests := []struct {
		name      string
		latency   time.Duration
		threshold time.Duration
		status    string
	}{
		{"below twelve seconds", 12*time.Second - time.Nanosecond, monitorDegradedThreshold, MonitorStatusOperational},
		{"exactly twelve seconds", 12 * time.Second, monitorDegradedThreshold, MonitorStatusOperational},
		{"just over twelve seconds", 12*time.Second + time.Nanosecond, monitorDegradedThreshold, MonitorStatusDegraded},
		{"custom threshold exceeded", 6 * time.Second, 3 * time.Second, MonitorStatusDegraded},
		{"custom threshold met", 13 * time.Second, 20 * time.Second, MonitorStatusOperational},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			latencyMs := int(tt.latency / time.Millisecond)
			result := finalizeOperationalOrDegraded(&CheckResult{}, tt.latency, latencyMs, tt.threshold)
			if result.Status != tt.status {
				t.Fatalf("latency %s: got status %q, want %q", tt.latency, result.Status, tt.status)
			}
			wantMessage := ""
			if tt.status == MonitorStatusDegraded {
				wantMessage = fmt.Sprintf("slow response: %dms", latencyMs)
			}
			if result.Message != wantMessage {
				t.Fatalf("latency %s: got message %q, want %q", tt.latency, result.Message, wantMessage)
			}
		})
	}
}
