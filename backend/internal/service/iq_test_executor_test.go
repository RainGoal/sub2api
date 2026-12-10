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
	svc, _, upstream := newIQExecutorTestService(newJSONResponse(http.StatusOK, reply), newJSONResponse(http.StatusOK, reply))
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

func TestIQExecutorDoesNotPersistForbiddenAccountState(t *testing.T) {
	svc, repo, _ := newIQExecutorTestService(newJSONResponse(http.StatusForbidden, "forbidden"), newJSONResponse(http.StatusForbidden, "forbidden"))
	_, err := svc.RunIQTest(context.Background(), 8, "claude-sonnet-4-6", "question", AccountTestOptions{}, nil)
	require.ErrorContains(t, err, "403")
	require.Zero(t, repo.setErrorID)
	c, _ := newTestContext()
	require.Error(t, svc.TestAccountConnection(c, 8, "claude-sonnet-4-6", "", AccountTestModeDefault))
	require.EqualValues(t, 8, repo.setErrorID)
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
