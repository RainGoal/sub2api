package service

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const timeoutRequestKey = "gateway_group_first_output"

type timeoutAttemptKey struct{}

// One logical HTTP request or WS turn. Survives account switches, but a
// completed turn must never lend its ID or its deadline to a subsequent one.
type timeoutRequest struct {
	mu                sync.Mutex
	id                string
	groupID           int64
	deadline          time.Time
	attempts          int64
	switches          int
	pending, switched *TimeoutEvent
}

type timeoutAttempt struct {
	service      *TimeoutService
	request      *timeoutRequest
	client       context.Context
	policy       TimeoutPolicy
	event        TimeoutEvent
	deadline     time.Time
	unsafe       bool
	frames       [][]byte
	outputSeen   bool
	laterTurn    bool
	replay       *ResponsesTimeoutReplay
	input        []byte
	canSwitch    bool
	replaySwitch *TimeoutEvent
}

func currentTimeoutAttempt(ctx context.Context) *timeoutAttempt {
	if ctx == nil {
		return nil
	}
	a, _ := ctx.Value(timeoutAttemptKey{}).(*timeoutAttempt)
	return a
}

func beginTimeoutAttempt(ctx context.Context, c *gin.Context, svc *TimeoutService, account *Account, body []byte, newTurn bool) (context.Context, *timeoutAttempt) {
	if svc == nil || c == nil || account == nil || IsChannelMonitorProbe(ctx) || IsChannelMonitorProbeContext(c) {
		return ctx, nil
	}
	groupID := iqRequestGroupID(ctx)
	if groupID <= 0 {
		groupID = getOpenAIGroupIDFromContext(c)
	}
	if groupID <= 0 {
		return ctx, nil
	}
	ctx = context.WithValue(ctx, iqDispatchGroupKey{}, groupID)
	p, err := svc.Policy(ctx, groupID)
	if err != nil || !p.Enabled {
		return ctx, nil
	}
	value, _ := c.Get(timeoutRequestKey)
	r, _ := value.(*timeoutRequest)
	if r == nil || newTurn || r.groupID != groupID {
		id, _ := ctx.Value(ctxkey.RequestID).(string)
		if id == "" || newTurn {
			id = generateRequestID()
		}
		r = &timeoutRequest{id: id, groupID: groupID}
		c.Set(timeoutRequestKey, r)
	}
	model := gjson.GetBytes(body, "model").String()
	effort := gjson.GetBytes(body, "reasoning.effort").String()
	if effort == "" {
		effort = gjson.GetBytes(body, "reasoning_effort").String()
	}
	if effort == "" {
		effort = gjson.GetBytes(body, "output_config.effort").String()
	}
	if effort == "" {
		if v := extractOpenAIReasoningEffortFromBody(body, model); v != nil {
			effort = *v
		}
	}
	public, _ := ctx.Value(ctxkey.Model).(string)
	if original, ok := RequestedPublicModelFromContext(ctx); ok {
		public = original
	}
	if public == "" || newTurn {
		public = model
	}
	var endpoint OpenAIEndpointCapability
	if account.IsOpenAICompatible() {
		endpoint = OpenAIEndpointCapabilityChatCompletions
		if c.Request != nil && c.Request.URL != nil && strings.Contains(c.Request.URL.Path, "/responses") {
			endpoint = OpenAIEndpointCapabilityResponses
		}
	}
	a := &timeoutAttempt{service: svc, request: r, client: ctx, policy: p, unsafe: timeoutUnsafeBody(body), laterTurn: newTurn, event: TimeoutEvent{
		PublicModel: public, Endpoint: endpoint, GroupID: groupID, AccountID: account.ID, Revision: p.Revision, RequestID: r.id, Model: model, Effort: effort,
	}}
	return context.WithValue(ctx, timeoutAttemptKey{}, a), a
}

func timeoutUnsafeBody(body []byte) bool {
	if !gjson.ValidBytes(body) || collaborationHasUnsafeReplayInput(body, true) {
		return true
	}
	for _, path := range []string{"previous_response_id", "conversation", "background", "web_search_options"} {
		v := gjson.GetBytes(body, path)
		if v.Exists() && v.Type != gjson.Null && v.Type != gjson.False && v.String() != "" {
			return true
		}
	}
	return false
}

// Start at the wire boundary, after local slot acquisition and admission.
// Group isolation overrides deliberately don't affect timing or switching.
func (a *timeoutAttempt) start() error {
	if a == nil {
		return nil
	}
	if err := a.client.Err(); err != nil {
		return err
	}
	r := a.request
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	if r.deadline.IsZero() && a.policy.TotalSeconds > 0 {
		r.deadline = now.Add(time.Duration(a.policy.TotalSeconds) * time.Second)
	}
	if !r.deadline.IsZero() && !now.Before(r.deadline) {
		return groupTimeoutError(false)
	}
	if a.replay.Active() && (r.pending == nil || r.pending.AttemptID != a.replay.source.AttemptID) {
		return groupTimeoutError(false)
	}
	if r.pending != nil {
		if r.pending.AccountID == a.event.AccountID || r.switches >= a.policy.MaxSwitches {
			return groupTimeoutError(false)
		}
		e := *r.pending
		e.NextAccountID = a.event.AccountID
		e.Kind = "switch"
		r.switches++
		r.pending = nil
		r.switched = &e
		if a.replay.Active() {
			// Keep I/O out of the interval between final checks and send.
			a.replaySwitch = &e
		} else {
			a.record(e)
		}
	}
	r.attempts++
	a.event.AttemptID = r.attempts
	a.event.At = now
	if r.attempts > 1 {
		a.event.At = time.Now()
	}
	a.deadline = a.event.At.Add(a.policy.Limit(a.event.Effort))
	if !r.deadline.IsZero() && r.deadline.Before(a.deadline) {
		a.deadline = r.deadline
	}
	if !a.event.At.Before(a.deadline) {
		return groupTimeoutError(false)
	}
	return nil
}

