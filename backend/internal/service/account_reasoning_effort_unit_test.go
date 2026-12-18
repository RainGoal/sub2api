//go:build unit

package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestAccountReasoningEffortAdminWrites(t *testing.T) {
	const key = AccountReasoningEffortMappingsExtraKey
	ctx := context.Background()
	repo := &serviceTierExtraRepoStub{}
	svc := &adminServiceImpl{accountRepo: repo}
	input := &CreateAccountInput{Name: "test", Platform: PlatformOpenAI, Type: AccountTypeAPIKey, SkipDefaultGroupBind: true, Credentials: map[string]any{"api_key": "test"}, Extra: map[string]any{key: "bad"}}
	_, err := svc.CreateAccount(ctx, input)
	code, _ := infraerrors.ToHTTP(err)
	require.Equal(t, 400, code)
	require.Nil(t, repo.createdAccount)
	input.Extra[key] = []any{map[string]any{"from": "disabled", "to": "Persistent"}}
	account, err := svc.CreateAccount(ctx, input)
	require.NoError(t, err)
	require.Equal(t, "persistent", account.effortMapper("public").target("disabled"))
	_, err = svc.UpdateAccount(ctx, account.ID, &UpdateAccountInput{Extra: map[string]any{key: []any{map[string]any{"from": "high", "to": "deny"}}}})
	code, _ = infraerrors.ToHTTP(err)
	require.Equal(t, 400, code)
	require.Error(t, svc.UpdateAccountExtra(ctx, account.ID, map[string]any{key: "bad"}))
	require.Zero(t, repo.updateExtraCalls)
	updated, err := svc.UpdateAccount(ctx, account.ID, &UpdateAccountInput{Extra: map[string]any{key: []any{}}})
	require.NoError(t, err)
	require.Empty(t, updated.Extra[key])
}

func TestAccountReasoningEffortHTTPIsolation(t *testing.T) {
	const raw = `{"model":"gpt-6.3-astra","input":"hi","reasoning":{"effort":"disabled","context":"all_turns"}}`
	for _, route := range []string{"standard", "passthrough", "chat", "chat-raw", "messages", "messages-chat", "responses-chat"} {
		t.Run(route, func(t *testing.T) {
			body := []byte(raw)
			path := "/v1/responses"
			field := "reasoning.effort"
			from := "disabled"
			if strings.HasPrefix(route, "chat") {
				path = "/v1/chat/completions"
				body = []byte(`{"model":"gpt-6.3-astra","messages":[{"role":"user","content":"hi"}],"reasoning_effort":"disabled"}`)
			}
			if strings.HasPrefix(route, "messages") {
				path = "/v1/messages"
				from = "high"
				body = []byte(`{"model":"gpt-6.3-astra","max_tokens":32,"messages":[{"role":"user","content":"hi"}],"output_config":{"effort":"high"}}`)
			}
			original := string(body)
			request := adaptiveProtocolTestContext(path, body)
			for i, want := range []string{"persistent", from} {
				account := rawChatCompletionsTestAccount()
				account.Extra = map[string]any{"openai_passthrough": route == "passthrough"}
				if route == "chat-raw" || strings.HasSuffix(route, "-chat") {
					account = forceChatMessagesFallbackAccount()
					field = "reasoning_effort"
				} else {
					account.Credentials["base_url"] = "https://api.openai.com"
				}
				account.ID += int64(i)
				if i == 0 {
					account.Extra[AccountReasoningEffortMappingsExtraKey] = []ReasoningEffortMapping{{From: from, To: "persistent", Model: accountEffortModel}}
				}
				capture := &httpUpstreamRecorder{err: errors.New("simulate failed attempt")}
				svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: capture}
				ctx := context.Background()
				var err error
				switch path {
				case "/v1/chat/completions":
					_, err = svc.ForwardAsChatCompletions(ctx, request, account, body, "", "")
				case "/v1/messages":
					_, err = svc.ForwardAsAnthropic(ctx, request, account, body, "", "")
				default:
					_, err = svc.Forward(ctx, request, account, body)
				}
				require.Error(t, err)
				require.NotEmpty(t, capture.lastBody, "%v", err)
				require.Equal(t, want, gjson.GetBytes(capture.lastBody, field).Str, string(capture.lastBody))
				require.Equal(t, original, string(body))
			}
		})
	}
}

func TestAccountReasoningEffortGroupAndBilling(t *testing.T) {
	body := []byte(`{"model":"gpt-6.3-astra","max_tokens":32,"output_config":{"effort":"high"},"messages":[{"role":"user","content":"hi"}]}`)
	account := forceChatMessagesFallbackAccount()
	account.Extra[AccountReasoningEffortMappingsExtraKey] = []ReasoningEffortMapping{{From: "medium", To: "max"}, {From: "max", To: "low"}}
	ctx := WithOpenAIReasoningEffortPolicyForMessages(context.Background(), body, "", []ReasoningEffortMapping{{From: "high", To: "medium"}}, "")
	capture := &httpUpstreamRecorder{resp: &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"id":"chatcmpl_test","object":"chat.completion","model":"gpt-6.3-astra","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1000000,"completion_tokens":2,"total_tokens":1000002}}`))}}
	svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: capture}
	result, err := svc.ForwardAsAnthropic(ctx, adaptiveProtocolTestContext("/v1/messages", body), account, body, "", "")
	require.NoError(t, err)
	require.Equal(t, "max", gjson.GetBytes(capture.lastBody, "reasoning_effort").Str)
	require.Equal(t, "max", optionalStringValue(result.ReasoningEffort))
	assertConvertedReasoningPrice(t, result, 3)
}
