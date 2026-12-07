package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

const (
	ChannelMonitorProbeHeaderName     = "X-Sub2API-Monitor-Probe"
	channelMonitorProbeVersion        = "v1"
	channelMonitorTraceProbeVersion   = "v2"
	channelMonitorProbeMaxAge         = 2 * time.Minute
	channelMonitorProbeAttemptTimeout = 10 * time.Second
)

type channelMonitorProbeContextKey struct{}

// BuildChannelMonitorProbeHeader creates a short-lived marker bound to the API key.
// The marker does not grant API-key access; it only identifies an authenticated
// internal probe for monitor-specific routing and timeout/failover behavior.
func BuildChannelMonitorProbeHeader(apiKey string, now time.Time) string {
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return ""
	}
	timestamp := strconv.FormatInt(now.Unix(), 10)
	return signChannelMonitorProbe(apiKey, channelMonitorProbeVersion+"."+timestamp)
}

func VerifyChannelMonitorProbeHeader(value, apiKey string, now time.Time) bool {
	_, valid := ParseChannelMonitorProbeHeader(value, apiKey, now)
	return valid
}

func BuildChannelMonitorProbeHeaderWithID(apiKey string, now time.Time, probeID string) string {
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" || !validChannelMonitorProbeID(probeID) {
		return ""
	}
	timestamp := strconv.FormatInt(now.Unix(), 10)
	return signChannelMonitorProbe(apiKey, channelMonitorTraceProbeVersion+"."+timestamp+"."+probeID)
}

// ParseChannelMonitorProbeHeader returns an empty ID for authenticated legacy probes.
func ParseChannelMonitorProbeHeader(value, apiKey string, now time.Time) (string, bool) {
	value, apiKey = strings.TrimSpace(value), strings.TrimSpace(apiKey)
	if value == "" || apiKey == "" || len(value) > 128 {
		return "", false
	}
	parts := strings.Split(value, ".")
	var probeID string
	switch {
	case len(parts) == 3 && parts[0] == channelMonitorProbeVersion:
	case len(parts) == 4 && parts[0] == channelMonitorTraceProbeVersion && validChannelMonitorProbeID(parts[2]):
		probeID = parts[2]
	default:
		return "", false
	}
	timestamp, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || now.Sub(time.Unix(timestamp, 0)) > channelMonitorProbeMaxAge ||
		time.Unix(timestamp, 0).Sub(now) > channelMonitorProbeMaxAge {
		return "", false
	}
	last := strings.LastIndexByte(value, '.')
	actual, err := hex.DecodeString(value[last+1:])
	if err != nil || !hmac.Equal(actual, channelMonitorProbeSignature(apiKey, value[:last])) {
		return "", false
	}
	return probeID, true
}

func validChannelMonitorProbeID(probeID string) bool {
	id, err := uuid.Parse(probeID)
	return err == nil && id != uuid.Nil && id.String() == probeID
}

func signChannelMonitorProbe(apiKey, payload string) string {
	return payload + "." + hex.EncodeToString(channelMonitorProbeSignature(apiKey, payload))
}

func channelMonitorProbeSignature(apiKey, payload string) []byte {
	mac := hmac.New(sha256.New, []byte(apiKey))
	_, _ = mac.Write([]byte(payload))
	return mac.Sum(nil)
}

func WithChannelMonitorProbe(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, channelMonitorProbeContextKey{}, true)
}

func IsChannelMonitorProbe(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	marked, _ := ctx.Value(channelMonitorProbeContextKey{}).(bool)
	return marked
}

// ChannelMonitorProbeAttemptContext bounds one selected account. The caller's
// context remains the total group-probe budget so failover can select another account.
func ChannelMonitorProbeAttemptContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if !IsChannelMonitorProbe(ctx) {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, channelMonitorProbeAttemptTimeout)
}

func NewChannelMonitorProbeTimeoutFailoverError(c *gin.Context, resp *http.Response, err error) *UpstreamFailoverError {
	if !IsChannelMonitorProbeContext(c) || !isChannelMonitorProbeTimeout(err) {
		return nil
	}
	var headers http.Header
	if resp != nil {
		headers = resp.Header.Clone()
		if resp.Body != nil {
			_ = resp.Body.Close()
		}
	}
	return &UpstreamFailoverError{
		StatusCode: http.StatusGatewayTimeout, ResponseHeaders: headers,
		ResponseBody:             []byte(`{"error":{"type":"monitor_probe_timeout","message":"Upstream produced no response before the monitor deadline"}}`),
		SafeToFailoverAfterWrite: true,
		MonitorProbeTimeout:      true,
	}
}

func IsChannelMonitorProbeContext(c *gin.Context) bool {
	return c != nil && c.Request != nil && IsChannelMonitorProbe(c.Request.Context())
}

func isChannelMonitorProbeTimeout(err error) bool {
	return errors.Is(err, context.DeadlineExceeded)
}
