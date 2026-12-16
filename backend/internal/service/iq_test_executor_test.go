//go:build unit

package service

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai_compat"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func newIQExecutorTestService(responses ...*http.Response) (*AccountTestService, *openAIAccountTestRepo, *queuedHTTPUpstream) {
	account := &Account{
		ID: 8, Platform: PlatformAnthropic, Type: AccountTypeAPIKey,
		Credentials: map[string]any{"api_key": "test-key"},
	}
	repo := &openAIAccountTestRepo{mockAccountRepoForGemini: mockAccountRepoForGemini{accountsByID: map[int64]*Account{8: account}}}
	upstream := &queuedHTTPUpstream{responses: responses}
	return &AccountTestService{accountRepo: repo, httpUpstream: upstream, cfg: &config.Config{}}, repo, upstream
}

func TestIQExecutorCapturesAnthropicDeltasAndPreservesLegacyPayload(t *testing.T) {
	const reply = "data: {\"type\":\"content_block_delta\",\"delta\":{\"thinking\":\"thought\"}}\n\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"text\":\"answer\"}}\n\ndata: {\"type\":\"message_stop\"}\n\n"
	svc, repo, upstream := newIQExecutorTestService(newJSONResponse(http.StatusOK, reply), newJSONResponse(http.StatusOK, reply))
	// Third-party relays retain the Claude Code probe format.
	repo.accountsByID[8].Credentials["base_url"] = "https://relay.example.test"
	var streamed []TestEvent
	zero := 0.0
	result, err := svc.RunIQTest(context.Background(), 8, "claude-sonnet-4-6", "benchmark question", AccountTestOptions{
		SystemPrompt: "benchmark system prompt", MaxTokens: 4096, Temperature: &zero,
	}, func(event TestEvent) { streamed = append(streamed, event) })
	require.NoError(t, err)
	require.Equal(t, []TestEvent{{Type: "thinking", Text: "thought"}, {Type: "content", Text: "answer"}}, streamed)
	require.Equal(t, "answer", result.ResponseText)
	require.Equal(t, "thought", result.ThinkingText)
	require.Equal(t, "claude-sonnet-4-6", result.ResolvedModel)
	require.NotNil(t, result.FirstTokenMS)
	require.LessOrEqual(t, *result.FirstTokenMS, result.LatencyMS)

	readPayload := func(i int) gjson.Result {
		body, err := io.ReadAll(upstream.requests[i].Body)
		require.NoError(t, err)
		return gjson.ParseBytes(body)
	}
	actual := readPayload(0)
	require.Equal(t, "benchmark question", actual.Get("messages.0.content.0.text").String())
	require.Equal(t, "benchmark system prompt", actual.Get("system").String())
	require.EqualValues(t, 4096, actual.Get("max_tokens").Int())
	require.Equal(t, 0.0, actual.Get("temperature").Float())
	require.True(t, actual.Get("temperature").Exists())

	c, recorder := newTestContext()
	require.NoError(t, svc.TestAccountConnection(c, 8, "claude-sonnet-4-6", "", AccountTestModeDefault))
	require.NotContains(t, recorder.Body.String(), "thought")
	legacy := readPayload(1)
	require.Equal(t, "hi", legacy.Get("messages.0.content.0.text").String())
	require.Equal(t, claudeCodeSystemPrompt, legacy.Get("system.0.text").String())
	require.EqualValues(t, 1024, legacy.Get("max_tokens").Int())
	require.Equal(t, 1.0, legacy.Get("temperature").Float())
}

