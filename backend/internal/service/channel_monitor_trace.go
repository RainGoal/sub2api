package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/gin-gonic/gin"
)

const (
	MonitorProbeAccountLimit  = 20
	monitorProbeAttemptLimit  = 64
	monitorProbeTraceTTL      = 2 * time.Minute
	monitorProbeTraceIOBudget = 200 * time.Millisecond

	MonitorProbeOutcomeSuccess       = domain.MonitorProbeOutcomeSuccess
	MonitorProbeOutcomeTimeout       = domain.MonitorProbeOutcomeTimeout
	MonitorProbeOutcomeUpstreamError = domain.MonitorProbeOutcomeUpstreamError
	MonitorProbeOutcomeLocalError    = domain.MonitorProbeOutcomeLocalError
)

type MonitorProbePoolSnapshot = domain.MonitorProbePoolSnapshot
type MonitorProbeAccount = domain.MonitorProbeAccount

type probeTrace struct {
	GroupID         int64                        `json:"group_id,omitempty"`
	PoolSnapshot    *MonitorProbePoolSnapshot    `json:"pool_snapshot,omitempty"`
	Attempts        []domain.MonitorProbeAttempt `json:"attempts"`
	FinalHTTPStatus int                          `json:"final_http_status,omitempty"`
}

type probeTraceContextKey struct{}

type ProbeTraceCollector struct {
	mu             sync.Mutex
	probeID        string
	store          *ProbeTraceStore
	attemptTimeout time.Duration
	trace          probeTrace
	eligible       []MonitorProbeAccount
}

// BeginChannelMonitorProbe is called after API key authentication and before
// gateway routing. The returned function publishes the final trace even when
// the client disconnects before the response is finished.
func BeginChannelMonitorProbe(c *gin.Context, apiKey string, store *ProbeTraceStore) func() {
	header := c.GetHeader("X-Sub2api-Monitor-Probe") // Canonical net/http spelling avoids allocation.
	if header == "" {
		return nil
	}
	probeID, policy, valid := parseChannelMonitorProbeHeader(header, apiKey, time.Now())
	if !valid {
		return nil
	}
	ctx := withChannelMonitorProbePolicy(c.Request.Context(), policy)
	if probeID == "" || store == nil {
		c.Request = c.Request.WithContext(ctx)
		return nil
	}
	collector := &ProbeTraceCollector{probeID: probeID, store: store, attemptTimeout: policy.AttemptTimeout}
	c.Request = c.Request.WithContext(context.WithValue(ctx, probeTraceContextKey{}, collector))
	return func() {
		collector.mu.Lock()
		defer collector.mu.Unlock()
		collector.trace.FinalHTTPStatus = c.Writer.Status()
		collector.publish()
	}
}

func ProbeTraceFromContext(ctx context.Context) *ProbeTraceCollector {
	trace, _ := ctx.Value(probeTraceContextKey{}).(*ProbeTraceCollector)
	return trace
}

func (c *ProbeTraceCollector) HasPool() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.trace.PoolSnapshot != nil
}

func (c *ProbeTraceCollector) SetPool(groupID int64, snapshot MonitorProbePoolSnapshot) {
	c.setPoolCandidates(groupID, snapshot, nil)
}

func (c *ProbeTraceCollector) setPoolCandidates(groupID int64, snapshot MonitorProbePoolSnapshot, eligible []MonitorProbeAccount) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.trace.PoolSnapshot != nil {
		return
	}
	snapshot.FilteredDisabled = limitMonitorProbeAccounts(snapshot.FilteredDisabled)
	snapshot.FilteredModelUnsupported = limitMonitorProbeAccounts(snapshot.FilteredModelUnsupported)
	snapshot.FilteredCooldown = limitMonitorProbeAccounts(snapshot.FilteredCooldown)
	if groupID > 0 {
		snapshot.TimeoutChecked = new(bool)
	}
	c.eligible = eligible
	c.trace.GroupID = groupID
	c.trace.PoolSnapshot = &snapshot
	c.publish()
}

// Annotate only the initial scheduling pass. A retry can have different
// exclusions, and the historical snapshot must not be recomputed on read.
func (c *ProbeTraceCollector) timeoutFilter(group int64, blocked map[int64]bool, exhausted bool, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	pool := c.trace.PoolSnapshot
	if c.trace.GroupID != group || pool == nil || pool.AfterTimeout != nil || len(c.trace.Attempts) != 0 || c.eligible == nil {
		return
	}
	defer func() { c.eligible = nil }()
	if err != nil {
		return
	}
	remaining := pool.EligibleAccounts
	for _, a := range c.eligible {
		if blocked[a.AccountID] {
			remaining--
			if len(pool.FilteredTimeout) < MonitorProbeAccountLimit {
				pool.FilteredTimeout = append(pool.FilteredTimeout, a)
			}
		}
	}
	pool.TimeoutChecked = new(true)
	pool.AfterTimeout = &remaining
	pool.TimeoutExhausted = exhausted && remaining == 0 && pool.EligibleAccounts > 0
	c.publish()
}

