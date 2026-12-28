package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const cipherAttemptKey = "openai_cipher_attempt"

var errCipherRetry = errors.New("replace failed Responses attempt")

// One owner, the forwarding loop. No response reader or worker retains history.
type cipherAttempt struct {
	policy                                     *CipherRecoverySettings
	original, wire                             []byte
	plan                                       cipherPlan
	window                                     uint64
	account, user, key, group                  int64
	target                                     CipherRecoveryTarget
	deadline                                   time.Time
	url, scope, fingerprint                    string
	eligible, seen, retried, completed, failed bool
	deliveryFailed, hasCipher, idConflict      bool
	responseID                                 string
	firstFailure                               []byte
	firstResponse                              *http.Response
	firstStream                                bool
	pendingSuppression, failureDelivered       bool
}

func currentCipher(c *gin.Context) *cipherAttempt {
	if c == nil {
		return nil
	}
	value, _ := c.Get(cipherAttemptKey)
	a, _ := value.(*cipherAttempt)
	return a
}
func (a *cipherAttempt) protects() bool { return a != nil && a.policy.level() >= cipherProtect }
func (a *cipherAttempt) owns() bool     { return a.protects() && (a.seen || a.retried) }
func (a *cipherAttempt) staging() bool {
	return a.protects() && a.policy.level() >= cipherRestore && a.eligible && a.hasCipher
}
func (s *OpenAIGatewayService) cipherPolicy(ctx context.Context, c *gin.Context) *CipherRecoverySettings {
	if c == nil || s == nil || s.settingService == nil {
		return nil
	}
	key := getAPIKeyFromContext(c)
	if key == nil {
		return nil
	}
	p := s.settingService.GetOpenAICollaborationSettingsCached(ctx).CipherRecovery
	if !p.allows(key) {
		return nil
	}
	return p
}

// ProtectOpenAIHistory is checked before deriving a cross-mode attempt body.
func (s *OpenAIGatewayService) ProtectOpenAIHistory(ctx context.Context, c *gin.Context) bool {
	return s.cipherPolicy(ctx, c).level() >= cipherProtect
}

func (s *OpenAIGatewayService) beginCipher(ctx context.Context, c *gin.Context, account *Account, body []byte) *cipherAttempt {
	if c == nil {
		return nil
	}
	// Permissions are scoped to the current route. The send budget belongs
	// to the logical request and is held separately on the Gin context.
	c.Set(cipherAttemptKey, (*cipherAttempt)(nil))
	p := s.cipherPolicy(ctx, c)
	if p == nil || account == nil || !account.IsOpenAI() {
		return nil
	}
	key := getAPIKeyFromContext(c)
	a := &cipherAttempt{window: s.settingService.cipherRecovery.currentWindow(), policy: p, original: body, account: account.ID, key: key.ID, user: key.UserID, group: *key.GroupID}
	c.Set(cipherAttemptKey, a)
	return a
}

func cipherTarget(account *Account, body []byte) CipherRecoveryTarget {
	store := gjson.GetBytes(body, "store")
	state := store.Raw
	if !store.Exists() {
		state = "unset"
	}
	return CipherRecoveryTarget{Route: cipherRoute(account), AccountID: account.ID, Model: gjson.GetBytes(body, "model").Str, Store: state}
}

func (a *cipherAttempt) keepSummary(ctx context.Context, settings *SettingService, account *Account, body []byte) bool {
	if a == nil || a.policy.level() < cipherSingle || account.IsOpenAIPassthroughEnabled() {
		return false
	}
	target := cipherTarget(account, body)
	if !slices.Contains(a.policy.Targets, target) || settings.cipherRecovery.targetRejected(target) {
		return false
	}
	for _, item := range gjson.GetBytes(body, "input").Array() {
		if item.Get("type").Str == "reasoning" && !item.Get("encrypted_content").Exists() && item.Get("summary").IsArray() {
			readCtx, cancel := context.WithTimeout(ctx, openAICollaborationDBTimeout)
			defer cancel()
			return settings.matchesCipherRoute(readCtx, a.group, target, a.policy)
		}
	}
	return false
}

func cipherUnsafeState(r gjson.Result) bool {
	for _, name := range []string{"conversation", "previous_response_id", "incomplete_details", "web_search_options"} {
		if v := r.Get(name); v.Exists() && v.Type != gjson.Null {
			return true
		}
	}
	if v := r.Get("background"); v.Exists() && v.Type != gjson.False && v.Type != gjson.Null {
		return true
	}
	if v := r.Get("tool_choice"); v.Exists() && v.Type != gjson.Null {
		if v.IsObject() {
			if t := v.Get("type").Str; (t != "function" && t != "custom") || !collaborationOnlyFields(v, "type name namespace") {
				return true
			}
		} else if v.Str != "none" && v.Str != "auto" && v.Str != "required" {
			return true
		}
	}
	return r.Get("tools").Exists() && collaborationHasUnsafeReplayInput([]byte(r.Raw), true)
}