func groupTimeoutError(retry bool) *UpstreamFailoverError {
	e := &UpstreamFailoverError{StatusCode: http.StatusGatewayTimeout, Reason: groupTimeoutReason,
		ResponseBody:           []byte(`{"error":{"type":"first_output_timeout","message":"Upstream produced no output before the deadline"}}`),
		RequestScopedTransient: true, SafeToFailoverAfterWrite: retry}
	if !retry {
		e.NextAccountAction = NextAccountStop
	}
	return e
}

func (a *timeoutAttempt) record(e TimeoutEvent) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(a.client), 2*time.Second)
	defer cancel()
	if err := a.service.Record(ctx, e); err != nil {
		slog.Warn("gateway timeout event failed", "kind", e.Kind, "group_id", e.GroupID, "account_id", e.AccountID, "error", err)
	}
}

func (a *timeoutAttempt) expired(phase string, canReplay bool) error {
	return a.expiredWire(phase, canReplay, timeoutWire{}, false)
}

func (a *timeoutAttempt) expiredWire(phase string, canReplay bool, w timeoutWire, outputSafe bool) error {
	if err := a.client.Err(); err != nil {
		return err
	}
	r := a.request
	r.mu.Lock()
	e := a.event
	e.ElapsedMS = time.Since(e.At).Milliseconds()
	e.Phase = phase
	e.Kind = "timeout"
	short := a.deadline.Before(e.At.Add(a.policy.Limit(e.Effort)))
	extended := a.replay != nil && (w.size > timeoutReplayReadLimit || w.reason == "fallback_too_large" || (w.reason == "body_unavailable" && a.unsafe) || a.replay.Active())
	reason := ""
	if extended {
		allowed := r.hasSwitchBudget(a.policy)
		r.mu.Unlock()
		a.flushReplaySwitch()
		switch {
		case short:
			reason = "total_budget"
		case !allowed:
			reason = "switch_limit"
		case canReplay && !a.laterTurn:
			reason = a.evaluateReplay(e, w, outputSafe)
		default:
			reason = "unsafe_replay"
		}
		r.mu.Lock()
	}
	defer r.mu.Unlock()
	if err := a.client.Err(); err != nil {
		return err
	}
	if extended && !r.deadline.IsZero() && !time.Now().Before(r.deadline) {
		reason = "total_budget"
	}
	unsafe := a.unsafe
	if extended {
		unsafe = reason != "eligible"
		recordReplayDecision(e, a.policy.LargeRequestReplayMode, w.replayWireInfo, "timeout", reason)
	}
	retry := canReplay && !unsafe && !a.laterTurn && r.hasSwitchBudget(a.policy)
	switch {
	case short:
		// A shortened last attempt cannot establish that this account timed out.
		e.Kind = "blocked"
		e.Reason = "total_budget"
	case unsafe || a.laterTurn || !canReplay:
		e.Reason = "unsafe_replay"
	case !retry:
		e.Reason = "switch_limit"
	default:
		r.pending = &e
	}
	a.record(e)
	return groupTimeoutError(retry && e.Kind == "timeout")
}

func (a *timeoutAttempt) success(ok bool, ms *int) {
	if a == nil || !ok || a.event.At.IsZero() || a.client.Err() != nil {
		return
	}
	r := a.request
	r.mu.Lock()
	defer r.mu.Unlock()
	e := a.event
	e.Kind = "success"
	e.ElapsedMS = time.Since(e.At).Milliseconds()
	if ms != nil {
		e.ElapsedMS = int64(*ms)
	}
	a.record(e)
	if r.switched != nil && r.switched.NextAccountID == e.AccountID {
		saved := *r.switched
		saved.Kind = "saved"
		saved.ElapsedMS = e.ElapsedMS
		a.record(saved)
		if a.replay.Active() {
			recordReplayDecision(saved, a.policy.LargeRequestReplayMode, a.replay.target, "saved", "success")
		}
		r.switched = nil
	}
}

func (a *timeoutAttempt) finishOpenAI(result *OpenAIForwardResult, err error) {
	if a != nil && result != nil && err == nil {
		a.success(result.SucceededForScheduling(), result.FirstTokenMs)
	}
}

// A timeout can switch within its effective group only. This also covers
// no-candidate fallback paths that no longer carry the original error.
func GroupTimeoutPending(c *gin.Context) bool {
	if c == nil {
		return false
	}
	v, _ := c.Get(timeoutRequestKey)
	r, _ := v.(*timeoutRequest)
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.pending != nil || r.switches > 0
}

func recordTimeoutNoCandidate(c *gin.Context, svc *TimeoutService) {
	if c == nil || c.Request == nil || c.Request.Context().Err() != nil {
		return
	}
	v, _ := c.Get(timeoutRequestKey)
	r, _ := v.(*timeoutRequest)
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.pending == nil {
		return
	}
	e := *r.pending
	e.Kind = "blocked"
	e.Reason = "no_candidates"
	a := timeoutAttempt{service: svc, client: c.Request.Context()}
	a.record(e)
}

func (s *GatewayService) TimeoutNoCandidate(c *gin.Context) {
	recordTimeoutNoCandidate(c, s.timeoutService)
}

func (s *OpenAIGatewayService) TimeoutNoCandidate(c *gin.Context) {
	recordTimeoutNoCandidate(c, s.timeoutService)
}
