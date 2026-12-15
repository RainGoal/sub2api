package service

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const timeoutProbePrompt = "Reply with OK only."

// Only the request builder and transport are shared with account tests. Recovery
// never runs a gateway selection, account-health write or user billing hook.
type timeoutRecoveryProbe struct {
	event     *TimeoutEvent
	policy    TimeoutPolicy
	usage     OpenAIUsage
	chat      bool
	anthropic bool
	stopped   bool
}

func (s *TimeoutService) probeTimeoutAccount(ctx context.Context, account *Account, policy TimeoutPolicy, event *TimeoutEvent) {
	c, _ := gin.CreateTestContext(iqDiscardWriter{header: make(http.Header)})
	c.Request = (&http.Request{Header: make(http.Header)}).WithContext(ctx)
	c.Set(accountTestBackgroundKey, true)
	probe := timeoutRecoveryProbe{event: event, policy: policy, anthropic: account.IsAnthropic()}
	var err error
	if probe.anthropic {
		err = s.tester.testClaudeConnection(c, account, event.Model, &probe)
	} else {
		err = s.tester.testOpenAIConnection(c, account, event.Model, "", AccountTestModeDefault, &probe)
	}
	if err != nil {
		event.Kind, event.Reason = "blocked", "request_unavailable"
		return
	}
	u := probe.usage
	if !openAIUsageHasTokens(&u) {
		return
	}
	// The event contract has no dedicated token fields. Keep counts without
	// retaining any model output, raw error text or account secrets.
	event.Reason = strings.TrimSpace(fmt.Sprintf("%s input_tokens=%d output_tokens=%d cached_tokens=%d", event.Reason, u.InputTokens, u.OutputTokens, u.CacheReadInputTokens))
	tokens := UsageTokens{
		InputTokens:  max(0, u.InputTokens-u.CacheReadInputTokens-u.CacheCreationInputTokens),
		OutputTokens: u.OutputTokens, CacheReadTokens: u.CacheReadInputTokens, CacheCreationTokens: u.CacheCreationInputTokens,
	}
	billing := s.gateway.billingService
	input := CostInput{Ctx: ctx, Model: event.Model, Tokens: tokens, RequestCount: 1, PricingAt: event.At, ReasoningEffort: event.Effort, RateMultiplier: 1}
	if cost, err := ResolveAccountModelCost(ctx, billing, account, input); err == nil && cost != nil {
		event.Cost = cost
	} else if billing != nil {
		if estimate, err := billing.CalculateCost(event.Model, tokens, 1); err == nil && estimate != nil && validSalesCost(estimate.TotalCost) {
			event.Cost = &estimate.TotalCost
		}
	}
}

func (p *timeoutRecoveryProbe) configure(payload map[string]any, oauth bool) {
	payload["instructions"] = timeoutProbePrompt
	payload["input"] = []map[string]any{{"role": "user", "content": []map[string]string{{"type": "input_text", "text": "OK"}}}}
	payload["tools"] = []any{}
	payload["tool_choice"] = "none"
	payload["store"] = false
	if p.event.Effort != "" {
		payload["reasoning"] = map[string]string{"effort": p.event.Effort}
	}
	// Codex OAuth rejects max_output_tokens. Both transports also have local
	// byte limits and cancel their request as soon as a limit is reached.
	if !oauth {
		payload["max_output_tokens"] = 128
	}
}

func (p *timeoutRecoveryProbe) send(s *AccountTestService, req *http.Request, proxy string, account *Account) {
	e := p.event
	parent := req.Context()
	if err := checkIQDispatch(parent, s.accountRepo, account.ID, e.GroupID); err != nil {
		e.Kind, e.Reason = "blocked", "iq"
		return
	}
	if parent.Err() != nil {
		e.Kind, e.Reason = "blocked", "cancelled"
		return
	}
	limit := p.policy.Limit(e.Effort)
	// A first delta may arrive just before the deadline. Bound the remaining
	// stream separately and stay within the group's total request budget.
	total := min(limit+30*time.Second, time.Duration(p.policy.TotalSeconds)*time.Second)
	ctx, cancel := context.WithTimeout(parent, total)
	defer cancel()
	e.At = time.Now()
	e.Kind, e.Phase, e.Reason = "probe_fail", "headers", "transport_error"
	first := time.AfterFunc(limit, cancel)
	defer first.Stop()
	defer func() {
		if e.Phase != "stream" {
			e.ElapsedMS = time.Since(e.At).Milliseconds()
		}
		switch {
		case parent.Err() != nil:
			e.Kind, e.Reason = "blocked", "cancelled"
		case e.Phase != "stream" && time.Since(e.At) >= limit:
			e.Kind, e.Reason = "probe_fail", "first_output_timeout"
		case ctx.Err() != nil || time.Since(e.At) >= total:
			e.Kind, e.Reason = "probe_fail", "total_timeout"
		}
	}()
	var resp *http.Response
	var err error
	if p.chat || p.anthropic {
		resp, err = s.httpUpstream.DoWithTLS(req.WithContext(ctx), proxy, account.ID, account.Concurrency, s.tlsFPProfileService.ResolveTLSProfile(account))
	} else {
		resp, err = s.doOpenAIAccountTestUpstream(req.WithContext(ctx), proxy, account, true)
	}
	if err != nil {
		return
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		e.Reason = fmt.Sprintf("http_%d", resp.StatusCode)
		return
	}
	e.Phase = "first_output"
	stopClose := context.AfterFunc(ctx, func() { _ = resp.Body.Close() })
	defer stopClose()
	e.Reason = p.readStream(ctx, resp.Body, first, limit)
	if e.Reason == "" {
		e.Kind = "probe_pass"
	}
}

