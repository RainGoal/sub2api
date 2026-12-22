package service

import (
	"context"
	"expvar"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/gin-gonic/gin"
)

// Shared across groups in this process. Never wait behind another retry.
var largeReplayBusy atomic.Bool
var largeReplayStats = expvar.NewMap("gateway_large_request_replay")

// ResponsesTimeoutReplay belongs to one serial handler loop, independent of
// timeout policy lookups. A missing/disabled policy on B cannot erase the guard.
type ResponsesTimeoutReplay struct {
	original []byte
	request  *timeoutRequest
	source   TimeoutEvent
	target   replayWireInfo
	release  func()
}

func NewResponsesTimeoutReplay(original []byte) *ResponsesTimeoutReplay {
	return &ResponsesTimeoutReplay{original: original}
}

func (r *ResponsesTimeoutReplay) Active() bool {
	return r != nil && r.release != nil
}

func (r *ResponsesTimeoutReplay) Close() {
	if r.Active() {
		r.release()
		r.release = nil
		largeReplayBusy.Store(false)
	}
	r.original = nil
}

func (r *ResponsesTimeoutReplay) block(reason string) error {
	recordReplayDecision(r.source, TimeoutReplayEnabled, r.target, "blocked", reason)
	return groupTimeoutError(false)
}

// Persist the switch after the first-output wait, before recording a timeout
// or success for B. The store can take seconds and must not spend B's budget.
func (a *timeoutAttempt) flushReplaySwitch() {
	if e := a.replaySwitch; e != nil {
		a.replaySwitch = nil
		a.record(*e)
	}
}

func (r *ResponsesTimeoutReplay) bind(a *timeoutAttempt, c *gin.Context, account *Account, body []byte, canSwitch bool) error {
	if r == nil {
		return nil
	}
	if r.Active() && (a == nil || a.request != r.request || !r.matches(a.policy)) {
		return r.block("policy_changed")
	}
	if a == nil || !account.IsOpenAI() || c.Request == nil || c.Request.Method != http.MethodPost ||
		c.Request.URL.Path != "/v1/responses" || GetOpenAIClientTransport(c) != OpenAIClientTransportHTTP ||
		isOpenAIResponsesCompactPath(c) || IsModelPlazaMonitorProbe(a.client) {
		if r.Active() {
			return r.block("route_changed")
		}
		return nil
	}
	a.replay, a.input, a.canSwitch = r, body, canSwitch
	return nil
}

func (r *ResponsesTimeoutReplay) matches(p TimeoutPolicy) bool {
	return p.Enabled && p.LargeRequestReplayMode == TimeoutReplayEnabled && p.GroupID == r.source.GroupID && p.Revision == r.source.Revision
}

func (a *timeoutAttempt) scanReplay(w timeoutWire) string {
	if w.reason != "" {
		return w.reason
	}
	if len(w.json) == 0 {
		return "body_unavailable"
	}
	if !httputil.HasRequestBodyMemoryBudget(a.client) {
		return "resource_budget"
	}
	ctx, release := httputil.WithRequestBodyMemoryScope(a.client)
	defer release()
	// Only charge scanner scratch space. The inputs are already owned by
	// the handler/attempt. Scans are serial and share this allowance.
	if httputil.ReserveRequestBodyMemory(ctx, 1<<20) != nil {
		return "resource_budget"
	}
	var last []byte
	for _, body := range [][]byte{a.replay.original, a.input, w.json} {
		if len(body) != 0 && len(last) == len(body) && &last[0] == &body[0] {
			continue
		}
		if a.client.Err() != nil {
			return "canceled"
		}
		if reason := timeoutReplayRisk(body); reason != "" {
			return reason
		}
		last = body
	}
	return ""
}

// Run only after A timed out and its transport was canceled. Do not hold
// timeoutRequest.mu during a scan, reservation or policy lookup.
func (a *timeoutAttempt) evaluateReplay(e TimeoutEvent, w timeoutWire, outputSafe bool) string {
	if w.reason != "" {
		return w.reason
	}
	if a.policy.LargeRequestReplayMode != TimeoutReplayEnabled && a.policy.LargeRequestReplayMode != TimeoutReplayObserve {
		return "legacy"
	}
	if !outputSafe {
		return "output_uncertain"
	}
	if !a.canSwitch || (e.AttemptID > 1 && !a.replay.Active()) {
		return "switch_limit"
	}
	if reason := a.scanReplay(w); reason != "" {
		return reason
	}
	if a.policy.LargeRequestReplayMode == TimeoutReplayObserve {
		return "size_only"
	}
	r := a.replay
	if !r.Active() {
		if !largeReplayBusy.CompareAndSwap(false, true) {
			return "resource_budget"
		}
		// Allow for rebuilding the next attempt, in addition to any actual
		// rewrite reservations made by the existing transformation helpers.
		ctx, release := httputil.WithRequestBodyMemoryScope(a.client)
		if httputil.ReserveRequestBodyMemory(ctx, 2*int64(max(len(r.original), max(len(a.input), w.size)))) != nil {
			release()
			largeReplayBusy.Store(false)
			return "resource_budget"
		}
		r.release, r.request = release, a.request
	}
	r.source = e
	r.target = replayWireInfo{size: -1, route: "unknown"}
	return "eligible"
}

// Revalidate even a B that now fits below the old limit. Keep this before
// start(), which consumes a switch and emits its event.
func (a *timeoutAttempt) checkReplayDispatch(ctx context.Context, w timeoutWire) error {
	r := a.replay
	if !r.Active() {
		return nil
	}
	r.target = w.replayWireInfo
	if a.event.AttemptID != 0 || a.request != r.request || a.event.AccountID == r.source.AccountID || iqRequestGroupID(ctx) != r.source.GroupID {
		return r.block("route_changed")
	}
	a.request.mu.Lock()
	allowed := a.request.hasSwitchBudget(a.policy)
	a.request.mu.Unlock()
	if !allowed {
		return r.block("switch_budget")
	}
	if reason := a.scanReplay(w); reason != "" {
		return r.block(reason)
	}
	p, err := a.service.Policy(a.client, r.source.GroupID)
	if err != nil || !r.matches(p) || p.MaxSwitches != a.policy.MaxSwitches {
		return r.block("policy_changed")
	}
	if err := checkTimeoutDispatch(a.client, a.service, r.source.GroupID, a.event.AccountID); err != nil {
		return r.block("account_blocked")
	}
	return nil
}

func recordReplayDecision(e TimeoutEvent, mode string, w replayWireInfo, outcome, reason string) {
	// Only constant, bounded labels. Never expose request IDs as metric keys
	// or log any body fields, tool arguments, credentials or session metadata.
	largeReplayStats.Add(mode+"."+e.Phase+"."+outcome+"."+reason, 1)
	slog.Info("gateway.large_request_replay", "request_id", e.RequestID, "group_id", e.GroupID,
		"account_id", e.AccountID, "next_account_id", e.NextAccountID, "attempt", e.AttemptID, "phase", e.Phase, "revision", e.Revision,
		"mode", mode, "route", w.route, "json_bytes", w.size, "outcome", outcome, "reason", reason)
}

func (r *timeoutRequest) hasSwitchBudget(p TimeoutPolicy) bool {
	return r.switches < p.MaxSwitches && (r.deadline.IsZero() || time.Now().Before(r.deadline))
}