func limitMonitorProbeAccounts(accounts []MonitorProbeAccount) []MonitorProbeAccount {
	return append([]MonitorProbeAccount{}, accounts[:min(len(accounts), MonitorProbeAccountLimit)]...)
}

func NewMonitorProbeAccount(account *Account, reason string) MonitorProbeAccount {
	return MonitorProbeAccount{AccountID: account.ID, AccountName: account.Name, Priority: account.Priority, Reason: reason}
}

func (c *ProbeTraceCollector) RecordAttempt(account *Account, groupID int64, start time.Time, statusCode int, outcome, errorType string, failover bool) {
	attempt := newMonitorProbeAttempt(account, groupID, start, statusCode, outcome, errorType, failover, c.attemptTimeout)
	c.mu.Lock()
	defer c.mu.Unlock()
	attempt.Seq = len(c.trace.Attempts) + 1
	if n := len(c.trace.Attempts); n > 0 {
		previous := &c.trace.Attempts[n-1]
		if previous.AccountID != account.ID && previous.Outcome != MonitorProbeOutcomeSuccess {
			previous.FailoverTriggered = true
		}
	}
	if len(c.trace.Attempts) == monitorProbeAttemptLimit {
		// Preserve the last attempt when unusually long chains hit the limit.
		attempt.Seq = c.trace.Attempts[monitorProbeAttemptLimit-1].Seq + 1
		c.trace.Attempts[monitorProbeAttemptLimit-1] = attempt
	} else {
		c.trace.Attempts = append(c.trace.Attempts, attempt)
	}
	c.publish()
}

// Build attempt messages from known fields. Forward errors and response bodies
// can contain arbitrary credentials, including tokens with unknown formats.
func newMonitorProbeAttempt(account *Account, groupID int64, start time.Time, statusCode int, outcome, errorType string, failover bool, attemptTimeout time.Duration) domain.MonitorProbeAttempt {
	attempt := domain.MonitorProbeAttempt{
		AccountID: account.ID, AccountName: account.Name, AccountType: account.Type, Priority: account.SchedulingPriorityForGroup(groupID),
		DurationMs: int(time.Since(start).Milliseconds()), StatusCode: statusCode, Outcome: outcome, FailoverTriggered: failover,
	}
	switch outcome {
	case MonitorProbeOutcomeSuccess:
	case MonitorProbeOutcomeTimeout:
		attempt.StatusCode = http.StatusGatewayTimeout
		attempt.ErrorType = "monitor_probe_timeout"
		if attemptTimeout <= 0 {
			attemptTimeout = channelMonitorProbeAttemptTimeout
		}
		attempt.ErrorMessage = fmt.Sprintf("The account exceeded the %d-second probe deadline.", attemptTimeout/time.Second)
	case MonitorProbeOutcomeUpstreamError:
		attempt.ErrorType = "upstream_http"
		attempt.ErrorMessage = "The upstream request failed."
		if errorType == "upstream_transport" {
			attempt.ErrorType = errorType
			attempt.ErrorMessage = "The upstream connection failed."
		}
	default:
		attempt.Outcome = MonitorProbeOutcomeLocalError
		attempt.ErrorType = "local_error"
		attempt.ErrorMessage = "The gateway could not complete this attempt."
		if errorType == "client_canceled" {
			attempt.ErrorType = errorType
			attempt.ErrorMessage = "The client canceled the gateway request."
		}
	}
	return attempt
}

// Checkpoint the pool and completed attempts so a reverse proxy that ends the
// response early can still be diagnosed with the trace collected up to then.
func (c *ProbeTraceCollector) publish() {
	c.store.put(c.probeID, c.trace)
}

type ProbeTraceStore struct {
	cache  ProbeTraceCache
	memory sync.Map // probe ID -> *probeTraceCacheEntry
}

type ProbeTraceCache interface {
	SetProbeTrace(ctx context.Context, probeID string, data []byte, ttl time.Duration) error
	GetProbeTrace(ctx context.Context, probeID string) ([]byte, error)
}

type probeTraceCacheEntry struct {
	data      []byte
	expiresAt time.Time
}

func NewProbeTraceStore(cache ProbeTraceCache) *ProbeTraceStore {
	return &ProbeTraceStore{cache: cache}
}

func (s *ProbeTraceStore) put(probeID string, trace probeTrace) {
	data, err := json.Marshal(trace)
	if err != nil {
		return
	}
	if s.cache != nil {
		ctx, cancel := context.WithTimeout(context.Background(), monitorProbeTraceIOBudget)
		err = s.cache.SetProbeTrace(ctx, probeID, data, monitorProbeTraceTTL)
		cancel()
		if err == nil {
			s.memory.Delete(probeID)
			return
		}
	}
	entry := &probeTraceCacheEntry{data: data, expiresAt: time.Now().Add(monitorProbeTraceTTL)}
	s.memory.Store(probeID, entry)
	time.AfterFunc(monitorProbeTraceTTL, func() { s.memory.CompareAndDelete(probeID, entry) })
}

