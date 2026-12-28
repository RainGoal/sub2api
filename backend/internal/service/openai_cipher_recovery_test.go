package service

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const cipherFailedFrame = `{"type":"response.failed","status":400,"response":{"id":"resp_before","status":"failed","error":{"code":"invalid_encrypted_content","type":"invalid_request_error","param":null,"message":"Encrypted content could not be verified."}}}`

func TestCipherRecoveryNumericStatusIsNotOutput(t *testing.T) {
	guard, _, _, _ := newBlankStreamGuardTest(t, context.Background(), nil)
	observeBlankStreamPrelude(t, guard, collaborationProbeWhitespacePrelude)
	require.False(t, guard.Observe([]byte(cipherFailedFrame), "response.failed"))
	require.False(t, guard.BlocksFailover())
}

const cipherTestInput = `{"model":"gpt-5","store":false,"stream":true,"input":[{"type":"message","role":"user","content":"keep early constraint"},{"type":"reasoning","summary":[{"type":"summary_text","text":"keep summary"}],"encrypted_content":"opaque-1"},{"type":"compaction","encrypted_content":"keep-compressed"},{"type":"message","role":"user","content":"continue","nonce":9007199254740993}]}`

type cipherTestRoutes struct{ channel int64 }

func (r *cipherTestRoutes) GetByIDs(context.Context, []int64) ([]*Account, error) {
	return []*Account{newOpenAIRejectedFieldTestAccount()}, nil
}
func (r *cipherTestRoutes) GetChannelIDByGroupID(context.Context, int64) (int64, error) {
	return r.channel, nil
}

func configureCipherTest(t *testing.T, upstream *httpUpstreamRecorder, mode string) *OpenAIGatewayService {
	t.Helper()
	svc := configureCollaborationTestService(t, upstream, true)
	routes := &cipherTestRoutes{}
	svc.settingService.SetCipherRouteReaders(routes, routes)
	settings := enabledCollaborationTestSettings()
	settings.CipherRecovery = &CipherRecoverySettings{Mode: mode, GroupIDs: []int64{7}, APIKeyIDs: []int64{11}, Targets: []CipherRecoveryTarget{{AccountID: 5107, Model: "gpt-5", Store: "false"}}}
	require.NoError(t, svc.settingService.SetOpenAICollaborationSettings(context.Background(), settings))
	return svc
}
func TestCipherRecoveryMixedSSE(t *testing.T) {
	failure := collaborationProbeWhitespacePrelude + "data: " + cipherFailedFrame + "\n\n"
	success := "data: {\"type\":\"response.completed\",\"response\":" + collaborationCompletedJSON + "}\n\n"
	upstream := &httpUpstreamRecorder{responses: []*http.Response{collaborationTestResponse(200, failure, true), collaborationTestResponse(200, success, true)}}
	svc := configureCipherTest(t, upstream, "mixed")
	body := []byte(cipherTestInput)
	c := newCollaborationTestContext(body, 11)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := svc.Forward(ctx, c, newOpenAIRejectedFieldTestAccount(), body)
	require.NoError(t, err)
	require.Len(t, upstream.bodies, 2)
	require.Equal(t, cipherTestInput, string(body))
	require.Equal(t, strings.Replace(string(upstream.bodies[0]), `,"encrypted_content":"opaque-1"`, "", 1), string(upstream.bodies[1]))
	require.False(t, gjson.GetBytes(upstream.bodies[1], "input.1.encrypted_content").Exists())
	require.Contains(t, string(upstream.bodies[1]), "keep-compressed")
	recorder, ok := c.MustGet("collaboration_test_recorder").(*httptest.ResponseRecorder)
	require.True(t, ok)
	out := recorder.Body.String()
	require.NotContains(t, out, "resp_before")
	require.Contains(t, out, "NEW_TASK_OK")
}