func (a *cipherAttempt) prepare(ctx context.Context, c *gin.Context, account *Account, req *http.Request, deadline time.Time) {
	if a == nil || a.retried || a.seen {
		return
	}
	a.deadline = deadline
	v := responsesJSONView(req)
	kind := openAIWSExecutionTurnMetadata(c, a.original).RequestKind
	a.eligible = (kind == "" || kind == openAIWSRequestKindTurn) && v != nil && v.route == "native" && a.account == account.ID && account.IsOpenAIApiKey() && !account.IsOpenAIPassthroughEnabled() &&
		c.Request != nil && c.Request.Method == http.MethodPost && c.Request.URL.Path == "/v1/responses" && strings.HasSuffix(req.URL.Path, "/responses") &&
		!isOpenAIResponsesLiteHeader(c.GetHeader(responsesLiteHeader)) && !IsModelPlazaMonitorProbe(ctx) && !IsChannelMonitorProbe(ctx) && currentTimeoutAttempt(ctx) == nil &&
		collaborationPriorUpstreamAttempts(c) == 0 && !isExplicitOpenAICompactRequest(c, v.data) &&
		!timeoutUnsafeBody(a.original) && !timeoutUnsafeBody(v.data) && !cipherUnsafeState(gjson.ParseBytes(a.original)) && !cipherUnsafeState(gjson.ParseBytes(v.data))
	if !a.eligible {
		return
	}
	a.wire = v.data
	a.hasCipher = bytes.Contains(v.data, []byte(`"encrypted_content"`))
	a.target = cipherTarget(account, v.data)
	a.url = req.URL.String()
}

func (a *cipherAttempt) canSend(ctx context.Context, c *gin.Context, account *Account, settings *SettingService) bool {
	if !a.eligible || a.retried || a.account != account.ID || collaborationPriorUpstreamAttempts(c) != 1 || IsResponseCommitted(c) || c.Writer.Written() {
		return false
	}
	key := getAPIKeyFromContext(c)
	if !a.policy.allows(key) || key.ID != a.key || key.UserID != a.user || *key.GroupID != a.group {
		return false
	}
	readCtx, cancel := context.WithTimeout(ctx, openAICollaborationDBTimeout)
	defer cancel()
	settingsNow, err := settings.GetOpenAICollaborationSettings(readCtx)
	p := settingsNow.CipherRecovery
	if err != nil || !p.allows(key) || p.level() < a.policy.level() || a.plan.empty > 0 && !p.AllowEmptySummary {
		return false
	}
	if a.plan.reason != "restore" && (settings.cipherRecovery.targetRejected(a.target) || !slices.Contains(a.policy.Targets, a.target) || !settings.matchesCipherRoute(readCtx, a.group, a.target, p) || p.Channels[a.group] != a.policy.Channels[a.group]) {
		return false
	}
	if !a.deadline.IsZero() && !time.Now().Before(a.deadline) {
		return false
	}
	return ctx.Err() == nil && c.Request.Context().Err() == nil && !c.Writer.Written() && !IsResponseCommitted(c)
}

func (a *cipherAttempt) beforeSend(ctx context.Context, c *gin.Context, account *Account, settings *SettingService, req *http.Request) error {
	if a == nil || len(a.plan.body) == 0 {
		return nil
	}
	v := responsesJSONView(req)
	if v == nil || v.route != "native" || req.URL.String() != a.url || !bytes.Equal(v.data, a.plan.body) || cipherTarget(account, v.data) != a.target || !a.canSend(ctx, c, account, settings) {
		return errors.New("encrypted content recovery stopped before sending")
	}
	a.retried = true
	a.failed = false
	a.responseID, a.idConflict = "", false
	r := &settings.cipherRecovery
	r.mu.Lock()
	if r.window == a.window {
		r.stats.Retries++
		r.stats.EmptySummary += uint64(a.plan.empty)
	}
	r.mu.Unlock()
	return nil
}

func (a *cipherAttempt) finish(settings *SettingService, success bool) {
	if a == nil {
		return
	}
	a.firstFailure, a.firstResponse = nil, nil
	a.original = nil
	a.wire = nil
	a.plan.body = nil
	if !a.retried || !success || !a.completed || a.failed || a.idConflict || a.deliveryFailed {
		return
	}
	r := &settings.cipherRecovery
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.window != a.window {
		return
	}
	r.stats.Delivered++
	if a.plan.reason == "restore" {
		r.stats.Restored++
	}
}