func TestIQExecutorAnthropicInstructions(t *testing.T) {
	const reply = `data: {"type":"content_block_delta","delta":{"text":"answer"}}

data: {"type":"message_stop"}

`
	for _, tc := range []struct {
		name, accountType, system string
	}{
		{"OAuth default", AccountTypeOAuth, ""},
		{"OAuth custom", AccountTypeOAuth, "benchmark system prompt"},
		{"API key default", AccountTypeAPIKey, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, repo, upstream := newIQExecutorTestService(newJSONResponse(http.StatusOK, reply))
			repo.accountsByID[8].Type = tc.accountType
			repo.accountsByID[8].Credentials["access_token"] = "test-token"
			_, err := svc.RunIQTest(context.Background(), 8, "claude-sonnet-4-6", "benchmark question", AccountTestOptions{SystemPrompt: tc.system}, nil)
			require.NoError(t, err)
			require.Len(t, upstream.requests, 1)
			request := upstream.requests[0]
			body, err := io.ReadAll(request.Body)
			require.NoError(t, err)
			system := gjson.GetBytes(body, "system")
			if tc.accountType == AccountTypeOAuth {
				require.Equal(t, "benchmark question", gjson.GetBytes(body, "messages.0.content.0.text").String())
				require.Equal(t, "Bearer test-token", request.Header.Get("Authorization"))
				require.Equal(t, claudeCodeSystemPrompt, system.Get("0.text").String())
				expected := iqCompleteOutputInstructions
				if tc.system != "" {
					expected += "\n\n" + tc.system
				}
				require.Equal(t, expected, system.Get("1.text").String())
			} else {
				require.Equal(t, "benchmark question", gjson.GetBytes(body, "messages.0.content").String())
				require.Equal(t, iqDefaultInstructions, system.String())
			}
		})
	}
}

func TestIQExecutorDoesNotPersistForbiddenAccountState(t *testing.T) {
	svc, repo, _ := newIQExecutorTestService(newJSONResponse(http.StatusForbidden, "forbidden"), newJSONResponse(http.StatusForbidden, "forbidden"))
	_, err := svc.RunIQTest(context.Background(), 8, "claude-sonnet-4-6", "question", AccountTestOptions{}, nil)
	require.ErrorContains(t, err, "403")
	require.Zero(t, repo.setErrorID)
	c, _ := newTestContext()
	require.Error(t, svc.TestAccountConnection(c, 8, "claude-sonnet-4-6", "", AccountTestModeDefault))
	require.EqualValues(t, 8, repo.setErrorID)
}

func TestIQTestJudgeExecutorUsesIndependentSlotsAndKeepsAccountState(t *testing.T) {
	for range cap(iqExecutionSlots) {
		iqExecutionSlots <- struct{}{}
	}
	t.Cleanup(func() {
		for range cap(iqExecutionSlots) {
			<-iqExecutionSlots
		}
	})
	svc, repo, upstream := newIQExecutorTestService(newJSONResponse(http.StatusForbidden, "forbidden"))
	judgeCtx := context.WithValue(t.Context(), iqJudgeRequestContextKey{}, true)
	_, err := svc.RunIQTest(judgeCtx, 8, "claude-sonnet-4-6", "judge input", AccountTestOptions{Timeout: time.Second}, nil)
	require.ErrorContains(t, err, "403")
	require.Len(t, upstream.requests, 1)
	require.Zero(t, repo.setErrorID)
}