const cipherHTTPError = `{"error":{"code":"invalid_encrypted_content","message":"Encrypted content could not be verified.","param":null}}`
const cipherOne = `{"type":"reasoning","id":"rs_a","summary":[{"type":"summary_text","text":"first constraint"}],"encrypted_content":"opaque"}`
const cipherTwo = `{"type":"reasoning","id":"rs_b","summary":[],"encrypted_content":"opaque"}`
const cipherCompact = `{"type":"compaction","encrypted_content":"opaque"}`

func cipherRequest(items ...string) []byte {
	return []byte(`{"model":"gpt-5","store":false,"input":[` + strings.Join(items, ",") + `]}`)
}

func TestCipherRecoveryPlanner(t *testing.T) {
	for _, tc := range []struct {
		name, mode string
		items      []string
		location   string
		empty      bool
		selected   int
	}{
		{"single", "single", []string{cipherOne}, "", false, 1},
		{"empty off", "single", []string{cipherTwo}, "", false, 0},
		{"empty enabled", "single", []string{cipherTwo}, "", true, 1},
		{"unsupported empty shell", "single", []string{strings.Replace(cipherTwo, `"summary":[],`, "", 1)}, "", true, 0},
		{"partial requires multiple", "single", []string{cipherOne, cipherTwo}, "", false, 0},
		{"partial multiple", "multiple", []string{cipherOne, cipherTwo}, "", false, 1},
		{"all multiple", "multiple", []string{cipherOne, cipherTwo}, "", true, 2},
		{"compaction protected", "mixed", []string{cipherCompact}, "", true, 0},
		{"level", "multiple", []string{cipherOne, cipherCompact}, "", true, 0},
		{"exact", "single", []string{cipherOne, cipherTwo, cipherCompact}, `"param":"input[0].encrypted_content","item_id":"rs_a"`, true, 1},
		{"protected", "mixed", []string{cipherOne, cipherCompact}, `"param":"input.1.encrypted_content"`, true, 0},
		{"protected hint", "mixed", []string{cipherOne, cipherCompact}, `"message":"Invalid compaction"`, true, 0},
		{"unknown id", "mixed", []string{cipherOne, cipherTwo}, `"item_id":"rs_unknown"`, true, 0},
		{"conflict", "mixed", []string{cipherOne, cipherTwo}, `"param":"input[1]","item_id":"rs_a"`, true, 0},
		{"out of range", "mixed", []string{cipherOne}, `"path":"input[8]"`, true, 0},
		{"malformed", "mixed", []string{cipherOne}, `"message":"input[0].unknown"`, true, 0},
		{"duplicate id", "multiple", []string{cipherOne, cipherOne}, "", true, 0},
		{"duplicate key", "mixed", []string{strings.Replace(cipherOne, `"type":`, `"type":"reasoning","type":`, 1)}, "", true, 0},
		{"reference", "mixed", []string{cipherOne, `{"type":"item_reference","id":"rs_a"}`}, "", true, 0},
		{"tool dependency", "mixed", []string{cipherOne, `{"type":"function_call","call_id":"c"}`}, "", true, 0},
		{"unknown kind", "mixed", []string{cipherOne, `{"type":"opaque"}`}, "", true, 0},
		{"no silent agent loss", "mixed", []string{cipherOne, `{"type":"agent_message","content":[{"type":"encrypted_content","encrypted_content":"opaque"}]}`}, "", false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := cipherRequest(tc.items...)
			plan := planCipherRecovery(&CipherRecoverySettings{Mode: tc.mode, AllowEmptySummary: tc.empty}, body, body, gjson.Parse("{"+tc.location+"}"))
			if tc.selected == 0 {
				require.Empty(t, plan.body)
				return
			}
			require.NotEmpty(t, plan.body, plan.reason)
			require.Equal(t, tc.selected, plan.selected)
			require.Equal(t, strings.Count(string(body), "encrypted_content")-tc.selected, strings.Count(string(plan.body), "encrypted_content"))
			require.Len(t, gjson.GetBytes(plan.body, "input").Array(), len(tc.items))
		})
	}
}

