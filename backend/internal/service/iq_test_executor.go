package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	iqExecutionKey            = "iq_test_execution"
	accountTestTextOptionsKey = "account_test_text_options"
	accountTestTextPromptKey  = "account_test_text_prompt"
	iqCaptureLimit            = 256 << 10
	iqWireLimit               = 8 << 20

	iqCompleteOutputInstructions = "This task expects a direct, text-only response without tools. Provide the complete, polished final artifact or answer in the requested format. Include all necessary detail and code without truncation, omissions, or placeholders. For this task, completeness takes precedence over any default guidance to be concise or avoid long code listings."
	iqDefaultInstructions        = "You are a helpful assistant. Follow the requested output format and provide a complete, high-quality answer. Include all required detail and code without omissions or placeholders."
)

type iqRequestContextKey struct{}

func accountTestTextOptions(c *gin.Context) (string, AccountTestOptions) {
	value, _ := c.Get(accountTestTextOptionsKey)
	options, _ := value.(AccountTestOptions)
	return c.GetString(accountTestTextPromptKey), options
}

func createAnthropicAccountTestPayload(c *gin.Context, modelID string, isOAuth bool) (map[string]any, error) {
	payload, err := createTestPayload(modelID)
	if err != nil {
		return nil, err
	}
	applyAnthropicAccountTestOptions(c, payload, isOAuth)
	return payload, nil
}

func applyAnthropicAccountTestOptions(c *gin.Context, payload map[string]any, isOAuth bool) {
	system, _ := payload["system"].([]map[string]any)
	prompt, opts := accountTestTextOptions(c)
	applyIQAnthropicOptions(payload, prompt, opts, false)
	if accountIQExecution(c) == nil {
		return
	}

	if isOAuth {
		// Keep the Claude Code identity in the first system block.
		instructions := iqCompleteOutputInstructions
		if opts.SystemPrompt != "" {
			instructions += "\n\n" + opts.SystemPrompt
		}
		payload["system"] = append(system, map[string]any{"type": "text", "text": instructions})
	} else if opts.SystemPrompt == "" {
		payload["system"] = iqDefaultInstructions
	}
}

var (
	iqExecutionSlots  = make(chan struct{}, 4)
	errIQCaptureLimit = errors.New("benchmark response exceeds capture limit")
)

type IQTestExecution struct {
	ResponseText  string
	ThinkingText  string
	ResolvedModel string
	FirstTokenMS  *int64
	LatencyMS     int64
}

type iqExecution struct {
	options  AccountTestOptions
	prompt   string
	emit     func(TestEvent)
	started  time.Time
	cancel   context.CancelFunc
	response strings.Builder
	thinking strings.Builder
	result   IQTestExecution
	limited  bool
	complete bool
}

func accountIQExecution(c *gin.Context) *iqExecution {
	value, _ := c.Get(iqExecutionKey)
	execution, _ := value.(*iqExecution)
	return execution
}

func (s *AccountTestService) RunIQTest(ctx context.Context, accountID int64, modelID, prompt string, opts AccountTestOptions, emit func(TestEvent)) (IQTestExecution, error) {
	if opts.Timeout <= 0 {
		opts.Timeout = 120 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.WithValue(ctx, iqRequestContextKey{}, true), min(opts.Timeout, iqTestMaxTimeout*time.Second))
	defer cancel()
	// Judge requests have already acquired a dedicated slot in IQTestService.
	if judge, _ := ctx.Value(iqJudgeRequestContextKey{}).(bool); !judge {
		select {
		case iqExecutionSlots <- struct{}{}:
			defer func() { <-iqExecutionSlots }()
		case <-ctx.Done():
			return IQTestExecution{}, ctx.Err()
		}
	}
	if err := ctx.Err(); err != nil {
		return IQTestExecution{}, err
	}

	execution := &iqExecution{options: opts, prompt: prompt, emit: emit, started: time.Now(), cancel: cancel}
	c, _ := gin.CreateTestContext(iqDiscardWriter{header: make(http.Header)})
	c.Request = (&http.Request{Header: make(http.Header)}).WithContext(ctx)
	c.Set(iqExecutionKey, execution)
	c.Set(accountTestBackgroundKey, true)
	err := s.TestAccountConnection(c, accountID, modelID, prompt, AccountTestModeDefault, opts)
	execution.result.ResponseText = execution.response.String()
	execution.result.ThinkingText = execution.thinking.String()
	execution.result.LatencyMS = time.Since(execution.started).Milliseconds()
	switch {
	case execution.limited:
		err = errIQCaptureLimit
	case ctx.Err() != nil:
		err = ctx.Err()
	case err == nil && (!execution.complete || strings.TrimSpace(execution.result.ResponseText) == ""):
		err = errors.New("benchmark returned no completed text response")
	}
	return execution.result, err
}