func TestIQExecutorOpenAIResponsesPayload(t *testing.T) {
	const reply = `data: {"type":"response.reasoning_summary_text.delta","delta":"thought"}

data: {"type":"response.output_text.delta","delta":"answer"}

data: {"type":"response.completed"}

`
	for _, tc := range []struct {
		name, accountType, model, resolvedModel, system, effort string
	}{
		{"Codex OAuth custom", AccountTypeOAuth, "gpt-5.6", "gpt-5.6-sol", "benchmark system prompt", "xhigh"},
		{"Codex OAuth default", AccountTypeOAuth, "gpt-5.5", "gpt-5.5", "", ""},
		{"Responses API key custom", AccountTypeAPIKey, "gpt-5.5", "gpt-5.5", "benchmark system prompt", "high"},
		{"Responses API key ultra", AccountTypeAPIKey, "gpt-5.5", "gpt-5.5", "benchmark system prompt", "ultra"},
		{"Responses API key default", AccountTypeAPIKey, "gpt-5.5", "gpt-5.5", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, repo, upstream := newIQExecutorTestService(newJSONResponse(http.StatusOK, reply), newJSONResponse(http.StatusOK, reply))
			repo.accountsByID[8] = &Account{
				ID: 8, Platform: PlatformOpenAI, Type: tc.accountType,
				Credentials: map[string]any{"api_key": "test-key", "access_token": "test-token"},
				Extra:       map[string]any{openai_compat.ExtraKeyResponsesSupported: true},
			}
			zero := 0.0
			result, err := svc.RunIQTest(context.Background(), 8, tc.model, "benchmark question", AccountTestOptions{
				SystemPrompt: tc.system, MaxTokens: 8192, Temperature: &zero, ReasoningEffort: tc.effort,
			}, nil)
			require.NoError(t, err)
			require.Equal(t, tc.resolvedModel, result.ResolvedModel)
			require.Equal(t, "thought", result.ThinkingText)
			require.Equal(t, "answer", result.ResponseText)
			require.Len(t, upstream.requests, 1)
			body, err := io.ReadAll(upstream.requests[0].Body)
			require.NoError(t, err)
			actual := gjson.ParseBytes(body)
			require.Equal(t, tc.resolvedModel, actual.Get("model").String())
			require.True(t, actual.Get("stream").Bool())
			if tc.effort != "" {
				require.Equal(t, tc.effort, actual.Get("reasoning.effort").String())
				require.Equal(t, "auto", actual.Get("reasoning.summary").String())
			} else {
				require.False(t, actual.Get("reasoning").Exists())
			}
			if tc.accountType == AccountTypeOAuth {
				require.Equal(t, strings.TrimSpace(openai.CodexBaseInstructionsForModel(tc.resolvedModel)), actual.Get("instructions").String())
				require.Equal(t, "message", actual.Get("input.0.type").String())
				require.Equal(t, "developer", actual.Get("input.0.role").String())
				require.Equal(t, "input_text", actual.Get("input.0.content.0.type").String())
				developerText := actual.Get("input.0.content.0.text").String()
				require.Contains(t, developerText, iqCompleteOutputInstructions)
				if tc.system != "" {
					require.Contains(t, developerText, tc.system)
				}
				if tc.effort != "" {
					require.Equal(t, "reasoning.encrypted_content", actual.Get("include.0").String())
				} else {
					require.False(t, actual.Get("include").Exists())
				}
				require.NotContains(t, actual.Get("instructions").String(), "benchmark system prompt")
				require.Equal(t, "user", actual.Get("input.1.role").String())
				require.Equal(t, "benchmark question", actual.Get("input.1.content.0.text").String())
				require.Equal(t, "false", actual.Get("store").Raw)
				require.False(t, actual.Get("max_output_tokens").Exists())
				require.False(t, actual.Get("temperature").Exists())
			} else {
				expected := tc.system
				if expected == "" {
					expected = iqDefaultInstructions
				}
				require.Equal(t, expected, actual.Get("instructions").String())
				require.Equal(t, "user", actual.Get("input.0.role").String())
				require.Equal(t, "benchmark question", actual.Get("input.0.content.0.text").String())
				require.False(t, actual.Get("include").Exists())
				require.EqualValues(t, 8192, actual.Get("max_output_tokens").Int())
				require.Equal(t, "0", actual.Get("temperature").Raw)
			}

			c, recorder := newTestContext()
			require.NoError(t, svc.TestAccountConnection(c, 8, tc.model, "connection test", AccountTestModeDefault))
			require.NotContains(t, recorder.Body.String(), "thought")
			require.Len(t, upstream.requests, 2)
			body, err = io.ReadAll(upstream.requests[1].Body)
			require.NoError(t, err)
			legacy := gjson.ParseBytes(body)
			require.Equal(t, openai.DefaultInstructions, legacy.Get("instructions").String())
			require.Equal(t, "hi", legacy.Get("input.0.content.0.text").String())
			require.False(t, legacy.Get("input.1").Exists())
			require.False(t, legacy.Get("reasoning").Exists())
			require.False(t, legacy.Get("include").Exists())
			require.False(t, legacy.Get("max_output_tokens").Exists())
			require.False(t, legacy.Get("temperature").Exists())
		})
	}
}