func TestCipherRecoveryRestore(t *testing.T) {
	original := cipherRequest(cipherOne)
	wire := []byte(strings.Replace(string(original), "opaque", "changed", 1))
	for _, mode := range []string{"observe", "protect", "restore", "mixed"} {
		p := planCipherRecovery(&CipherRecoverySettings{Mode: mode}, original, wire, gjson.Parse("{}"))
		if mode == "observe" || mode == "protect" {
			require.Nil(t, p.body)
		} else {
			require.Equal(t, original, p.body)
			require.Equal(t, "restore", p.reason)
		}
	}
}

func TestCipherRecoveryHTTPAndJSON(t *testing.T) {
	for _, status := range []int{200, 400} {
		failure := cipherHTTPError
		if status == 200 {
			failure = gjson.Get(cipherFailedFrame, "response").Raw
		}
		upstream := &httpUpstreamRecorder{responses: []*http.Response{collaborationTestResponse(status, failure, false), collaborationTestResponse(200, collaborationCompletedJSON, false)}}
		svc := configureCipherTest(t, upstream, "single")
		body := cipherRequest(cipherOne, `{"role":"user","content":"continue"}`)
		c := newCollaborationTestContext(body, 11)
		result, err := svc.Forward(context.Background(), c, newOpenAIRejectedFieldTestAccount(), body)
		require.NoError(t, err)
		require.NotNil(t, result)
		require.Len(t, upstream.bodies, 2)
		require.Contains(t, string(upstream.bodies[1]), "first constraint")
		require.NotContains(t, string(upstream.bodies[1]), "encrypted_content")
		stats := svc.settingService.CipherRecoveryStats()
		require.EqualValues(t, 1, stats.Delivered)
		require.EqualValues(t, 1, stats.Retries)
		require.EqualValues(t, 1, stats.Failures)
	}
}

func TestCipherRecoveryRejectsUnsafeFailures(t *testing.T) {
	for _, tc := range []struct{ name, prelude, terminal string }{
		{"visible", strings.ReplaceAll(collaborationProbeWhitespacePrelude, `" "`, `"visible"`), cipherFailedFrame},
		{"unknown", "data: {\"type\":\"response.new_event\"}\n\n", cipherFailedFrame},
		{"tool", "data: {\"type\":\"response.function_call_arguments.delta\",\"delta\":\"a\"}\n\n", cipherFailedFrame},
		{"contradictory", "", strings.Replace(cipherFailedFrame, "400", "401", 1)},
		{"duplicate", "", strings.Replace(cipherFailedFrame, `"status":400`, `"status":400,"status":400`, 1)},
		{"different id", collaborationProbeWhitespacePrelude, strings.Replace(cipherFailedFrame, "resp_before", "other", 1)},
		{"unknown field", "", strings.Replace(cipherFailedFrame, `"status":400`, `"extra":"opaque","status":400`, 1)},
		{"embedded output", "", strings.Replace(cipherFailedFrame, `"status":"failed"`, `"status":"failed","output":[{"type":"function_call"}]`, 1)},
		{"bare error", "data: {\"type\":\"error\",\"error\":{\"code\":\"invalid_encrypted_content\"}}\n\n", cipherFailedFrame},
		{"unknown event header", "event: unexpected\n", cipherFailedFrame},
		{"oversize", ":" + strings.Repeat("x", openAIBlankStreamMaxBytes) + "\n\n", cipherFailedFrame},
		{"truncated", "", cipherFailedFrame},
	} {
		t.Run(tc.name, func(t *testing.T) {
			frame := tc.prelude + "data: " + tc.terminal
			if tc.name != "truncated" {
				frame += "\n\n"
			}
			upstream := &httpUpstreamRecorder{responses: []*http.Response{collaborationTestResponse(200, frame, true)}}
			svc := configureCipherTest(t, upstream, "mixed")
			body := []byte(cipherTestInput)
			_, err := svc.Forward(context.Background(), newCollaborationTestContext(body, 11), newOpenAIRejectedFieldTestAccount(), body)
			require.Error(t, err)
			require.Len(t, upstream.bodies, 1)
		})
	}
}

