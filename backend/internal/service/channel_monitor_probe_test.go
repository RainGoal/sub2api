package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestChannelMonitorProbeHeaderIsBoundToAPIKeyAndExpires(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	header := BuildChannelMonitorProbeHeader("sk-monitor", now)

	if !VerifyChannelMonitorProbeHeader(header, "sk-monitor", now.Add(30*time.Second)) {
		t.Fatal("expected probe header to verify")
	}
	if VerifyChannelMonitorProbeHeader(header, "sk-other", now) {
		t.Fatal("probe header must be bound to the API key")
	}
	if VerifyChannelMonitorProbeHeader(header, "sk-monitor", now.Add(channelMonitorProbeMaxAge+time.Second)) {
		t.Fatal("expired probe header must be rejected")
	}
}

func TestChannelMonitorProbeHeaderAuthenticatesProbeID(t *testing.T) {
	const key = "test-monitor-key"
	now := time.Unix(1_700_000_000, 0)
	legacy := BuildChannelMonitorProbeHeader(key, now)
	id, valid := ParseChannelMonitorProbeHeader(legacy, key, now)
	require.True(t, valid)
	require.Empty(t, id)

	probeID := uuid.NewString()
	header := BuildChannelMonitorProbeHeaderWithID(key, now, probeID)
	id, valid = ParseChannelMonitorProbeHeader(header, key, now)
	require.True(t, valid)
	require.Equal(t, probeID, id)
	require.Empty(t, BuildChannelMonitorProbeHeaderWithID(key, now, "invalid"))
	require.False(t, VerifyChannelMonitorProbeHeader(strings.Replace(header, probeID, uuid.NewString(), 1), key, now))
	require.False(t, VerifyChannelMonitorProbeHeader(header, "other-key", now))
	require.False(t, VerifyChannelMonitorProbeHeader(header, key, now.Add(3*time.Minute)))
}

func TestChannelMonitorProbeAttemptContextHasPerAccountDeadline(t *testing.T) {
	base := WithChannelMonitorProbe(context.Background())
	attempt, cancel := ChannelMonitorProbeAttemptContext(base)
	defer cancel()

	deadline, ok := attempt.Deadline()
	if !ok {
		t.Fatal("expected monitor attempt deadline")
	}
	remaining := time.Until(deadline)
	if remaining <= 0 || remaining > channelMonitorProbeAttemptTimeout {
		t.Fatalf("unexpected attempt deadline: %s", remaining)
	}
}

func TestChannelMonitorProbeV3Policy(t *testing.T) {
	const key = "test-monitor-key"
	now := time.Unix(1_700_000_000, 0)
	id := uuid.NewString()
	for _, tt := range []struct {
		name   string
		header string
		policy MonitorProbePolicy
		valid  bool
	}{
		{"legacy", BuildChannelMonitorProbeHeader(key, now), defaultMonitorProbePolicy(), true},
		{"trace", BuildChannelMonitorProbeHeaderWithID(key, now, id), defaultMonitorProbePolicy(), true},
		{"zero switches", SignChannelMonitorProbeV3(key, id, now, MonitorProbePolicy{7 * time.Second, 0}), MonitorProbePolicy{7 * time.Second, 0}, true},
		{"max switches", SignChannelMonitorProbeV3(key, id, now, MonitorProbePolicy{30 * time.Second, 10}), MonitorProbePolicy{30 * time.Second, 10}, true},
		{"clamped signer", SignChannelMonitorProbeV3(key, id, now, MonitorProbePolicy{60 * time.Second, -1}), MonitorProbePolicy{30 * time.Second, 0}, true},
		{"clamped parser", signChannelMonitorProbe(key, "v3.1700000000."+id+".1.12"), MonitorProbePolicy{3 * time.Second, 10}, true},
		{"malformed", signChannelMonitorProbe(key, "v3.1700000000."+id+".3.0.0"), MonitorProbePolicy{}, false},
		{"decimal", signChannelMonitorProbe(key, "v3.1700000000."+id+".3e1.2"), MonitorProbePolicy{}, false},
		{"overflow", signChannelMonitorProbe(key, "v3.1700000000."+id+".999999999999.2"), MonitorProbePolicy{}, false},
		{"noncanonical", signChannelMonitorProbe(key, "v3.1700000000."+id+".03.02"), MonitorProbePolicy{}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			gotID, got, valid := parseChannelMonitorProbeHeader(tt.header, key, now)
			require.Equal(t, tt.valid, valid)
			require.Equal(t, tt.policy, got)
			if valid && tt.name != "legacy" {
				require.Equal(t, id, gotID)
			}
		})
	}

	// A valid v3 marker can exceed the old 128-byte limit.
	farFuture := time.Unix(170_000_000_000_000_000, 0)
	longHeader := SignChannelMonitorProbeV3(key, id, farFuture, MonitorProbePolicy{30 * time.Second, 10})
	require.Greater(t, len(longHeader), 128)
	require.True(t, VerifyChannelMonitorProbeHeader(longHeader, key, farFuture))
	longTimestamp := strings.Repeat("0", channelMonitorProbeHeaderMaxLen) + strconv.FormatInt(now.Unix(), 10)
	oversized := signChannelMonitorProbe(key, "v3."+longTimestamp+"."+id+".30.10")
	require.False(t, VerifyChannelMonitorProbeHeader(oversized, key, now))

	header := SignChannelMonitorProbeV3(key, id, now, MonitorProbePolicy{17 * time.Second, 4})
	require.False(t, VerifyChannelMonitorProbeHeader(header, "other", now))
	require.False(t, VerifyChannelMonitorProbeHeader(header, key, now.Add(channelMonitorProbeMaxAge+time.Second)))
	require.False(t, VerifyChannelMonitorProbeHeader(strings.Replace(header, ".17.4.", ".18.4.", 1), key, now))
	require.False(t, VerifyChannelMonitorProbeHeader(strings.Replace(header, ".17.4.", ".17.0.", 1), key, now))
}

func TestChannelMonitorProbeV3ContextWithoutTraceStore(t *testing.T) {
	const key = "test-monitor-key"
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
	c.Request.Header.Set(ChannelMonitorProbeHeaderName, SignChannelMonitorProbeV3(key, uuid.NewString(),
		time.Now(), MonitorProbePolicy{7 * time.Second, 0}))
	require.Nil(t, BeginChannelMonitorProbe(c, key, nil))
	base := c.Request.Context()
	require.Equal(t, 0, EffectiveMonitorProbeMaxAccountSwitches(base, 9))
	require.Equal(t, 9, EffectiveMonitorProbeMaxAccountSwitches(context.Background(), 9))
	start := time.Now()
	attempt, cancel := ChannelMonitorProbeAttemptContext(base)
	defer cancel()
	deadline, ok := attempt.Deadline()
	require.True(t, ok)
	require.WithinDuration(t, start.Add(7*time.Second), deadline, time.Second)
}

func TestNewChannelMonitorProbeTimeoutFailoverErrorOnlyForMarkedRequest(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	req = req.WithContext(WithChannelMonitorProbe(req.Context()))
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = req

	err := NewChannelMonitorProbeTimeoutFailoverError(c, nil, context.DeadlineExceeded)
	if err == nil || err.StatusCode != http.StatusGatewayTimeout || !err.ShouldRetryNextAccount() {
		t.Fatalf("expected retryable monitor timeout failover, got %#v", err)
	}

	ordinary := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	c.Request = ordinary
	if err := NewChannelMonitorProbeTimeoutFailoverError(c, nil, context.DeadlineExceeded); err != nil {
		t.Fatalf("ordinary request must not use monitor failover: %#v", err)
	}
}
