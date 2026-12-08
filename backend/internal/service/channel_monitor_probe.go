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
	channelMonitorPolicyProbeVersion  = "v3"
	channelMonitorProbeHeaderMaxLen   = 160
	channelMonitorProbeMaxAge         = 2 * time.Minute
	channelMonitorProbeAttemptTimeout = ChannelMonitorProbeAttemptTimeoutDefaultSeconds * time.Second
)

type channelMonitorProbeContextKey struct{}

type MonitorProbePolicy struct {
	AttemptTimeout     time.Duration
	MaxAccountSwitches int
}

func defaultMonitorProbePolicy() MonitorProbePolicy {
	return MonitorProbePolicy{AttemptTimeout: channelMonitorProbeAttemptTimeout, MaxAccountSwitches: ChannelMonitorProbeMaxAccountSwitchesDefault}
}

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

func SignChannelMonitorProbeV3(apiKey, probeID string, now time.Time, policy MonitorProbePolicy) string {
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" || !validChannelMonitorProbeID(probeID) {
		return ""
	}
	attemptSeconds := min(max(int(policy.AttemptTimeout/time.Second), ChannelMonitorProbeAttemptTimeoutMinSeconds), ChannelMonitorProbeAttemptTimeoutMaxSeconds)
	switches := min(max(policy.MaxAccountSwitches, 0), ChannelMonitorProbeMaxAccountSwitchesMax)
	payload := strings.Join([]string{channelMonitorPolicyProbeVersion, strconv.FormatInt(now.Unix(), 10),
		probeID, strconv.Itoa(attemptSeconds), strconv.Itoa(switches)}, ".")
	return signChannelMonitorProbe(apiKey, payload)
}

// ParseChannelMonitorProbeHeader returns an empty ID for authenticated legacy probes.
func ParseChannelMonitorProbeHeader(value, apiKey string, now time.Time) (string, bool) {
	probeID, _, valid := parseChannelMonitorProbeHeader(value, apiKey, now)
	return probeID, valid
}

func parseChannelMonitorProbeHeader(value, apiKey string, now time.Time) (string, MonitorProbePolicy, bool) {
	value, apiKey = strings.TrimSpace(value), strings.TrimSpace(apiKey)
	if value == "" || apiKey == "" || len(value) > channelMonitorProbeHeaderMaxLen {
		return "", MonitorProbePolicy{}, false
	}
	parts := strings.Split(value, ".")
	policy := defaultMonitorProbePolicy()
	var probeID string
	switch {
	case len(parts) == 3 && parts[0] == channelMonitorProbeVersion:
	case len(parts) == 4 && parts[0] == channelMonitorTraceProbeVersion && validChannelMonitorProbeID(parts[2]):
		probeID = parts[2]
	case len(parts) == 6 && parts[0] == channelMonitorPolicyProbeVersion && validChannelMonitorProbeID(parts[2]):
		probeID = parts[2]
	default:
		return "", MonitorProbePolicy{}, false
	}
	timestamp, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || now.Sub(time.Unix(timestamp, 0)) > channelMonitorProbeMaxAge ||
		time.Unix(timestamp, 0).Sub(now) > channelMonitorProbeMaxAge {
		return "", MonitorProbePolicy{}, false
	}
	last := strings.LastIndexByte(value, '.')
	actual, err := hex.DecodeString(value[last+1:])
	if err != nil || !hmac.Equal(actual, channelMonitorProbeSignature(apiKey, value[:last])) {
		return "", MonitorProbePolicy{}, false
	}
	if parts[0] == channelMonitorPolicyProbeVersion {
		attemptSeconds, attemptErr := strconv.ParseInt(parts[3], 10, 32)
		switches, switchesErr := strconv.ParseInt(parts[4], 10, 32)
		if attemptErr != nil || switchesErr != nil || strconv.FormatInt(attemptSeconds, 10) != parts[3] ||
			strconv.FormatInt(switches, 10) != parts[4] {
			return "", MonitorProbePolicy{}, false
		}
		policy.AttemptTimeout = time.Duration(min(max(int(attemptSeconds), ChannelMonitorProbeAttemptTimeoutMinSeconds), ChannelMonitorProbeAttemptTimeoutMaxSeconds)) * time.Second
		policy.MaxAccountSwitches = min(max(int(switches), 0), ChannelMonitorProbeMaxAccountSwitchesMax)
	}
	return probeID, policy, true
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
	if IsChannelMonitorProbe(ctx) {
		return ctx
	}
	return withChannelMonitorProbePolicy(ctx, defaultMonitorProbePolicy())
}

func withChannelMonitorProbePolicy(ctx context.Context, policy MonitorProbePolicy) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, channelMonitorProbeContextKey{}, policy)
}

func IsChannelMonitorProbe(ctx context.Context) bool {
	_, marked := channelMonitorProbePolicy(ctx)
	return marked
}

func channelMonitorProbePolicy(ctx context.Context) (MonitorProbePolicy, bool) {
	if ctx == nil {
		return MonitorProbePolicy{}, false
	}
	policy, marked := ctx.Value(channelMonitorProbeContextKey{}).(MonitorProbePolicy)
	return policy, marked
}

func EffectiveMonitorProbeMaxAccountSwitches(ctx context.Context, fallback int) int {
	if policy, marked := channelMonitorProbePolicy(ctx); marked {
		return policy.MaxAccountSwitches
	}
	return fallback
}

// ChannelMonitorProbeAttemptContext bounds one selected account. The caller's
// context remains the total group-probe budget so failover can select another account.
func ChannelMonitorProbeAttemptContext(ctx context.Context) (context.Context, context.CancelFunc) {
	policy, marked := channelMonitorProbePolicy(ctx)
	if !marked {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, policy.AttemptTimeout)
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