func TestCipherRecoverySuppressesSameFailureOnly(t *testing.T) {
	upstream := &httpUpstreamRecorder{}
	for i := 0; i < 5; i++ {
		upstream.responses = append(upstream.responses, collaborationTestResponse(400, cipherHTTPError, false))
	}
	svc := configureCipherTest(t, upstream, "single")
	body := cipherRequest(cipherOne)
	for i, branch := range []string{"branch-a", "branch-a", "branch-b"} {
		c := newCollaborationTestContext(body, 11)
		c.Request.Header.Set("thread-id", branch)
		_, err := svc.Forward(context.Background(), c, newOpenAIRejectedFieldTestAccount(), body)
		require.Error(t, err)
		require.Len(t, upstream.bodies, []int{2, 3, 5}[i])
	}
	stats := svc.settingService.CipherRecoveryStats()
	require.EqualValues(t, 3, stats.Failures)
	require.EqualValues(t, 2, stats.Retries)
	require.EqualValues(t, 1, stats.Decisions["suppressed"])
	require.Zero(t, stats.Delivered)
	require.Contains(t, string(upstream.bodies[2]), "opaque")
}

func TestCipherRecoveryScopeAndLegacyBypass(t *testing.T) {
	for _, mode := range []string{"protect", "restore", "multiple", "mixed"} {
		for _, passthrough := range []bool{false, true} {
			upstream := &httpUpstreamRecorder{responses: []*http.Response{collaborationTestResponse(400, collaborationFailedJSON, false)}}
			svc := configureCipherTest(t, upstream, mode)
			body := []byte(collaborationMixedRequest)
			account := newOpenAIRejectedFieldTestAccount()
			account.Extra["openai_passthrough"] = passthrough
			_, err := svc.Forward(context.Background(), newCollaborationTestContext(body, 11), account, body)
			require.Error(t, err)
			require.Len(t, upstream.bodies, 1)
			require.Contains(t, string(upstream.bodies[0]), "old-opaque")
		}
	}
}

func TestCipherRecoveryThreeTurnsAndExactSelection(t *testing.T) {
	for _, exact := range []bool{false, true} {
		var items []string
		for i := 0; i < 100; i++ {
			items = append(items, fmt.Sprintf(`{"role":"user","content":"constraint %d"}`, i))
		}
		for i := 0; i < 15; i++ {
			items = append(items, fmt.Sprintf(`{"type":"function_call","call_id":"c%d","name":"read","arguments":"{}"}`, i),
				fmt.Sprintf(`{"type":"function_call_output","call_id":"c%d","output":"result %d"}`, i, i))
		}
		for i := 0; i < 10; i++ {
			items = append(items, strings.Replace(cipherOne, "rs_a", fmt.Sprintf("rs_%d", i), 1))
		}
		items = append(items, cipherCompact, `{"type":"message","role":"user","content":[{"type":"input_file","file_id":"file_1"}]}`, `{"type":"agent_message","id":"amsg_old","author":"/root","recipient":"/root/child","content":[{"type":"input_text","text":"keep pending assignment"}]}`,
			`{"type":"reasoning","summary":[{"type":"summary_text","text":"prior summary"}]}`)
		failure := cipherHTTPError
		if exact {
			failure = strings.Replace(failure, "null", `"input[133].encrypted_content"`, 1)
		}
		upstream := &httpUpstreamRecorder{responses: []*http.Response{
			collaborationTestResponse(200, collaborationCompletedJSON, false), collaborationTestResponse(400, failure, false),
			collaborationTestResponse(200, collaborationCompletedJSON, false), collaborationTestResponse(200, collaborationCompletedJSON, false),
		}}
		svc := configureCipherTest(t, upstream, "mixed")
		for i := 0; i < 3; i++ {
			items = append(items, fmt.Sprintf(`{"role":"user","content":"new request %d"}`, i))
			body := cipherRequest(items...)
			_, err := svc.Forward(context.Background(), newCollaborationTestContext(body, 11), newOpenAIRejectedFieldTestAccount(), body)
			require.NoError(t, err)
		}
		require.Len(t, upstream.bodies, 4)
		before := gjson.GetBytes(upstream.bodies[1], "input").Array()
		after := gjson.GetBytes(upstream.bodies[2], "input").Array()
		require.Len(t, after, len(before))
		require.Len(t, after, 146)
		for i, item := range before {
			if i >= 130 && i < 140 && (!exact || i == 133) {
				require.False(t, after[i].Get("encrypted_content").Exists())
				require.Equal(t, item.Get("summary").Raw, after[i].Get("summary").Raw)
			} else {
				require.Equal(t, item.Raw, after[i].Raw)
			}
		}
		for _, value := range []string{"result 14", "constraint 0", "file_1", "keep pending assignment", "prior summary", "new request 2", "opaque"} {
			require.Contains(t, string(upstream.bodies[3]), value)
		}
	}
}

