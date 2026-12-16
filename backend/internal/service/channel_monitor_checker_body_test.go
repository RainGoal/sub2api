//go:build unit

package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/claude"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// swapMonitorHTTPClient 临时替换 monitorHTTPClient 为不带 SSRF 校验的普通 client，
// 让 httptest (127.0.0.1) 能连通。测试结束后恢复。
func swapMonitorHTTPClient(t *testing.T) {
	t.Helper()
	orig := monitorHTTPClient
	monitorHTTPClient = &http.Client{Timeout: 5 * time.Second}
	t.Cleanup(func() {
		monitorHTTPClient = orig
	})
}

// captureHandler 把每次收到的请求 body 和 headers 存起来，测试断言用。
type captureHandler struct {
	lastBody    map[string]any
	lastHeaders http.Header
	respondText string // 写到 Anthropic content[0].text 里（校验用）
	status      int
}

func (h *captureHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.lastHeaders = r.Header.Clone()
	defer func() { _ = r.Body.Close() }()
	var parsed map[string]any
	_ = json.NewDecoder(r.Body).Decode(&parsed)
	h.lastBody = parsed

	if h.status == 0 {
		h.status = 200
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(h.status)
	// 构造 Anthropic 格式的响应：content[0].text = h.respondText
	_ = json.NewEncoder(w).Encode(map[string]any{
		"content": []map[string]any{
			{"type": "text", "text": h.respondText},
		},
	})
}

func setupFakeAnthropic(t *testing.T, handler *captureHandler) string {
	t.Helper()
	swapMonitorHTTPClient(t)
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return srv.URL
}

type openAICaptureHandler struct {
	lastBody                  map[string]any
	lastHeaders               http.Header
	lastPath                  string
	status                    int
	rawResponse               string
	responsesLeadingReasoning bool
}

func (h *openAICaptureHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.lastHeaders = r.Header.Clone()
	h.lastPath = r.URL.Path
	defer func() { _ = r.Body.Close() }()
	var parsed map[string]any
	_ = json.NewDecoder(r.Body).Decode(&parsed)
	h.lastBody = parsed

	if h.status == 0 {
		h.status = http.StatusOK
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(h.status)
	if h.rawResponse != "" {
		_, _ = w.Write([]byte(h.rawResponse))
		return
	}

	answer := answerFromOpenAIRequest(parsed)
	if h.lastPath == providerOpenAIResponsesPath {
		output := []map[string]any{}
		if h.responsesLeadingReasoning {
			output = append(output, map[string]any{
				"type":    "reasoning",
				"summary": []any{},
			})
		}
		output = append(output, map[string]any{
			"type":   "message",
			"status": "completed",
			"role":   "assistant",
			"content": []map[string]any{
				{"type": "output_text", "text": answer},
			},
		})
		_ = json.NewEncoder(w).Encode(map[string]any{
			"output": output,
		})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"choices": []map[string]any{{"message": map[string]any{"content": answer}}},
	})
}

func setupFakeOpenAI(t *testing.T, handler *openAICaptureHandler) string {
	t.Helper()
	swapMonitorHTTPClient(t)
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestMonitorCheckerReadsCorrelatedTrace(t *testing.T) {
	store := NewProbeTraceStore(nil)
	swapMonitorHTTPClient(t)
	const key = "test-monitor-key"
	gateway := gin.New()
	gateway.POST(providerOpenAIPath, func(c *gin.Context) {
		if finish := BeginChannelMonitorProbe(c, key, store); finish != nil {
			defer finish()
		}
		ctx := c.Request.Context()
		if trace := ProbeTraceFromContext(ctx); trace != nil {
			attemptCtx, cancel := ChannelMonitorProbeAttemptContext(ctx)
			defer cancel()
			deadline, _ := attemptCtx.Deadline()
			if time.Until(deadline) > 8*time.Second || EffectiveMonitorProbeMaxAccountSwitches(ctx, 2) != 0 {
				c.Status(http.StatusInternalServerError)
				return
			}
			trace.SetPool(9, MonitorProbePoolSnapshot{EligibleAccounts: 1})
			trace.RecordAttempt(&Account{ID: 42, Name: "Test account"}, 9, time.Now(), http.StatusBadGateway, MonitorProbeOutcomeUpstreamError, "upstream_http", false)
		}
		c.JSON(http.StatusBadGateway, gin.H{"error": "test upstream unavailable"})
	})
	server := httptest.NewServer(gateway)
	t.Cleanup(server.Close)
	result := runCheckForModel(context.Background(), MonitorProviderOpenAI, server.URL, key, "gpt-test", &CheckOptions{
		traceStore: store,
		policy:     ChannelMonitorRuntime{ProbeAttemptTimeoutSeconds: 8, DegradedThresholdSeconds: 4}.probeCheckPolicy(),
	})
	require.NotNil(t, result.Diagnostic)
	require.Equal(t, "error_all_candidates_failed", result.Diagnostic.CauseCode)
	require.EqualValues(t, 9, result.Diagnostic.GroupID)
	require.False(t, result.Diagnostic.ExternalEndpoint)
	require.Len(t, result.Diagnostic.Attempts, 1)
	require.Equal(t, 8000, result.Diagnostic.AttemptTimeoutMs)
	require.Equal(t, 4000, result.Diagnostic.DegradedThresholdMs)
	require.EqualValues(t, 42, result.Diagnostic.Attempts[0].AccountID)
}

func answerFromOpenAIRequest(body map[string]any) string {
	prompt, _ := body["input"].(string)
	if prompt == "" {
		if messages, ok := body["messages"].([]any); ok && len(messages) > 0 {
			if msg, ok := messages[0].(map[string]any); ok {
				prompt, _ = msg["content"].(string)
			}
		}
	}
	return answerFromChallengePrompt(prompt)
}

var challengeQuestionRegex = regexp.MustCompile(`Q: (\d+) ([+-]) (\d+) = \?\nA:$`)

func answerFromChallengePrompt(prompt string) string {
	m := challengeQuestionRegex.FindStringSubmatch(prompt)
	if len(m) != 4 {
		return "0"
	}
	left, _ := strconv.Atoi(m[1])
	right, _ := strconv.Atoi(m[3])
	if m[2] == "+" {
		return strconv.Itoa(left + right)
	}
	return strconv.Itoa(left - right)
}

func TestRunCheckForModel_OffMode_PreservesDefaultBody(t *testing.T) {
	h := &captureHandler{respondText: "Hello! How can I help you today?"}
	endpoint := setupFakeAnthropic(t, h)

	// 跑一次 off 模式（opts=nil），确认默认 body 行为未变
	res := runCheckForModel(context.Background(), MonitorProviderAnthropic, endpoint, "sk-fake", "claude-x", nil)
	if res.Status != MonitorStatusOperational {
		t.Fatalf("Anthropic monitor should accept non-empty account-test response, got status=%s message=%q", res.Status, res.Message)
	}

	if h.lastBody["model"] != "claude-x" {
		t.Errorf("default body should contain model=claude-x, got %v", h.lastBody["model"])
	}
	if _, ok := h.lastBody["messages"]; !ok {
		t.Error("default body should contain messages")
	}
	messages, _ := h.lastBody["messages"].([]any)
	message, _ := messages[0].(map[string]any)
	content, _ := message["content"].([]any)
	textBlock, _ := content[0].(map[string]any)
	if textBlock["text"] != "hi" {
		t.Errorf("Anthropic monitor should reuse account-test prompt, got %v", textBlock["text"])
	}
	if h.lastBody["stream"] != true {
		t.Errorf("Anthropic monitor should use Claude Code streaming, got %v", h.lastBody["stream"])
	}
	if h.lastBody["max_tokens"] != float64(1024) {
		t.Errorf("Anthropic monitor should match account test max_tokens=1024, got %v", h.lastBody["max_tokens"])
	}
	if system, ok := h.lastBody["system"].([]any); !ok || len(system) == 0 {
		t.Errorf("Anthropic monitor should include Claude Code system prompt, got %v", h.lastBody["system"])
	}
	metadata, _ := h.lastBody["metadata"].(map[string]any)
	userID, _ := metadata["user_id"].(string)
	if ParseMetadataUserID(userID) == nil {
		t.Errorf("Anthropic monitor should generate valid metadata.user_id, got %v", metadata["user_id"])
	}
	if h.lastHeaders.Get("User-Agent") != claude.DefaultHeaders()["User-Agent"] {
		t.Errorf("expected Claude Code User-Agent, got %q", h.lastHeaders.Get("User-Agent"))
	}
	if h.lastHeaders.Get("X-App") != "cli" {
		t.Errorf("expected X-App=cli, got %q", h.lastHeaders.Get("X-App"))
	}
	if h.lastHeaders.Get("anthropic-beta") != claude.APIKeyBetaHeader {
		t.Errorf("expected API-key Claude beta header, got %q", h.lastHeaders.Get("anthropic-beta"))
	}
	if got := h.lastHeaders.Get("Accept"); got != "" {
		t.Errorf("Anthropic monitor should omit default Accept like account test, got %q", got)
	}
	if h.lastHeaders.Get("x-api-key") != "sk-fake" {
		t.Errorf("expected adapter's x-api-key header, got %q", h.lastHeaders.Get("x-api-key"))
	}
}

func TestExtractAnthropicMonitorText_SSE(t *testing.T) {
	body := []byte("event: message_start\ndata: {\"type\":\"message_start\"}\n\n" +
		"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"42\"}}\n\n" +
		"data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\" ok\"}}\n\n" +
		"data: {\"type\":\"message_stop\"}\n\n")

	if got := extractAnthropicMonitorText(body); got != "42 ok" {
		t.Fatalf("SSE text = %q, want %q", got, "42 ok")
	}
}

func TestRunCheckForModel_OpenAI_DefaultChatRequest(t *testing.T) {
	h := &openAICaptureHandler{}
	endpoint := setupFakeOpenAI(t, h)

	res := runCheckForModel(context.Background(), MonitorProviderOpenAI, endpoint, "sk-openai", "gpt-test", nil)

	if res.Status != MonitorStatusOperational {
		t.Fatalf("default chat request should pass challenge, got status=%s message=%q", res.Status, res.Message)
	}
	if h.lastPath != providerOpenAIPath {
		t.Fatalf("expected chat completions path %q, got %q", providerOpenAIPath, h.lastPath)
	}
	if h.lastBody["model"] != "gpt-test" {
		t.Errorf("chat body should contain model=gpt-test, got %v", h.lastBody["model"])
	}
	if _, ok := h.lastBody["messages"]; !ok {
		t.Error("chat body should contain messages")
	}
	if _, ok := h.lastBody["instructions"]; ok {
		t.Error("chat body must not contain top-level instructions")
	}
	if h.lastBody["stream"] != false {
		t.Errorf("chat body should set stream=false, got %v", h.lastBody["stream"])
	}
	if h.lastHeaders.Get("Authorization") != "Bearer sk-openai" {
		t.Errorf("expected bearer auth header, got %q", h.lastHeaders.Get("Authorization"))
	}
}

func TestRunCheckForModel_OpenAI_UsesReachabilityInsteadOfChallengeAccuracy(t *testing.T) {
	t.Run("non-empty wrong answer remains available", func(t *testing.T) {
		h := &openAICaptureHandler{
			rawResponse: `{"choices":[{"message":{"content":"24\n"}}]}`,
		}
		endpoint := setupFakeOpenAI(t, h)

		res := runCheckForModel(context.Background(), MonitorProviderOpenAI, endpoint, "sk-openai", "gpt-test", nil)

		if res.Status != MonitorStatusOperational {
			t.Fatalf("non-empty OpenAI response should prove reachability, got status=%s message=%q", res.Status, res.Message)
		}
	})

	t.Run("empty answer remains failed", func(t *testing.T) {
		h := &openAICaptureHandler{
			rawResponse: `{"choices":[{"message":{"content":""}}]}`,
		}
		endpoint := setupFakeOpenAI(t, h)

		res := runCheckForModel(context.Background(), MonitorProviderOpenAI, endpoint, "sk-openai", "gpt-test", nil)

		if res.Status != MonitorStatusFailed {
			t.Fatalf("empty OpenAI response should remain failed, got status=%s message=%q", res.Status, res.Message)
		}
	})
}

func TestGrokMonitorConfiguration(t *testing.T) {
	if err := validateProvider(MonitorProviderGrok); err != nil {
		t.Fatalf("grok provider should be supported: %v", err)
	}
	if got := normalizeMonitorPrimaryModel(MonitorProviderGrok, MonitorCheckModeProbe, ""); got != MonitorDefaultGrokModel {
		t.Fatalf("expected default Grok model %q, got %q", MonitorDefaultGrokModel, got)
	}
	if err := validateAPIMode(MonitorProviderGrok, MonitorAPIModeChatCompletions); err != nil {
		t.Fatalf("grok chat_completions mode should be valid: %v", err)
	}
	if err := validateAPIMode(MonitorProviderGrok, MonitorAPIModeResponses); err == nil {
		t.Fatal("grok responses mode should be rejected by channel monitoring")
	}
	if err := validateReplaceRequestBody(MonitorProviderGrok, MonitorAPIModeChatCompletions, map[string]any{}); err == nil {
		t.Fatal("grok replace-mode body should require messages")
	}
}

// ollama_cloud 探活适配器与 OpenAI Chat 同构：replace 模式的请求体同样必须带 messages，
// 否则保存成功后每次探活都失败。
func TestValidateReplaceRequestBody_OllamaCloudRequiresMessages(t *testing.T) {
	if err := validateReplaceRequestBody(MonitorProviderOllamaCloud, MonitorAPIModeChatCompletions, map[string]any{}); err == nil {
		t.Fatal("ollama_cloud replace-mode body should require messages")
	}
}

func TestRunCheckForModel_Grok_DefaultChatRequest(t *testing.T) {
	h := &openAICaptureHandler{}
	endpoint := setupFakeOpenAI(t, h)

	res := runCheckForModel(context.Background(), MonitorProviderGrok, endpoint, "xai-key", MonitorDefaultGrokModel, nil)

	if res.Status != MonitorStatusOperational {
		t.Fatalf("Grok request should pass challenge, got status=%s message=%q", res.Status, res.Message)
	}
	if res.LatencyMs == nil {
		t.Fatal("Grok request should record latency")
	}
	if h.lastPath != providerGrokPath {
		t.Fatalf("expected Grok chat completions path %q, got %q", providerGrokPath, h.lastPath)
	}
	if h.lastBody["model"] != MonitorDefaultGrokModel {
		t.Errorf("Grok body should contain model=%s, got %v", MonitorDefaultGrokModel, h.lastBody["model"])
	}
	if _, ok := h.lastBody["messages"]; !ok {
		t.Error("Grok body should contain messages")
	}
	if h.lastBody["stream"] != false {
		t.Errorf("Grok body should set stream=false, got %v", h.lastBody["stream"])
	}
	if h.lastHeaders.Get("Authorization") != "Bearer xai-key" {
		t.Errorf("expected Grok bearer auth header, got %q", h.lastHeaders.Get("Authorization"))
	}
}

func TestRunCheckForModel_Grok_UpstreamFailure(t *testing.T) {
	h := &openAICaptureHandler{status: http.StatusTooManyRequests}
	endpoint := setupFakeOpenAI(t, h)

	res := runCheckForModel(context.Background(), MonitorProviderGrok, endpoint, "xai-key", MonitorDefaultGrokModel, nil)

	if res.Status != MonitorStatusError {
		t.Fatalf("Grok 429 should be recorded as error, got status=%s message=%q", res.Status, res.Message)
	}
	if !strings.Contains(res.Message, "upstream HTTP 429") {
		t.Fatalf("Grok failure should preserve upstream status, got %q", res.Message)
	}
	if res.LatencyMs == nil {
		t.Fatal("Grok failure should still record latency")
	}
}

func TestRunCheckForModel_Grok_RedactsXAIKeyFromUpstreamBody(t *testing.T) {
	h := &openAICaptureHandler{
		status:      http.StatusUnauthorized,
		rawResponse: `{"error":{"message":"invalid API key xai-secret"}}`,
	}
	endpoint := setupFakeOpenAI(t, h)

	res := runCheckForModel(context.Background(), MonitorProviderGrok, endpoint, "request-key", MonitorDefaultGrokModel, nil)

	if res.Status != MonitorStatusError {
		t.Fatalf("Grok upstream failure should be recorded as error, got %s", res.Status)
	}
	if strings.Contains(res.Message, "xai-secret") {
		t.Fatalf("Grok error message leaked xAI key: %q", res.Message)
	}
	if !strings.Contains(res.Message, "xai-***REDACTED***") {
		t.Fatalf("Grok error message should contain redaction marker, got %q", res.Message)
	}
}

func TestSanitizeErrorMessage_RedactsGeminiAuthKey(t *testing.T) {
	authKey := "AQ." + "Ab" + strings.Repeat("Xy9_-z", 8)
	got := sanitizeErrorMessage(`{"error":{"message":"API key not valid: ` + authKey + `"}}`)
	if strings.Contains(got, authKey) {
		t.Fatalf("Gemini auth key leaked: %q", got)
	}
	if !strings.Contains(got, "AQ.***REDACTED***") {
		t.Fatalf("expected redaction marker, got %q", got)
	}
}

func TestRunCheckForModel_OpenAIResponses_DefaultRequest(t *testing.T) {
	h := &openAICaptureHandler{}
	endpoint := setupFakeOpenAI(t, h)

	res := runCheckForModel(context.Background(), MonitorProviderOpenAI, endpoint, "sk-openai", "gpt-test", &CheckOptions{
		APIMode: MonitorAPIModeResponses,
	})

	if res.Status != MonitorStatusOperational {
		t.Fatalf("default responses request should pass challenge, got status=%s message=%q", res.Status, res.Message)
	}
	if h.lastPath != providerOpenAIResponsesPath {
		t.Fatalf("expected responses path %q, got %q", providerOpenAIResponsesPath, h.lastPath)
	}
	if h.lastBody["model"] != "gpt-test" {
		t.Errorf("responses body should contain model=gpt-test, got %v", h.lastBody["model"])
	}
	instructions, _ := h.lastBody["instructions"].(string)
	if strings.TrimSpace(instructions) == "" {
		t.Error("responses body should contain non-empty instructions")
	}
	input, _ := h.lastBody["input"].(string)
	if strings.TrimSpace(input) == "" {
		t.Error("responses body should contain non-empty input")
	}
	if _, ok := h.lastBody["messages"]; ok {
		t.Error("responses body must not contain chat messages")
	}
	if h.lastBody["stream"] != false {
		t.Errorf("responses body should set stream=false, got %v", h.lastBody["stream"])
	}
	if h.lastHeaders.Get("Authorization") != "Bearer sk-openai" {
		t.Errorf("expected bearer auth header, got %q", h.lastHeaders.Get("Authorization"))
	}
}

func TestRunCheckForModel_OpenAIResponses_SkipsLeadingReasoningItem(t *testing.T) {
	h := &openAICaptureHandler{responsesLeadingReasoning: true}
	endpoint := setupFakeOpenAI(t, h)

	res := runCheckForModel(context.Background(), MonitorProviderOpenAI, endpoint, "sk-openai", "gpt-5.5", &CheckOptions{
		APIMode: MonitorAPIModeResponses,
	})

	if res.Status != MonitorStatusOperational {
		t.Fatalf("responses request should find text after leading reasoning item, got status=%s message=%q", res.Status, res.Message)
	}
	if h.lastPath != providerOpenAIResponsesPath {
		t.Fatalf("expected responses path %q, got %q", providerOpenAIResponsesPath, h.lastPath)
	}
}

func TestRunCheckForModel_OpenAIResponsesReplaceMissingInstructionsFailsLocally(t *testing.T) {
	h := &openAICaptureHandler{}
	endpoint := setupFakeOpenAI(t, h)

	res := runCheckForModel(context.Background(), MonitorProviderOpenAI, endpoint, "sk-openai", "gpt-test", &CheckOptions{
		APIMode:          MonitorAPIModeResponses,
		BodyOverrideMode: MonitorBodyOverrideModeReplace,
		BodyOverride: map[string]any{
			"model": "gpt-test",
			"input": "hello",
		},
	})

	if res.Status != MonitorStatusError {
		t.Fatalf("invalid responses replace body should fail locally as error, got status=%s", res.Status)
	}
	if !strings.Contains(res.Message, "instructions and input are required") {
		t.Errorf("expected local validation message about instructions/input, got %q", res.Message)
	}
	if h.lastPath != "" {
		t.Errorf("invalid replace body should fail before HTTP request, got path %q", h.lastPath)
	}
}

func TestRunCheckForModel_MergeMode_UserFieldsWinButDenyListProtects(t *testing.T) {
	h := &captureHandler{respondText: "the answer is 42"}
	endpoint := setupFakeAnthropic(t, h)

	opts := &CheckOptions{
		BodyOverrideMode: MonitorBodyOverrideModeMerge,
		BodyOverride: map[string]any{
			"system":     "You are Claude Code...",
			"metadata":   map[string]any{"user_id": "stale-user-id"},
			"max_tokens": float64(999),   // 应该覆盖账号测试默认 1024
			"model":      "hacked-model", // 应该被黑名单挡住，保留原 model
			"messages":   []any{},        // 同上，被挡
			"stream":     false,          // 应该被黑名单挡住，保持 Claude Code streaming
		},
		ExtraHeaders: map[string]string{
			"User-Agent":        "claude-cli/1.0.0",
			"anthropic-version": "custom-version",
			"anthropic-beta":    "custom-beta",
			"X-App":             "custom-app",
			"Accept":            "custom-accept",
			"Content-Length":    "999", // 黑名单
			"x-custom":          "ok",
		},
	}
	_ = runCheckForModel(context.Background(), MonitorProviderAnthropic, endpoint, "sk-fake", "claude-x", opts)

	system, ok := h.lastBody["system"].([]any)
	if !ok || len(system) == 0 {
		t.Fatalf("merge mode should keep generated Claude Code system, got %v", h.lastBody["system"])
	}
	systemBlock, _ := system[0].(map[string]any)
	if systemBlock["text"] != claudeCodeSystemPrompt {
		t.Errorf("merge mode should keep generated Claude Code system, got %v", system[0])
	}
	metadata, _ := h.lastBody["metadata"].(map[string]any)
	userID, _ := metadata["user_id"].(string)
	parsedUserID := ParseMetadataUserID(userID)
	if userID == "stale-user-id" || parsedUserID == nil {
		t.Errorf("merge mode should keep generated metadata.user_id, got %q", userID)
	}
	if parsedUserID != nil && parsedUserID.IsNewFormat {
		t.Errorf("legacy Claude Code User-Agent should use legacy metadata.user_id, got %q", userID)
	}
	// max_tokens 覆盖生效
	if mt, ok := h.lastBody["max_tokens"].(float64); !ok || mt != 999 {
		t.Errorf("merge mode should override max_tokens to 999, got %v", h.lastBody["max_tokens"])
	}
	// model 在黑名单 — 应该保留默认值
	if h.lastBody["model"] != "claude-x" {
		t.Errorf("model should be protected by deny list, got %v", h.lastBody["model"])
	}
	// messages 在黑名单 — 应该保留默认值（非空）
	msgs, _ := h.lastBody["messages"].([]any)
	if len(msgs) == 0 {
		t.Error("messages should be protected by deny list (kept default, non-empty)")
	}
	// header 合并
	if h.lastHeaders.Get("User-Agent") != "claude-cli/1.0.0" {
		t.Errorf("extra User-Agent should override, got %q", h.lastHeaders.Get("User-Agent"))
	}
	if h.lastHeaders.Get("x-custom") != "ok" {
		t.Errorf("extra custom header should be present, got %q", h.lastHeaders.Get("x-custom"))
	}
	if h.lastHeaders.Get("anthropic-beta") != "custom-beta" {
		t.Errorf("merge mode should preserve explicit beta header, got %q", h.lastHeaders.Get("anthropic-beta"))
	}
	if h.lastHeaders.Get("anthropic-version") != "custom-version" {
		t.Errorf("merge mode should preserve explicit API version, got %q", h.lastHeaders.Get("anthropic-version"))
	}
	if h.lastHeaders.Get("X-App") != "custom-app" {
		t.Errorf("merge mode should preserve explicit X-App header, got %q", h.lastHeaders.Get("X-App"))
	}
	if h.lastHeaders.Get("x-api-key") != "sk-fake" {
		t.Errorf("merge mode should keep monitor API key, got %q", h.lastHeaders.Get("x-api-key"))
	}
	if h.lastHeaders.Get("Accept") != "custom-accept" {
		t.Errorf("merge mode should preserve explicit Accept header, got %q", h.lastHeaders.Get("Accept"))
	}
	request := httptest.NewRequest(http.MethodPost, "/v1/messages?beta=true", nil)
	request.Header = h.lastHeaders.Clone()
	if !NewClaudeCodeValidator().Validate(request, h.lastBody) {
		t.Fatal("final Anthropic merge request must pass the repository Claude Code validator")
	}
	// Content-Length 黑名单：会被 net/http 自动重算，但不应由用户的 "999" 决定。
	// 我们无法直接断言丢弃（http.Client 总会填上），只断言请求成功即可。
}

func TestRunCheckForModel_AnthropicBearerTemplateSuppressesXAPIKey(t *testing.T) {
	h := &captureHandler{respondText: "the answer is 42"}
	endpoint := setupFakeAnthropic(t, h)

	_ = runCheckForModel(context.Background(), MonitorProviderAnthropic, endpoint, "sk-fake", "claude-x", &CheckOptions{
		ExtraHeaders: map[string]string{
			"Authorization": "Bearer upstream-key",
		},
	})

	// The capture response is intentionally static, so this case only verifies
	// authentication header selection rather than the random arithmetic result.
	if h.lastHeaders.Get("Authorization") != "Bearer upstream-key" {
		t.Errorf("expected explicit bearer auth header, got %q", h.lastHeaders.Get("Authorization"))
	}
	if got := h.lastHeaders.Get("x-api-key"); got != "" {
		t.Errorf("x-api-key must be omitted when bearer auth is explicit, got %q", got)
	}
}

func TestRunCheckForModel_ReplaceMode_FullBodyUsedAndChallengeSkipped(t *testing.T) {
	// replace 模式下我们的 body 完全自定义，challenge 数学题不会出现在请求里，
	// 上游也不会回正确答案 — 但只要 2xx + 响应文本非空，就算 operational
	h := &captureHandler{respondText: "any non-empty text"}
	endpoint := setupFakeAnthropic(t, h)

	userBody := map[string]any{
		"model":      "user-forced-model",
		"messages":   []any{map[string]any{"role": "user", "content": "hi"}},
		"max_tokens": float64(10),
		"system":     "You are someone else",
	}
	opts := &CheckOptions{
		BodyOverrideMode: MonitorBodyOverrideModeReplace,
		BodyOverride:     userBody,
	}
	res := runCheckForModel(context.Background(), MonitorProviderAnthropic, endpoint, "sk-fake", "claude-x", opts)

	// 请求 body = 用户提供的原样
	if h.lastBody["model"] != "user-forced-model" {
		t.Errorf("replace mode should use user's model, got %v", h.lastBody["model"])
	}
	if h.lastBody["system"] != "You are someone else" {
		t.Errorf("replace mode should use user's system, got %v", h.lastBody["system"])
	}
	// challenge 虽然没命中，但由于 replace 模式跳过 challenge 校验 + 响应非空 → operational
	if res.Status != MonitorStatusOperational {
		t.Errorf("replace mode with 2xx + non-empty text should be operational, got status=%s message=%q",
			res.Status, res.Message)
	}
}

func TestRunCheckForModel_ReplaceMode_EmptyResponseIsFailed(t *testing.T) {
	h := &captureHandler{respondText: ""} // 上游 200 但 content[0].text 为空
	endpoint := setupFakeAnthropic(t, h)

	opts := &CheckOptions{
		BodyOverrideMode: MonitorBodyOverrideModeReplace,
		BodyOverride:     map[string]any{"model": "x", "messages": []any{}},
	}
	res := runCheckForModel(context.Background(), MonitorProviderAnthropic, endpoint, "sk-fake", "claude-x", opts)

	if res.Status != MonitorStatusFailed {
		t.Errorf("replace mode with empty text should be failed, got status=%s", res.Status)
	}
	if !strings.Contains(res.Message, "replace-mode") {
		t.Errorf("failure message should hint replace-mode, got %q", res.Message)
	}
}

func TestExtractAnthropicMonitorText(t *testing.T) {
	tests := []struct {
		name string
		body string
		want string
	}{
		{
			name: "text block after thinking",
			body: `{"content":[{"type":"thinking","thinking":""},{"type":"text","text":"2"}]}`,
			want: "2",
		},
		{
			name: "single text block",
			body: `{"content":[{"type":"text","text":"2"}]}`,
			want: "2",
		},
		{
			name: "thinking only",
			body: `{"content":[{"type":"thinking","thinking":""}]}`,
			want: "",
		},
		{
			name: "multiple text blocks",
			body: `{"content":[{"type":"text","text":"answer"},{"type":"tool_use","name":"x"},{"type":"text","text":"2"}]}`,
			want: "answer\n2",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := extractAnthropicMonitorText([]byte(tt.body))
			if got != tt.want {
				t.Fatalf("extractAnthropicMonitorText() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestValidateChallenge_AnthropicTextAfterThinking(t *testing.T) {
	body := []byte(`{"content":[{"type":"thinking","thinking":""},{"type":"text","text":"答案是 2"}]}`)
	respText := extractAnthropicMonitorText(body)

	if !validateChallenge(respText, "2") {
		t.Fatalf("validateChallenge(%q, %q) = false, want true", respText, "2")
	}
}

func TestGeminiMonitorBodyIncludesExplicitUserRole(t *testing.T) {
	adapter := providerAdapters[MonitorProviderGemini]
	body, err := adapter.buildBody("gemini-3.6-flash", "Reply with only 7.")
	if err != nil {
		t.Fatalf("buildBody() error = %v", err)
	}

	var payload struct {
		Contents []struct {
			Role string `json:"role"`
		} `json:"contents"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}
	if len(payload.Contents) != 1 {
		t.Fatalf("contents length = %d, want 1", len(payload.Contents))
	}
	if payload.Contents[0].Role != "user" {
		t.Fatalf("contents[0].role = %q, want user", payload.Contents[0].Role)
	}
}