func (x *iqExecution) capture(event TestEvent) {
	switch event.Type {
	case "test_start":
		x.result.ResolvedModel = event.Model
	case "test_complete":
		x.complete = event.Success
	case "content", "thinking":
		if event.Text == "" || x.limited {
			return
		}
		if x.response.Len()+x.thinking.Len()+len(event.Text) > iqCaptureLimit {
			x.limited = true
			x.cancel()
			return
		}
		if x.result.FirstTokenMS == nil {
			elapsed := time.Since(x.started).Milliseconds()
			x.result.FirstTokenMS = &elapsed
		}
		if event.Type == "thinking" {
			_, _ = x.thinking.WriteString(event.Text)
		} else {
			_, _ = x.response.WriteString(event.Text)
		}
		if x.emit != nil {
			x.emit(event)
		}
	}
}

type iqDiscardWriter struct {
	header http.Header
}

func (w iqDiscardWriter) Header() http.Header       { return w.header }
func (iqDiscardWriter) WriteHeader(int)             {}
func (iqDiscardWriter) Write(b []byte) (int, error) { return len(b), nil }
func (iqDiscardWriter) Flush()                      {}

func accountTestResponseReader(c *gin.Context, body io.Reader) io.Reader {
	if accountIQExecution(c) == nil {
		return body
	}
	return &iqResponseReader{remaining: iqWireLimit, body: body, ctx: c.Request.Context()}
}

type iqResponseReader struct {
	remaining int
	body      io.Reader
	ctx       context.Context
}

func (r *iqResponseReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	if r.remaining == 0 {
		return 0, errIQCaptureLimit
	}
	n, err := r.body.Read(p[:min(len(p), r.remaining)])
	r.remaining -= n
	return n, err
}

func readAccountTestResponse(c *gin.Context, body io.Reader) ([]byte, error) {
	if accountIQExecution(c) != nil {
		return io.ReadAll(io.LimitReader(body, 16<<10))
	}
	return io.ReadAll(body)
}

func (s *AccountTestService) processIQBedrockStream(c *gin.Context, body io.Reader) error {
	decoder := newBedrockEventStreamDecoder(accountTestResponseReader(c, body))
	for {
		frame, err := decoder.Decode()
		if err != nil {
			return s.sendErrorAndEnd(c, fmt.Sprintf("Bedrock stream ended before message_stop: %v", err))
		}
		var event struct {
			Type  string `json:"type"`
			Delta struct {
				Text     string `json:"text"`
				Thinking string `json:"thinking"`
			} `json:"delta"`
		}
		if err := json.Unmarshal(extractBedrockChunkData(frame), &event); err != nil {
			return s.sendErrorAndEnd(c, "Invalid Bedrock stream event")
		}
		switch event.Type {
		case "message_stop":
			s.sendEvent(c, TestEvent{Type: "test_complete", Success: true})
			return nil
		case "content_block_delta":
			s.sendEvent(c, TestEvent{Type: "content", Text: event.Delta.Text})
			s.sendEvent(c, TestEvent{Type: "thinking", Text: event.Delta.Thinking})
		case "error":
			return s.sendErrorAndEnd(c, "Bedrock stream returned an error")
		}
	}
}