func TestCipherRecoveryUnsafeAndBudget(t *testing.T) {
	body := string(cipherRequest(cipherOne))
	for _, extra := range []string{`"previous_response_id":"resp_1"`, `"conversation":"conv_1"`, `"background":true`, `"tools":[{"type":"web_search"}]`, `"tools":[{"type":"unknown"}]`} {
		raw := []byte("{" + extra + "," + body[1:])
		require.False(t, cipherSafeInput(raw))
	}
	for _, reason := range []string{"budget", "committed", "cancel", "deadline", "shutdown", "wrong key", "unverified"} {
		t.Run(reason, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			raw := []byte(body)
			c := newCollaborationTestContext(raw, 11)
			account := newOpenAIRejectedFieldTestAccount()
			svc := configureCipherTest(t, &httpUpstreamRecorder{}, "single")
			a := svc.beginCipher(ctx, c, account, raw)
			req, err := newResponsesJSONRequest(ctx, "https://compat.example/v1/responses", raw, "native")
			require.NoError(t, err)
			a.prepare(ctx, c, account, req, time.Time{})
			noteCollaborationUpstreamAttempt(c)
			switch reason {
			case "budget":
				noteCollaborationUpstreamAttempt(c)
			case "committed":
				MarkResponseCommitted(c)
			case "cancel":
				cancel()
			case "deadline":
				a.deadline = time.Now().Add(-time.Second)
			case "shutdown":
				require.NoError(t, svc.settingService.SetOpenAICollaborationSettings(ctx, enabledCollaborationTestSettings()))
			case "wrong key":
				getAPIKeyFromContext(c).ID++
			case "unverified":
				a.target.Store = "true"
			}
			require.False(t, svc.decideCipher(ctx, c, account, collaborationTestResponse(400, cipherHTTPError, false), []byte(cipherHTTPError), false, ""))
			require.Empty(t, a.plan.body)
			require.True(t, a.protects())
		})
	}
}

func TestCipherRecoveryConcurrentCountersAndBounds(t *testing.T) {
	svc := &SettingService{}
	runtime := &svc.cipherRecovery
	var wg sync.WaitGroup
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			key := fmt.Sprint(n)
			runtime.remember("branch", key)
			runtime.decision(0, "single", true)
			_ = runtime.suppressed("branch", key)
			snapshot := svc.CipherRecoveryStats()
			snapshot.Decisions["single"] = 0
		}(i)
	}
	wg.Wait()
	require.Len(t, runtime.failures["branch"], 32)
	require.EqualValues(t, 64, svc.CipherRecoveryStats().Decisions["single"])
	for i := 0; i < 2050; i++ {
		runtime.remember(fmt.Sprint(i), "id")
	}
	require.Len(t, runtime.failures, 2048)
}