func cipherError(root gjson.Result) gjson.Result {
	if root.Get("response.error").Exists() {
		return root.Get("response.error")
	}
	return root.Get("error")
}

func validCipherFailure(status int, payload []byte, stream bool) bool {
	root := gjson.ParseBytes(payload)
	e := cipherError(root)
	if e.Get("code").Str != "invalid_encrypted_content" || !gjson.ValidBytes(payload) || !cipherUnique(root, 0) ||
		!collaborationOnlyFields(e, "code type message param path item_id") || !isOpenAICollaborationEncryptedContentError(status, payload) {
		return false
	}
	if msg := e.Get("message"); msg.Exists() && msg.Type != gjson.String {
		return false
	}
	if t := e.Get("type"); t.Exists() && t.Str != "invalid_request_error" {
		return false
	}
	if hit, _, _ := detectOpenAICyberPolicy(payload); hit {
		return false
	}
	lower := strings.ToLower(e.Get("message").String())
	for _, conflict := range []string{"context length", "context_length", "context window", "policy", "quota", "rate_limit", "authentication", "unauthorized", "forbidden", "safety"} {
		if strings.Contains(lower, conflict) {
			return false
		}
	}
	if status == http.StatusBadRequest {
		return !stream && collaborationOnlyFields(root, "error status") && (!root.Get("status").Exists() || root.Get("status").Raw == "400")
	}
	if status != http.StatusOK {
		return false
	}
	response := root.Get("response")
	if !response.Exists() {
		response = root
	}
	if cipherUnsafeState(response) {
		return false
	}
	if root.Get("type").Str == "response.failed" {
		return collaborationOnlyFields(root, "type sequence_number response_id response status") &&
			(!root.Get("status").Exists() || root.Get("status").Raw == "400") &&
			(!root.Get("response_id").Exists() || root.Get("response_id").Str == root.Get("response.id").Str) &&
			root.Get("response.id").Str != "" && root.Get("response.status").Str == "failed" && blankStreamResponseKnown(root.Get("response")) &&
			(stream || !collaborationPayloadHasOutput(payload))
	}
	return !stream && root.Get("status").Str == "failed" && root.Get("id").Str != "" && blankStreamResponseKnown(root) && !collaborationPayloadHasOutput(payload)
}

// decideCipher runs before a failure is committed or account side effects are applied.
func (s *OpenAIGatewayService) decideCipher(ctx context.Context, c *gin.Context, account *Account, resp *http.Response, payload []byte, stream bool, block string) bool {
	a := currentCipher(c)
	if a == nil || resp == nil {
		return false
	}
	root := gjson.ParseBytes(payload)
	e := cipherError(root)
	if e.Get("code").Str != "invalid_encrypted_content" {
		if a.retried && block == "" && a.plan.reason != "restore" &&
			(resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusOK && (root.Get("response.status").Str == "failed" || root.Get("status").Str == "failed")) &&
			cipherSchemaRejected(a, e) && gjson.ValidBytes(payload) && cipherUnique(root, 0) {
			s.settingService.cipherRecovery.rejectTarget(a.window, a.target)
			slog.Warn("OpenAI reasoning recovery disabled after schema rejection", "account_id", account.ID, "store", a.target.Store)
		}
		return false
	}
	r := &s.settingService.cipherRecovery
	valid := validCipherFailure(resp.StatusCode, payload, stream)
	if a.retried {
		a.failed = true
		a.pendingSuppression = false
		if valid && block == "" && a.scope != "" {
			next, ok := cipherLocation(e, gjson.GetBytes(a.plan.body, "input").Array())
			a.pendingSuppression = ok && next == a.plan.location
		}
		return false
	}
	if a.seen || resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusBadRequest {
		return false
	}
	a.seen = true
	a.failed = a.protects()
	reason := block
	defer func() { r.decision(a.window, reason, a.firstResponse != nil) }()
	if block == "legacy" {
		return false
	}
	if !valid {
		reason = "ambiguous"
		return false
	}
	if !a.eligible {
		reason = "unsupported"
		if collaborationPriorUpstreamAttempts(c) > 1 {
			reason = "policy_or_budget"
		}
		if timeoutUnsafeBody(a.original) || cipherUnsafeState(gjson.ParseBytes(a.original)) {
			reason = "unsafe_input"
		}
		return false
	}
	if block != "" {
		return false
	}
	if a.policy.level() == cipherProtect {
		reason = "protect"
		return false
	}
	if !a.hasCipher {
		reason = "no_candidate"
		return false
	}
	plan := planCipherRecovery(a.policy, a.original, a.wire, e)
	reason = plan.reason
	if len(plan.body) == 0 || bytes.Equal(plan.body, a.wire) {
		return false
	}
	if _, ok := a.policy.Channels[a.group]; plan.reason != "restore" && (!ok || a.target.Route == "" || !slices.Contains(a.policy.Targets, a.target)) {
		reason = "target"
		return false
	}
	if plan.reason != "restore" && r.targetRejected(a.target) {
		reason = "schema_rejected"
		return false
	}
	session, branch := explicitOpenAIHeaderSessionID(c), resolveOpenAIWSClientThreadID(c, a.original)
	if session != "" && branch != "" {
		policy, _ := json.Marshal(a.policy)
		a.scope = collaborationHash(fmt.Sprintf("responses:v2:%d:%d:%d:%q:%q:%d:%q:%q", a.user, a.key, a.group, session, branch, account.ID, a.url, policy))
		a.fingerprint = collaborationHash(string(a.wire)) + collaborationHash(string(plan.body))
		if r.suppressed(a.scope, a.fingerprint) {
			reason = "suppressed"
			return false
		}
	}
	a.plan = plan
	if !a.canSend(ctx, c, account, s.settingService) {
		a.plan = cipherPlan{}
		reason = "policy_or_budget"
		return false
	}
	if len(payload) > openAIBlankStreamMaxBytes {
		reason = "size_limit"
		a.plan = cipherPlan{}
		return false
	}
	a.firstFailure = bytes.Clone(payload)
	a.firstResponse = resp
	a.firstStream = stream
	_ = resp.Body.Close()
	return true
}