func applyIQAnthropicOptions(payload map[string]any, prompt string, opts AccountTestOptions, bedrock bool) {
	if prompt != "" {
		messages, _ := payload["messages"].([]map[string]any)
		if len(messages) > 0 {
			content, _ := messages[0]["content"].([]map[string]any)
			if len(content) > 0 {
				content[0]["text"] = prompt
			} else if _, ok := messages[0]["content"].(string); ok {
				messages[0]["content"] = prompt
			}
		}
	}
	if opts.SystemPrompt != "" {
		payload["system"] = opts.SystemPrompt
	}
	if opts.MaxTokens > 0 {
		payload["max_tokens"] = opts.MaxTokens
	}
	if opts.Temperature != nil {
		payload["temperature"] = *opts.Temperature
	}
	if opts.ReasoningEffort != "" {
		delete(payload, "temperature")
		if bedrock {
			budget := map[string]int{"low": 1024, "medium": 2048, "high": 4096, "max": 8192, "xhigh": 8192, "ultra": 8192}[opts.ReasoningEffort]
			maxTokens, _ := payload["max_tokens"].(int)
			if budget >= 1024 && maxTokens > 1024 {
				payload["thinking"] = map[string]any{"type": "enabled", "budget_tokens": min(budget, maxTokens-1)}
			}
			return
		}
		payload["thinking"] = map[string]any{"type": "adaptive"}
		payload["output_config"] = map[string]any{"effort": opts.ReasoningEffort}
	}
}

func applyIQResponsesOptions(payload map[string]any, x *iqExecution) {
	if x == nil {
		return
	}
	payload["input"] = []map[string]any{{"role": "user", "content": []map[string]any{{"type": "input_text", "text": x.prompt}}}}
	opts := x.options
	if opts.SystemPrompt != "" {
		payload["instructions"] = opts.SystemPrompt
	}
	if opts.MaxTokens > 0 {
		payload["max_output_tokens"] = opts.MaxTokens
	}
	if opts.Temperature != nil {
		payload["temperature"] = *opts.Temperature
	}
	if opts.ReasoningEffort != "" {
		payload["reasoning"] = map[string]any{"effort": opts.ReasoningEffort, "summary": "auto"}
	}
}

func applyIQOpenAIResponsesOptions(payload map[string]any, model string, isOAuth bool, x *iqExecution) {
	applyIQResponsesOptions(payload, x)
	if !isOAuth {
		if x.options.SystemPrompt == "" {
			payload["instructions"] = iqDefaultInstructions
		}
		return
	}

	payload["instructions"] = defaultCodexSynthInstructions(model)
	instructions := iqCompleteOutputInstructions
	if x.options.SystemPrompt != "" {
		instructions += "\n\n" + x.options.SystemPrompt
	}
	// The Codex Responses format accepts developer messages in input.
	developer := map[string]any{
		"type": "message", "role": "developer",
		"content": []map[string]any{{"type": "input_text", "text": instructions}},
	}
	input, _ := payload["input"].([]map[string]any)
	payload["input"] = append([]map[string]any{developer}, input...)
	// The Codex OAuth endpoint rejects these parameter names.
	delete(payload, "max_output_tokens")
	delete(payload, "temperature")
	ensureCodexReasoningInclude(payload)
}

func applyIQChatOptions(payload map[string]any, x *iqExecution) {
	if x == nil {
		return
	}
	opts := x.options
	if opts.SystemPrompt != "" {
		messages, _ := payload["messages"].([]map[string]any)
		payload["messages"] = append([]map[string]any{{"role": "system", "content": opts.SystemPrompt}}, messages...)
	}
	if opts.MaxTokens > 0 {
		payload["max_tokens"] = opts.MaxTokens
	}
	if opts.Temperature != nil {
		payload["temperature"] = *opts.Temperature
	}
	if opts.ReasoningEffort != "" {
		payload["reasoning_effort"] = opts.ReasoningEffort
	}
}