func TestCipherRecoveryTargetRejectionStopsFurtherSends(t *testing.T) {
	upstream := &httpUpstreamRecorder{responses: []*http.Response{
		collaborationTestResponse(400, cipherHTTPError, false),
		collaborationTestResponse(400, `{"error":{"code":"missing_required_parameter","param":"input[0].encrypted_content","message":"Missing required parameter"}}`, false),
		collaborationTestResponse(400, cipherHTTPError, false),
	}}
	svc := configureCipherTest(t, upstream, "single")
	for _, body := range [][]byte{cipherRequest(cipherOne), cipherRequest(cipherOne, `{"role":"user","content":"new"}`)} {
		_, err := svc.Forward(context.Background(), newCollaborationTestContext(body, 11), newOpenAIRejectedFieldTestAccount(), body)
		require.Error(t, err)
	}
	require.Len(t, upstream.bodies, 3)
	stats := svc.settingService.CipherRecoveryStats()
	require.EqualValues(t, 1, stats.Rejected)
	require.EqualValues(t, 1, stats.Decisions["schema_rejected"])
}

func TestCipherRecoveryIndependentPolicyAndBridge(t *testing.T) {
	body := []byte(collaborationMixedRequest)
	upstream := &httpUpstreamRecorder{responses: []*http.Response{collaborationTestResponse(400, collaborationFailedJSON, false)}}
	svc := configureCipherTest(t, upstream, "mixed")
	c := newCollaborationTestContext(body, 11)
	ctx := context.Background()
	account := newOpenAIRejectedFieldTestAccount()
	_, err := svc.proxyOpenAIWSHTTPBridgeTurn(ctx, c, account, "test", body, len(body), "gpt-5", "", "", "", "", 1, nil, func([]byte) error { return nil })
	require.Error(t, err)
	require.Len(t, upstream.bodies, 1)
	require.Contains(t, string(upstream.bodies[0]), "old-opaque")
	settings := svc.settingService.GetOpenAICollaborationSettingsCached(ctx)
	settings.Enabled = false
	settings.GroupIDs = nil
	require.NoError(t, svc.settingService.SetOpenAICollaborationSettings(ctx, settings))
	settings.CipherRecovery.GroupIDs[0] = 42
	settings.CipherRecovery.Targets[0].AccountID = 999
	require.True(t, svc.ProtectOpenAIHistory(ctx, newCollaborationTestContext(body, 11)))
	require.False(t, svc.ProtectOpenAIHistory(ctx, newCollaborationTestContext(body, 12)))
	require.EqualValues(t, 5107, svc.settingService.GetOpenAICollaborationSettingsCached(ctx).CipherRecovery.Targets[0].AccountID)
}

func TestCipherRecoveryNoThirdSend(t *testing.T) {
	for _, last := range []int{400, 429, 503} {
		upstream := &httpUpstreamRecorder{responses: []*http.Response{collaborationTestResponse(400, cipherHTTPError, false), collaborationTestResponse(last, `{"error":{"code":"unknown_parameter","message":"Unknown parameter: input[1].status.","param":"input[1].status"}}`, false)}}
		svc := configureCipherTest(t, upstream, "single")
		body := cipherRequest(cipherOne, `{"type":"message","role":"user","status":"completed","content":"continue"}`)
		_, err := svc.Forward(context.Background(), newCollaborationTestContext(body, 11), newOpenAIRejectedFieldTestAccount(), body)
		require.Error(t, err)
		var failover *UpstreamFailoverError
		require.NotErrorAs(t, err, &failover)
		require.Len(t, upstream.bodies, 2)
		require.Zero(t, svc.settingService.CipherRecoveryStats().Delivered)
	}
}