func (s *OpenAIGatewayService) recordCipherRetry(ctx context.Context, c *gin.Context, account *Account, a *cipherAttempt) {
	resp, payload, stream := a.firstResponse, a.firstFailure, a.firstStream
	a.firstResponse, a.firstFailure = nil, nil
	plan, reason := a.plan, a.plan.reason
	accounting, _ := s.recordCollaborationFailedAttemptUsage(ctx, c, account, a.wire, resp, payload)
	detail, _ := json.Marshal(map[string]any{"selection": reason, "candidates": plan.count, "selected": plan.selected, "empty": plan.empty, "accounting": accounting, "stream": stream})
	appendOpsUpstreamError(c, OpsUpstreamErrorEvent{Platform: account.Platform, AccountID: account.ID, UpstreamStatusCode: resp.StatusCode, UpstreamRequestID: resp.Header.Get("x-request-id"), Kind: "cipher_recovery", Message: string(detail)})
}

func (a *cipherAttempt) noteID(id gjson.Result) {
	if a == nil || !id.Exists() {
		return
	}
	if id.Type != gjson.String || strings.TrimSpace(id.Str) == "" || a.responseID != "" && id.Str != a.responseID {
		a.idConflict = true
		return
	}
	a.responseID = id.Str
}

func (a *cipherAttempt) observeCompletion(response gjson.Result) {
	if !a.protects() {
		return
	}
	a.noteID(response.Get("id"))
	a.noteID(response.Get("response_id"))
	if response.Get("status").Str == "failed" || response.Get("error").IsObject() {
		a.failed = true
		return
	}
	a.completed = response.Get("status").Str == "completed" && response.Get("id").Str != "" && !a.idConflict && response.Get("output").IsArray() &&
		openAIResponsesOutputHasVisibleProduct(response.Get("output"))
}

func (a *cipherAttempt) allowBinding(ctx context.Context, c *gin.Context, id string) bool {
	if !a.protects() {
		return true
	}
	return !a.failed && !a.deliveryFailed && !a.idConflict && (!a.retried || a.completed && a.responseID == id) &&
		ctx.Err() == nil && c.Request.Context().Err() == nil && len(c.Errors) == 0
}

func (a *cipherAttempt) confirmSuppression(ctx context.Context, c *gin.Context, settings *SettingService) {
	if a == nil || !a.pendingSuppression || !a.failureDelivered || a.deliveryFailed || ctx.Err() != nil || c.Request.Context().Err() != nil || len(c.Errors) > 0 || !c.Writer.Written() {
		return
	}
	settings.cipherRecovery.remember(a.scope, a.fingerprint)
}

func cipherSchemaRejected(a *cipherAttempt, e gjson.Result) bool {
	switch e.Get("code").Str {
	case "missing_required_parameter", "invalid_value", "invalid_parameter", "unsupported_parameter", "unknown_parameter", "invalid_type":
	default:
		return false
	}
	param := strings.TrimSuffix(e.Get("param").Str, ".summary")
	if param == "" {
		return false
	}
	obj, _ := json.Marshal(map[string]string{"param": param})
	items := gjson.GetBytes(a.wire, "input").Array()
	index, ok := cipherLocation(gjson.ParseBytes(obj), items)
	return ok && index >= 0 && items[index].Get("encrypted_content").Exists() && !gjson.GetBytes(a.plan.body, "input").Array()[index].Get("encrypted_content").Exists()
}