func (p *timeoutRecoveryProbe) readStream(ctx context.Context, body io.Reader, first *time.Timer, limit time.Duration) string {
	e := p.event
	scanner := bufio.NewScanner(io.LimitReader(body, 256<<10))
	size := 0
	for scanner.Scan() {
		if ctx.Err() != nil {
			return "cancelled"
		}
		line, ok := strings.CutPrefix(strings.TrimSpace(scanner.Text()), "data:")
		if !ok {
			continue
		}
		line = strings.TrimSpace(line)
		if line == "[DONE]" {
			if p.chat && p.stopped && e.Phase == "stream" {
				return ""
			}
			break
		}
		if !gjson.Valid(line) {
			continue
		}
		data := gjson.Parse(line)
		if data.Get("error").Type != gjson.Null {
			return "upstream_error"
		}
		content, complete, reason := p.observe(data)
		if reason != "" {
			return reason
		}
		size += len(content)
		if size > 2048 {
			return "output_limit"
		}
		if e.Phase != "stream" && strings.TrimSpace(content) != "" {
			elapsed := time.Since(e.At)
			if elapsed >= limit || !first.Stop() {
				return "first_output_timeout"
			}
			e.ElapsedMS, e.Phase = elapsed.Milliseconds(), "stream"
		}
		if complete {
			if e.Phase != "stream" {
				return "empty_output"
			}
			return ""
		}
	}
	return "stream_interrupted"
}

func (p *timeoutRecoveryProbe) observe(data gjson.Result) (string, bool, string) {
	if p.chat {
		if u, ok := openAIUsageFromGJSON(data.Get("usage")); ok {
			p.usage = u
		}
		choice := data.Get("choices.0")
		if choice.Get("delta.tool_calls.0").Exists() || choice.Get("delta.function_call").IsObject() {
			return "", false, "unexpected_tool"
		}
		if finish := choice.Get("finish_reason").String(); finish != "" {
			if finish != "stop" {
				return "", false, "upstream_error"
			}
			p.stopped = true
		}
		return choice.Get("delta.content").String() + choice.Get("delta.reasoning_content").String(), false, ""
	}
	if p.anthropic {
		return p.observeAnthropic(data)
	}
	if usage, ok := openAIUsageFromGJSON(data.Get("response.usage")); ok {
		p.usage = usage
	}
	kind := data.Get("type").String()
	var content string
	complete := false
	switch kind {
	case "response.failed", "response.cancelled", "response.incomplete", "error":
		return "", false, "upstream_error"
	case "response.output_text.delta", "response.reasoning_text.delta", "response.reasoning_summary_text.delta":
		content = data.Get("delta").String()
	case "response.output_text.done", "response.reasoning_text.done", "response.reasoning_summary_text.done":
		content = data.Get("text").String()
	case "response.output_item.added", "response.output_item.done":
		if strings.Contains(data.Get("item.type").String(), "call") {
			return "", false, "unexpected_tool"
		}
	case "response.completed", "response.done":
		status := data.Get("response.status").String()
		if status != "" && status != "completed" || data.Get("response.error").Type != gjson.Null {
			return "", false, "upstream_error"
		}
		for _, item := range data.Get("response.output").Array() {
			if strings.Contains(item.Get("type").String(), "call") {
				return "", false, "unexpected_tool"
			}
			for _, part := range item.Get("content").Array() {
				if part.Get("type").String() == "output_text" {
					content += part.Get("text").String()
				}
			}
		}
		complete = true
	default:
		if strings.Contains(kind, "_call") {
			return "", false, "unexpected_tool"
		}
	}
	return content, complete, ""
}

func (p *timeoutRecoveryProbe) observeAnthropic(data gjson.Result) (string, bool, string) {
	switch data.Get("type").String() {
	case "message_start":
		u := data.Get("message.usage")
		p.usage.CacheReadInputTokens = int(u.Get("cache_read_input_tokens").Int())
		p.usage.CacheCreationInputTokens = int(u.Get("cache_creation_input_tokens").Int())
		p.usage.InputTokens = int(u.Get("input_tokens").Int()) + p.usage.CacheReadInputTokens + p.usage.CacheCreationInputTokens
	case "content_block_start":
		if strings.Contains(data.Get("content_block.type").String(), "tool") {
			return "", false, "unexpected_tool"
		}
		return data.Get("content_block.text").String(), false, ""
	case "content_block_delta":
		if data.Get("delta.type").String() == "input_json_delta" {
			return "", false, "unexpected_tool"
		}
		return data.Get("delta.text").String() + data.Get("delta.thinking").String(), false, ""
	case "message_delta":
		p.usage.OutputTokens = int(data.Get("usage.output_tokens").Int())
		switch data.Get("delta.stop_reason").String() {
		case "end_turn", "stop_sequence":
			p.stopped = true
		case "":
		default:
			return "", false, "upstream_error"
		}
	case "message_stop":
		if !p.stopped {
			return "", false, "stream_interrupted"
		}
		return "", true, ""
	case "error":
		return "", false, "upstream_error"
	}
	return "", false, ""
}