func TestCipherRecoveryRestoreProtectedOnlyWithMatchingOriginal(t *testing.T) {
	original := cipherRequest(cipherOne, `{"id":"cmp_1","type":"compaction","encrypted_content":"trusted"}`)
	wire := []byte(strings.Replace(string(original), "trusted", "truncated", 1))
	p := &CipherRecoverySettings{Mode: "mixed"}
	where := gjson.Parse(`{"param":"input[1].encrypted_content"}`)
	require.Equal(t, original, planCipherRecovery(p, original, wire, where).body)
	require.Empty(t, planCipherRecovery(p, wire, wire, where).body)
	require.Empty(t, planCipherRecovery(p, original, []byte(strings.Replace(string(wire), "cmp_1", "cmp_other", 1)), where).body)
}

func TestCipherRecoveryWithoutLegacyAndRepeatedStreamFailure(t *testing.T) {
	const frame = "data: " + cipherFailedFrame + "\n\n"
	upstream := &httpUpstreamRecorder{responses: []*http.Response{
		collaborationTestResponse(200, frame, true), collaborationTestResponse(200, frame, true), collaborationTestResponse(200, frame, true),
	}}
	svc := configureCipherTest(t, upstream, "mixed")
	ctx := context.Background()
	settings := svc.settingService.GetOpenAICollaborationSettingsCached(ctx)
	settings.Enabled = false
	settings.GroupIDs = nil
	settings.BlankStreamFailoverEnabled = false
	require.NoError(t, svc.settingService.SetOpenAICollaborationSettings(ctx, settings))
	for i := 0; i < 2; i++ {
		body := []byte(cipherTestInput)
		c := newCollaborationTestContext(body, 11)
		_, err := svc.Forward(ctx, c, newOpenAIRejectedFieldTestAccount(), body)
		require.Error(t, err)
		require.Len(t, upstream.bodies, 2+i)
		recorder, ok := c.MustGet("collaboration_test_recorder").(*httptest.ResponseRecorder)
		require.True(t, ok)
		output := recorder.Body.String()
		require.Equal(t, 1, strings.Count(output, "invalid_encrypted_content"))
	}
	require.EqualValues(t, 1, svc.settingService.CipherRecoveryStats().Decisions["suppressed"])
}

func TestCipherRecoveryObserveAndLegacyCache(t *testing.T) {
	const frame = "data: " + cipherFailedFrame + "\n\n"
	for _, mode := range []string{"observe", "protect"} {
		body := []byte(cipherTestInput)
		upstream := &httpUpstreamRecorder{responses: []*http.Response{collaborationTestResponse(200, frame, true)}}
		svc := configureCipherTest(t, upstream, mode)
		c := newCollaborationTestContext(body, 11)
		if mode == "protect" {
			hash := svc.GenerateSessionHash(c, body)
			svc.markOpenAIWSInvalidEncryptedContentLineage(7, hash, collectOpenAIEncryptedContentDigestsRaw(body))
			require.NotEmpty(t, svc.sessionInvalidEncryptedContentDigests(7, hash))
		}
		_, err := svc.Forward(context.Background(), c, newOpenAIRejectedFieldTestAccount(), body)
		require.Error(t, err)
		require.Len(t, upstream.bodies, 1)
		require.Contains(t, string(upstream.bodies[0]), "keep-compressed")
		require.Contains(t, string(upstream.bodies[0]), "opaque-1")
		expected := "protect"
		if mode == "observe" {
			expected = "observe_mixed"
		}
		require.EqualValues(t, 1, svc.settingService.CipherRecoveryStats().Decisions[expected])
	}
}

