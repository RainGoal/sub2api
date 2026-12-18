package service

import (
	"context"
	"net/http"
	"testing"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	coderws "github.com/coder/websocket"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const accountEffortModel = "gpt-6.3-astra"

func TestAccountReasoningEffortValidation(t *testing.T) {
	const key = AccountReasoningEffortMappingsExtraKey
	for _, invalid := range []any{
		nil, "high", map[string]any{}, []any{false},
		[]ReasoningEffortMapping{{From: "persistent", To: "low"}},
		[]ReasoningEffortMapping{{From: "low", To: "none"}},
		[]ReasoningEffortMapping{{From: "high", To: "deny"}},
		[]ReasoningEffortMapping{{From: "low", To: "high", MatchType: "regex"}},
		[]ReasoningEffortMapping{{From: "high", To: "max", Model: "GPT"}, {From: " HIGH ", To: "low", Model: " gpt", MatchType: "exact"}},
		make([]ReasoningEffortMapping, 65),
	} {
		err := normalizeAccountReasoningEffortExtra(PlatformOpenAI, map[string]any{key: invalid})
		status, _ := infraerrors.ToHTTP(err)
		require.Equal(t, http.StatusBadRequest, status)
		require.ErrorContains(t, err, key)
	}
	extra := map[string]any{key: []any{map[string]any{"from": " Disabled ", "to": "PERSISTENT", "model": " gpt-6.3-astra "}}}
	require.Error(t, normalizeAccountReasoningEffortExtra(PlatformAnthropic, extra))
	require.NoError(t, normalizeAccountReasoningEffortExtra(PlatformOpenAI, extra))
	rules := []ReasoningEffortMapping{{From: "disabled", To: "persistent", Model: accountEffortModel, MatchType: "exact"}}
	require.Equal(t, rules, extra[key])
	_, err := NormalizeReasoningEffortMappings(PlatformOpenAI, rules)
	require.Error(t, err)
	require.NoError(t, normalizeAccountReasoningEffortExtra(PlatformOpenAI, map[string]any{key: []any{}}))
}

func TestAccountReasoningEffortActiveUpdateAndPriority(t *testing.T) {
	account := &Account{Platform: PlatformOpenAI, Extra: map[string]any{AccountReasoningEffortMappingsExtraKey: []ReasoningEffortMapping{
		{From: "disabled", To: "low"},
		{From: "disabled", To: "high", Model: "gpt-", MatchType: "prefix"},
		{From: "disabled", To: "max", Model: "astra", MatchType: "suffix"},
		{From: "disabled", To: "persistent", Model: accountEffortModel},
		{From: "high", To: "disabled"},
	}}}
	require.Equal(t, "low", account.effortMapper("other").target("disabled"))
	require.Equal(t, "max", account.effortMapper("gpt-other-astra").target("disabled"))
	mapper := account.effortMapper("public", "gpt-6.3-astra-2026-12-11")
	const raw = `{"model":"public","reasoning":{"effort":"high","context":"all_turns"},"reasoning_effort":"disabled","input":[{"type":"configuration_update","reasoning":{"effort":"disabled"}},{"type":"configuration_update","reasoning":{"effort":"disabled"}},{"type":"configuration_update","reasoning":{"effort":"unknown"}}]}`
	body := []byte(raw)
	out, changed, err := mapper.apply(body)
	require.NoError(t, err)
	require.True(t, changed)
	require.Equal(t, raw, string(body))
	require.Equal(t, "disabled", optionalStringValue(CanonicalRequestedReasoningEffort(body)))
	require.Equal(t, "persistent", optionalStringValue(extractOpenAIReasoningEffortFromBody(out)))
	require.Equal(t, "persistent", optionalStringValue(extractOpenAIReasoningEffortFromView(newOpenAIRequestView(out))))
	for field, want := range map[string]string{"reasoning.effort": "disabled", "reasoning.context": "all_turns", "reasoning_effort": "persistent", "input.0.reasoning.effort": "disabled", "input.1.reasoning.effort": "persistent", "input.2.reasoning.effort": "unknown"} {
		require.Equal(t, want, gjson.GetBytes(out, field).Str, field)
	}
	require.NoError(t, validateGPT61RawEffort(out, accountEffortModel))
	normalized, err := normalizeGPT63ResponsesRequest(out, accountEffortModel)
	require.NoError(t, err)
	require.Equal(t, out, normalized)
	for _, input := range []string{`{}`, `{"input":[{"type":"configuration_update","reasoning":{"effort":"disabled"}},{"type":"configuration_update","reasoning":{"effort":"low"}}]}`} {
		same, changed, err := mapper.apply([]byte(input))
		require.NoError(t, err)
		require.False(t, changed)
		require.Equal(t, input, string(same))
	}
}

func TestAccountReasoningEffortWS(t *testing.T) {
	for _, passthrough := range []bool{false, true} {
		mode := OpenAIWSIngressModeCtxPool
		if passthrough {
			mode = OpenAIWSIngressModePassthrough
		}
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			cfg := passthroughLifecycleConfig()
			cfg.Gateway.OpenAIWS.MaxConnsPerAccount = 1
			cfg.Gateway.OpenAIWS.MaxIdlePerAccount = 1
			cfg.Gateway.OpenAIWS.ReadTimeoutSeconds = 3
			account := passthroughLifecycleAccount()
			account.Extra["openai_apikey_responses_websockets_v2_mode"] = mode
			account.Extra[AccountReasoningEffortMappingsExtraKey] = []ReasoningEffortMapping{{From: "disabled", To: "persistent", Model: accountEffortModel}}
			upstream := newStagedPassthroughConn()
			svc := newPassthroughLifecycleService(cfg, upstream)
			const done = `{"type":"response.completed","response":{"id":"resp_effort","model":"gpt-6.3-astra","usage":{"input_tokens":1,"output_tokens":1}}}`
			capture := &openAIWSCaptureConn{events: [][]byte{[]byte(done)}}
			if !passthrough {
				pool := newOpenAIWSConnPool(cfg)
				defer pool.Close()
				pool.setClientDialerForTest(&openAIWSCaptureDialer{conn: capture})
				svc.openaiWSPool = pool
			}
			results := make(chan *OpenAIForwardResult, 2)
			hooks := &OpenAIWSIngressHooks{AfterTurn: func(_ int, res *OpenAIForwardResult, _ error) { results <- res }}
			server, _ := startPassthroughHookRecordingServer(t, ctx, svc, account, hooks)
			defer server.Close()
			client := dialPassthroughLifecycleClientWithPayload(t, server, `{"type":"response.create","model":"gpt-6.3-astra","reasoning":{"effort":"disabled","context":"all_turns"}}`)
			defer func() { _ = client.CloseNow() }()
			if passthrough {
				payload := requirePassthroughUpstreamWrite(t, upstream, 3*time.Second)
				require.Equal(t, "persistent", gjson.GetBytes(payload, "reasoning.effort").String())
				upstream.Send(done)
			}
			_, err := readPassthroughLifecycleFrame(t, client, 3*time.Second)
			require.NoError(t, err)
			select {
			case result := <-results:
				require.NotNil(t, result)
				require.Equal(t, "disabled", optionalStringValue(result.RequestedReasoningEffort))
				require.Equal(t, "persistent", optionalStringValue(result.ReasoningEffort))
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			if !passthrough {
				capture.mu.Lock()
				defer capture.mu.Unlock()
				reasoning, ok := capture.lastWrite["reasoning"].(map[string]any)
				require.True(t, ok)
				require.Equal(t, "persistent", reasoning["effort"])
				return
			}
			require.NoError(t, client.Write(ctx, coderws.MessageText, []byte(`{"type":"response.create","input":[{"type":"configuration_update","reasoning":{"effort":"disabled"}}]}`)))
			payload := requirePassthroughUpstreamWrite(t, upstream, 3*time.Second)
			require.Equal(t, "persistent", gjson.GetBytes(payload, "input.0.reasoning.effort").String())
		})
	}
}