func TestBedrockProbeSendsCustomIQOptions(t *testing.T) {
	for _, tc := range []struct {
		name, model, effort string
		wantTemperature     bool
	}{
		{"thinking", "us.anthropic.claude-sonnet-4-6", "high", false},
		{"temperature", "us.anthropic.claude-sonnet-4-6", "", true},
		{"temperature rejected", "us.anthropic.claude-opus-4-8-v1", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, repo, upstream := newIQExecutorTestService(newJSONResponse(http.StatusOK, `{"content":[{"text":"answer"}]}`))
			account := repo.accountsByID[8]
			account.Type = AccountTypeBedrock
			account.Credentials["auth_mode"] = "apikey"
			account.Credentials["aws_region"] = "us-east-1"
			c, _ := newTestContext()
			temperature := 0.25
			c.Set(accountTestTextPromptKey, "custom question")
			c.Set(accountTestTextOptionsKey, AccountTestOptions{
				SystemPrompt: "custom instructions", MaxTokens: 8192,
				ReasoningEffort: tc.effort, Temperature: &temperature,
			})
			require.NoError(t, svc.testBedrockAccountConnection(c, context.Background(), account, tc.model))
			require.Len(t, upstream.requests, 1)
			body, err := io.ReadAll(upstream.requests[0].Body)
			require.NoError(t, err)
			sent := gjson.ParseBytes(body)
			require.Equal(t, "custom question", sent.Get("messages.0.content.0.text").String())
			require.Equal(t, "custom instructions", sent.Get("system").String())
			require.EqualValues(t, 8192, sent.Get("max_tokens").Int())
			require.Equal(t, tc.wantTemperature, sent.Get("temperature").Exists())
			if tc.wantTemperature {
				require.Equal(t, temperature, sent.Get("temperature").Float())
			}
			if tc.effort != "" {
				require.EqualValues(t, 4096, sent.Get("thinking.budget_tokens").Int())
			}
		})
	}
}

func TestIQExecutorUltraOptionsForChatAndBedrock(t *testing.T) {
	execution := &iqExecution{options: AccountTestOptions{ReasoningEffort: "ultra", MaxTokens: 16384}}
	chat := map[string]any{}
	applyIQChatOptions(chat, execution)
	require.Equal(t, "ultra", chat["reasoning_effort"])
	require.Equal(t, 16384, chat["max_tokens"])

	bedrock := map[string]any{}
	applyIQAnthropicOptions(bedrock, "question", execution.options, true)
	require.Equal(t, map[string]any{"type": "enabled", "budget_tokens": 8192}, bedrock["thinking"])
	require.Equal(t, 16384, bedrock["max_tokens"])
}

func TestIQExecutorCaptureLimitAndIncompleteStream(t *testing.T) {
	const prefix = "data: {\"type\":\"content_block_delta\",\"delta\":{\"text\":\""
	const suffix = "\"}}\n\n"
	huge := prefix + strings.Repeat("a", iqCaptureLimit+1) + suffix
	svc, _, _ := newIQExecutorTestService(newJSONResponse(http.StatusOK, huge), newJSONResponse(http.StatusOK, prefix+"partial"+suffix))
	result, err := svc.RunIQTest(context.Background(), 8, "claude-sonnet-4-6", "question", AccountTestOptions{}, nil)
	require.ErrorIs(t, err, errIQCaptureLimit)
	require.Empty(t, result.ResponseText)
	result, err = svc.RunIQTest(context.Background(), 8, "claude-sonnet-4-6", "question", AccountTestOptions{}, nil)
	require.ErrorContains(t, err, "before message_stop")
	require.Equal(t, "partial", result.ResponseText)
}

func TestIQExecutorObservesCallerDeadline(t *testing.T) {
	svc, _, upstream := newIQExecutorTestService()
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	_, err := svc.RunIQTest(ctx, 8, "claude-sonnet-4-6", "question", AccountTestOptions{}, nil)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Empty(t, upstream.requests)
}