func TestCipherRecoveryCompletionRequiresDelivery(t *testing.T) {
	const success = "event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":" + collaborationCompletedJSON + "}\n\n"
	upstream := &httpUpstreamRecorder{responses: []*http.Response{
		collaborationTestResponse(200, "data: "+cipherFailedFrame+"\n\n", true),
		collaborationTestResponse(200, success, true),
	}}
	svc := configureCipherTest(t, upstream, "mixed")
	ctx := context.Background()
	settings := svc.settingService.GetOpenAICollaborationSettingsCached(ctx)
	settings.Enabled = false
	settings.GroupIDs = nil
	require.NoError(t, svc.settingService.SetOpenAICollaborationSettings(ctx, settings))
	body := []byte(cipherTestInput)
	c := newCollaborationTestContext(body, 11)
	writer := &collaborationTerminalFailingWriter{ResponseWriter: c.Writer}
	c.Writer = writer
	result, err := svc.Forward(ctx, c, newOpenAIRejectedFieldTestAccount(), body)
	require.NoError(t, err)
	require.Positive(t, writer.failedWrites)
	require.Equal(t, 10, result.Usage.InputTokens)
	require.Len(t, upstream.bodies, 2)
	require.Zero(t, svc.settingService.CipherRecoveryStats().Delivered)
}

func TestCipherRecoveryBareErrorBeforeSuccess(t *testing.T) {
	const success = "event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":" + collaborationCompletedJSON + "}\n\n"
	for _, header := range []string{"", "event: error\n"} {
		frame := header + "data: {\"type\":\"error\",\"code\":\"invalid_encrypted_content\",\"message\":\"Encrypted content could not be verified.\"}\n\n" + success
		upstream := &httpUpstreamRecorder{responses: []*http.Response{collaborationTestResponse(200, frame, true)}}
		svc := configureCipherTest(t, upstream, "mixed")
		body := []byte(cipherTestInput)
		c := newCollaborationTestContext(body, 11)
		result, err := svc.Forward(context.Background(), c, newOpenAIRejectedFieldTestAccount(), body)
		require.NoError(t, err)
		require.Len(t, upstream.bodies, 1)
		require.Equal(t, 10, result.Usage.InputTokens)
		recorder, ok := c.MustGet("collaboration_test_recorder").(*httptest.ResponseRecorder)
		require.True(t, ok)
		require.Contains(t, recorder.Body.String(), "NEW_TASK_OK")
		require.NotContains(t, recorder.Body.String(), "event: error")
		require.NotContains(t, recorder.Body.String(), "invalid_encrypted_content")
		require.Nil(t, svc.settingService.CipherRecoveryStats())
	}
}

func TestCipherRecoverySettingsOutageRetainsProtection(t *testing.T) {
	ctx := context.Background()
	repo := &panelRateLimitSettingRepo{getValueErr: context.DeadlineExceeded}
	settings := NewSettingService(repo, nil)
	target := CipherRecoveryTarget{AccountID: 5107, Model: "gpt-5", Store: "false"}
	settings.cipherRecovery.rejectTarget(0, target)
	previous := &CipherRecoverySettings{Mode: "mixed", GroupIDs: []int64{7}, APIKeyIDs: []int64{11}, AllowEmptySummary: true, Targets: []CipherRecoveryTarget{target}}
	settings.openAICollaborationCache.Store(&cachedOpenAICollaborationSettings{settings: OpenAICollaborationSettings{CipherRecovery: previous}})
	p := settings.GetOpenAICollaborationSettingsCached(ctx).CipherRecovery
	require.NotNil(t, p)
	require.Equal(t, "protect", p.Mode)
	require.False(t, p.AllowEmptySummary)
	require.Equal(t, previous.GroupIDs, p.GroupIDs)
	require.Equal(t, previous.APIKeyIDs, p.APIKeyIDs)
	require.Equal(t, "mixed", previous.Mode)
	require.True(t, settings.cipherRecovery.targetRejected(target))
	require.NoError(t, settings.SetOpenAICollaborationSettings(ctx, DefaultOpenAICollaborationSettings()))
	require.False(t, settings.cipherRecovery.targetRejected(target))
}