func (s *ProbeTraceStore) get(probeID string) *probeTrace {
	if s == nil {
		return nil
	}
	var data []byte
	if value, ok := s.memory.Load(probeID); ok {
		entry, ok := value.(*probeTraceCacheEntry)
		if ok && time.Now().Before(entry.expiresAt) {
			data = entry.data
		}
	}
	if data == nil && s.cache != nil {
		ctx, cancel := context.WithTimeout(context.Background(), monitorProbeTraceIOBudget)
		defer cancel()
		data, _ = s.cache.GetProbeTrace(ctx, probeID)
	}
	var trace probeTrace
	if json.Unmarshal(data, &trace) != nil {
		return nil
	}
	return &trace
}

// BuildProbeDiagnostic combines what the checker saw with optional gateway evidence.
func BuildProbeDiagnostic(probeID, status, checkerCause string, latencyMs, httpStatus int, trace *probeTrace, attemptTimeout, degradedThreshold time.Duration) *domain.MonitorProbeDiagnostic {
	d := &domain.MonitorProbeDiagnostic{
		Version: 1, ProbeID: probeID, DegradedThresholdMs: int(degradedThreshold.Milliseconds()),
		AttemptTimeoutMs: int(attemptTimeout.Milliseconds()),
		TotalLatencyMs:   latencyMs, FinalHTTPStatus: httpStatus,
		Attempts: []domain.MonitorProbeAttempt{}, ExternalEndpoint: trace == nil,
	}
	if trace != nil {
		d.GroupID = trace.GroupID
		d.PoolSnapshot = trace.PoolSnapshot
		d.Attempts = append(d.Attempts, trace.Attempts...)
		if d.FinalHTTPStatus == 0 {
			d.FinalHTTPStatus = trace.FinalHTTPStatus
		}
	}
	d.CauseCode, d.CauseSummary = classifyProbeDiagnostic(status, checkerCause, d)
	return d
}

func classifyProbeDiagnostic(status, checkerCause string, d *domain.MonitorProbeDiagnostic) (string, string) {
	switch status {
	case MonitorStatusOperational:
		return "operational", "The probe completed within the latency threshold."
	case MonitorStatusDegraded:
		if slices.ContainsFunc(d.Attempts, func(a domain.MonitorProbeAttempt) bool {
			return a.FailoverTriggered || a.Outcome == MonitorProbeOutcomeTimeout
		}) {
			return "degraded_by_failover", "The probe recovered after retries or failover and exceeded the latency threshold."
		}
		return "degraded_by_slow_upstream", "The probe response exceeded the latency threshold."
	}
	switch checkerCause {
	case "error_empty_response":
		return checkerCause, "The response contained no usable text."
	case "error_challenge_mismatch":
		return checkerCause, "The response did not match the probe challenge."
	}
	if pool := d.PoolSnapshot; pool != nil && pool.TimeoutExhausted && len(d.Attempts) == 0 && d.FinalHTTPStatus == http.StatusServiceUnavailable {
		return "error_timeout_isolation", "Group timeout isolation removed all candidates before forwarding."
	}
	if pool := d.PoolSnapshot; pool != nil && pool.EligibleAccounts == 0 && len(d.Attempts) == 0 {
		if pool.ModelSupportedAccounts == 0 && len(pool.FilteredModelUnsupported) > 0 {
			return "error_model_coverage_gap", "Available accounts do not support the probe model."
		}
		return "error_no_schedulable_accounts", "No account was available to serve the probe."
	}
	if probeCandidatesExhausted(d) {
		return "error_all_candidates_failed", "All available accounts failed or exceeded the attempt deadline."
	}
	if checkerCause == "error_probe_network" {
		return checkerCause, "The checker could not complete the request to the endpoint."
	}
	return "error_upstream_non_2xx", "The endpoint returned a non-success HTTP status."
}

func probeCandidatesExhausted(d *domain.MonitorProbeDiagnostic) bool {
	if d.PoolSnapshot == nil {
		return false
	}
	count := d.PoolSnapshot.EligibleAccounts
	if d.PoolSnapshot.AfterTimeout != nil {
		count = *d.PoolSnapshot.AfterTimeout
	}
	if count == 0 {
		return false
	}
	failed := make(map[int64]struct{})
	for _, attempt := range d.Attempts {
		if attempt.Outcome == MonitorProbeOutcomeSuccess {
			return false
		}
		if attempt.Outcome == MonitorProbeOutcomeTimeout || attempt.Outcome == MonitorProbeOutcomeUpstreamError {
			failed[attempt.AccountID] = struct{}{}
		}
	}
	return len(failed) >= count
}
