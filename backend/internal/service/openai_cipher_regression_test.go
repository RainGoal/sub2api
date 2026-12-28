package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const cipherFailureSSE = "data: " + cipherFailedFrame + "\n\n"
const cipherSuccessSSE = "data: {\"type\":\"response.completed\",\"response\":" + collaborationCompletedJSON + "}\n\n"
const cipherDelta = "data: {\"type\":\"response.output_text.delta\",\"item_id\":\"msg_ok\",\"output_index\":0,\"content_index\":0,\"delta\":\"NEW_TASK_OK\"}\n\n"
const cipherEmptyEnd = "data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_ok\",\"status\":\"completed\",\"output\":[],\"usage\":{\"input_tokens\":10,\"output_tokens\":2}}}\n\n"

func cipherMockResponses(bodies ...string) *httpUpstreamRecorder {
	u := &httpUpstreamRecorder{}
	for _, body := range bodies {
		status := 200
		if strings.HasPrefix(body, `{"error":`) {
			status = 400
		}
		u.responses = append(u.responses, collaborationTestResponse(status, body, strings.HasPrefix(body, "data:")))
	}
	return u
}

func TestCipherRecoveryRiskEvidence(t *testing.T) {
	for _, tc := range []struct{ name, pre, field string }{
		{"hosted", `"tools":[{"type":"web_search"}]`, ""},
		{"background", `"background":true`, ""},
		{"id", `"id":"resp_other"`, ""},
		{"conversation", `"conversation":"conv_a"`, ""},
		{"invalid status", `"status":"cancelled"`, ""},
		{"tool choice", "", `"tool_choice":{"type":"web_search"},`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			first := cipherFailureSSE
			if tc.pre != "" {
				first = `data: {"type":"response.created","response_id":"resp_before","response":{` + tc.pre + `}}` + "\n\n" + first
			}
			body := []byte("{" + tc.field + cipherTestInput[1:])
			for _, mode := range []string{"mixed", "observe"} {
				u := cipherMockResponses(first, cipherSuccessSSE)
				svc := configureCipherTest(t, u, mode)
				_, err := svc.Forward(context.Background(), newCollaborationTestContext(body, 11), newOpenAIRejectedFieldTestAccount(), body)
				require.Error(t, err)
				require.Len(t, u.bodies, 1)
				require.Zero(t, svc.settingService.CipherRecoveryStats().Decisions["observe_mixed"])
			}
		})
	}
	for _, field := range []string{`"tools":[{"type":"web_search"}]`, `"conversation":"conv_a"`} {
		require.False(t, validCipherFailure(200, []byte(strings.Replace(cipherFailedFrame, `"status":"failed"`, field+`,"status":"failed"`, 1)), true))
	}
}

func TestCipherRecoveryLocationAndMapping(t *testing.T) {
	compact := `{"type":"compaction","id":"comp_123","encrypted_content":"locked"}`
	raw := cipherRequest(cipherOne, strings.Replace(cipherOne, "rs_a", "rs_b", 1), compact)
	exact := planCipherRecovery(&CipherRecoverySettings{Mode: "single"}, raw, raw, gjson.Parse(`{"message":"Encrypted content could not be verified for input item at index 1."}`))
	require.NotEmpty(t, exact.body)
	require.True(t, gjson.GetBytes(exact.body, "input.0.encrypted_content").Exists())
	require.False(t, gjson.GetBytes(exact.body, "input.1.encrypted_content").Exists())
	for _, hint := range []string{"comp_123", "input item at index 2", "input #2", "input[1], input item at index 2", "input item 2"} {
		plan := planCipherRecovery(&CipherRecoverySettings{Mode: "mixed"}, raw, raw, gjson.Parse(`{"message":"Encrypted content could not be verified for `+hint+`."}`))
		require.Empty(t, plan.body, hint)
	}
	body := cipherRequest(`{"type":"reasoning","summary":[{"type":"summary_text","text":"prior"}]}`, cipherOne)
	for _, hint := range []string{`"item_id":"rs_a"`, `"param":"input[1].encrypted_content"`, `"param":null`} {
		u := cipherMockResponses(strings.Replace(cipherHTTPError, `"param":null`, hint, 1), collaborationCompletedJSON)
		s := configureCipherTest(t, u, "single")
		_, err := s.Forward(context.Background(), newCollaborationTestContext(body, 11), newOpenAIRejectedFieldTestAccount(), body)
		require.NoError(t, err)
		require.Len(t, u.bodies, 2)
		for _, sent := range u.bodies {
			require.Contains(t, string(sent), "prior")
			require.Contains(t, string(sent), "first constraint")
		}
		require.NotContains(t, string(u.bodies[1]), "encrypted_content")
	}
}

func TestCipherRecoveryActualProtocol(t *testing.T) {
	failed := gjson.Get(cipherFailedFrame, "response").Raw
	plain := strings.Replace(cipherTestInput, `"stream":true`, `"stream":false`, 1)
	bare := `data: {"type":"error","code":"invalid_encrypted_content","message":"Please retry"}` + "\n\n"
	for _, tc := range []struct {
		name, mode, request, first, last string
		pass, success                    bool
	}{
		{"json in stream", "protect", cipherTestInput, failed, "", false, false},
		{"multiline json in stream", "mixed", cipherTestInput, strings.ReplaceAll(failed, ",", ",\n"), "", false, false},
		{"json success in stream", "mixed", cipherTestInput, cipherFailureSSE, collaborationCompletedJSON, false, true},
		{"SSE in JSON", "protect", plain, cipherFailureSSE, "", false, false},
		{"no usage", "protect", plain, failed, "", false, false},
		{"pass failure", "protect", plain, failed, "", true, false},
		{"retry json", "mixed", plain, failed, failed, false, false},
		{"pass bare", "protect", cipherTestInput, bare + cipherSuccessSSE, "", true, true},
		{"pass stream JSON", "protect", cipherTestInput, failed, "", true, false},
		{"pass nonstream SSE", "protect", plain, cipherFailureSSE, "", true, false},
		{"bare", "mixed", cipherTestInput, bare + cipherSuccessSSE, "", false, true},
		{"retry delta", "mixed", cipherTestInput, cipherFailureSSE, cipherDelta + cipherEmptyEnd, false, true},
		{"retry done", "mixed", cipherTestInput, cipherFailureSSE, `data: {"type":"response.output_item.done","output_index":0,"item":` + gjson.Get(collaborationCompletedJSON, "output.0").Raw + "}\n\n" + cipherEmptyEnd, false, true},
		{"retry SSE to JSON", "mixed", plain, cipherHTTPError, cipherSuccessSSE, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u := cipherMockResponses(tc.first, tc.last)
			svc := configureCipherTest(t, u, tc.mode)
			body := []byte(tc.request)
			c := newCollaborationTestContext(body, 11)
			SetOpenAIHTTPResponseOwner(c, 9, 11)
			account := newOpenAIRejectedFieldTestAccount()
			account.Extra["openai_passthrough"] = tc.pass
			ctx := context.Background()
			_, err := svc.Forward(ctx, c, account, body)
			recorder, ok := c.MustGet("collaboration_test_recorder").(*httptest.ResponseRecorder)
			require.True(t, ok)
			out := recorder.Body.String()
			var fe *UpstreamFailoverError
			require.NotErrorAs(t, err, &fe)
			bad, e := svc.ValidateOpenAIHTTPResponseOwner(ctx, 7, "resp_before", 9, 11)
			require.NoError(t, e)
			require.False(t, bad)
			if tc.success {
				require.NoError(t, err)
				require.Contains(t, out, "NEW_TASK_OK")
				owner, e := svc.ValidateOpenAIHTTPResponseOwner(ctx, 7, "resp_ok", 9, 11)
				require.NoError(t, e)
				require.True(t, owner)
				if tc.last != "" {
					require.EqualValues(t, 1, svc.settingService.CipherRecoveryStats().Delivered)
				}
			} else {
				require.Error(t, err)
				require.Equal(t, 1, strings.Count(out, "invalid_encrypted_content"), out)
			}
			if tc.last == "" {
				require.Len(t, u.bodies, 1)
			} else {
				require.Len(t, u.bodies, 2)
			}
		})
	}
}

func TestCipherRecoveryOptionalKeyScope(t *testing.T) {
	group, other := int64(7), int64(8)
	key := &APIKey{ID: 22, UserID: 9, GroupID: &group}
	for _, mode := range cipherModes {
		p := &CipherRecoverySettings{Mode: mode, GroupIDs: []int64{group},
			Targets: []CipherRecoveryTarget{{AccountID: 123, Model: "gpt-5", Store: "false"}}}
		require.NoError(t, p.validate(), mode)
		require.Equal(t, mode != "off", p.allows(key), mode)
		for _, invalid := range []*APIKey{
			nil, {ID: 22, UserID: 9}, {ID: 22, UserID: 9, GroupID: &other},
			{UserID: 9, GroupID: &group}, {ID: 22, GroupID: &group},
		} {
			require.False(t, p.allows(invalid), mode)
		}
		p.APIKeyIDs = []int64{11}
		require.False(t, p.allows(key), mode)
		p.APIKeyIDs = []int64{11, 22}
		require.Equal(t, mode != "off", p.allows(key), mode)
		require.False(t, p.allows(&APIKey{ID: 22, UserID: 9, GroupID: &other}), mode)
	}
}

func TestCipherRecoveryGroupWideRetry(t *testing.T) {
	ctx := t.Context()
	u := cipherMockResponses(cipherFailureSSE, cipherSuccessSSE)
	s := configureCipherTest(t, u, "mixed")
	body := []byte(cipherTestInput)
	c := newCollaborationTestContext(body, 22)
	require.False(t, s.ProtectOpenAIHistory(ctx, c))
	settings := s.settingService.GetOpenAICollaborationSettingsCached(ctx)
	settings.CipherRecovery.APIKeyIDs = []int64{}
	require.NoError(t, s.settingService.SetOpenAICollaborationSettings(ctx, settings))
	require.True(t, s.ProtectOpenAIHistory(ctx, c))
	_, err := s.Forward(ctx, c, newOpenAIRejectedFieldTestAccount(), body)
	require.NoError(t, err)
	require.Len(t, u.bodies, 2)
	require.Contains(t, string(u.bodies[0]), "opaque-1")
	require.NotContains(t, string(u.bodies[1]), "opaque-1")
	require.Contains(t, string(u.bodies[1]), "keep-compressed")
	require.EqualValues(t, 1, s.settingService.CipherRecoveryStats().Delivered)
	settings.CipherRecovery.APIKeyIDs = []int64{11}
	require.NoError(t, s.settingService.SetOpenAICollaborationSettings(ctx, settings))
	require.False(t, s.ProtectOpenAIHistory(ctx, c))
}

func TestCipherRecoveryGroupPolicyAndBudget(t *testing.T) {
	s := configureCipherTest(t, &httpUpstreamRecorder{}, "mixed")
	body := []byte(cipherTestInput)
	c := newCollaborationTestContext(body, 11)
	ctx := context.Background()
	account := newOpenAIRejectedFieldTestAccount()
	a := s.beginCipher(ctx, c, account, body)
	noteCollaborationUpstreamAttempt(c)
	a.finish(s.settingService, false)
	group := int64(77)
	c.Set("api_key", &APIKey{ID: 11, UserID: 9, GroupID: &group, Group: &Group{ID: group, Platform: PlatformOpenAI}})
	require.False(t, s.ProtectOpenAIHistory(ctx, c))
	require.Nil(t, s.beginCipher(ctx, c, account, body))
	require.Equal(t, 1, collaborationPriorUpstreamAttempts(c))
}

type cipherDisconnectedWriter struct{ gin.ResponseWriter }

func (w *cipherDisconnectedWriter) Write([]byte) (int, error)       { return 0, io.ErrClosedPipe }
func (w *cipherDisconnectedWriter) WriteString(string) (int, error) { return 0, io.ErrClosedPipe }

func TestCipherRecoverySuppressionRequiresSameDeliveredFailure(t *testing.T) {
	for _, disconnect := range []bool{false, true} {
		last := cipherFailureSSE
		if !disconnect {
			last = strings.Replace(last, `"param":null`, `"param":"input[2].encrypted_content"`, 1)
		}
		u := cipherMockResponses(cipherFailureSSE, last)
		s := configureCipherTest(t, u, "mixed")
		body := []byte(cipherTestInput)
		c := newCollaborationTestContext(body, 11)
		if disconnect {
			c.Writer = &cipherDisconnectedWriter{ResponseWriter: c.Writer}
		}
		_, _ = s.Forward(context.Background(), c, newOpenAIRejectedFieldTestAccount(), body)
		a := currentCipher(c)
		require.Len(t, u.bodies, 2)
		require.False(t, s.settingService.cipherRecovery.suppressed(a.scope, a.fingerprint))
	}
}

type cipherRollbackRepo struct {
	SettingRepository
	reads int
}

func (r *cipherRollbackRepo) GetValue(ctx context.Context, key string) (string, error) {
	if key == SettingKeyOpenAICollaborationSettings {
		r.reads++
		if r.reads >= 2 {
			return "{}", nil
		}
	}
	return r.SettingRepository.GetValue(ctx, key)
}

func TestCipherRecoveryShutdownKeepsFailure(t *testing.T) {
	for _, first := range []string{cipherHTTPError, cipherFailureSSE} {
		u := cipherMockResponses(first, cipherSuccessSSE)
		s := configureCipherTest(t, u, "mixed")
		s.settingService.settingRepo = &cipherRollbackRepo{SettingRepository: s.settingService.settingRepo}
		body := []byte(cipherTestInput)
		c := newCollaborationTestContext(body, 11)
		_, err := s.Forward(context.Background(), c, newOpenAIRejectedFieldTestAccount(), body)
		require.Error(t, err)
		require.Len(t, u.bodies, 1)
		recorder, ok := c.MustGet("collaboration_test_recorder").(*httptest.ResponseRecorder)
		require.True(t, ok)
		require.Contains(t, recorder.Body.String(), "invalid_encrypted_content")
		require.Zero(t, s.settingService.CipherRecoveryStats().Retries)
	}
}

func TestCipherRecoveryBindingRequiresVisibleConsistentTerminal(t *testing.T) {
	for _, last := range []string{
		"data: " + `{"type":"response.created","response":{"id":"resp_stale"}}` + "\n\n" + cipherSuccessSSE,
		strings.ReplaceAll(collaborationCompletedJSON, "NEW_TASK_OK", "   "),
	} {
		body := []byte(strings.Replace(cipherTestInput, `"stream":true`, `"stream":false`, 1))
		if strings.HasPrefix(last, "data:") {
			body = []byte(cipherTestInput)
		}
		u := cipherMockResponses(cipherHTTPError, last)
		s := configureCipherTest(t, u, "mixed")
		c := newCollaborationTestContext(body, 11)
		SetOpenAIHTTPResponseOwner(c, 9, 11)
		ctx := context.Background()
		_, _ = s.Forward(ctx, c, newOpenAIRejectedFieldTestAccount(), body)
		require.Len(t, u.bodies, 2)
		require.Zero(t, s.settingService.CipherRecoveryStats().Delivered)
		for _, id := range []string{"resp_ok", "resp_stale"} {
			ok, err := s.ValidateOpenAIHTTPResponseOwner(ctx, 7, id, 9, 11)
			require.NoError(t, err)
			require.False(t, ok)
		}
	}
}
func TestCipherRecoveryObserveEvidence(t *testing.T) {
	for _, tc := range []struct {
		body, first, want string
		sends             int
	}{
		{cipherTestInput, cipherDelta + cipherFailureSSE, "output_or_unknown", 1},
		{collaborationMixedRequest, collaborationFailedJSON, "legacy", 2},
	} {
		body := []byte(tc.body)
		u := cipherMockResponses(tc.first, collaborationCompletedJSON)
		s := configureCipherTest(t, u, "observe")
		_, _ = s.Forward(context.Background(), newCollaborationTestContext(body, 11), newOpenAIRejectedFieldTestAccount(), body)
		require.Len(t, u.bodies, tc.sends)
		stats := s.settingService.CipherRecoveryStats()
		require.NotNil(t, stats)
		require.EqualValues(t, 1, stats.Decisions[tc.want])
	}
}

func TestCipherRecoveryTargetInvalidation(t *testing.T) {
	for _, change := range []string{"address", "channel", "version", "unverified", "proxy"} {
		t.Run(change, func(t *testing.T) {
			ctx := context.Background()
			u := cipherMockResponses(cipherHTTPError, collaborationCompletedJSON)
			s := configureCipherTest(t, u, "mixed")
			a := newOpenAIRejectedFieldTestAccount()
			p := s.settingService.GetOpenAICollaborationSettingsCached(ctx)
			switch change {
			case "address":
				a.Credentials["base_url"] = "https://other.example"
			case "proxy":
				id := int64(27)
				a.ProxyID = &id
				a.Proxy = &Proxy{ID: id, Host: "localhost", Port: 1234, Protocol: "http"}
			case "channel":
				routes, ok := s.settingService.cipherChannels.(*cipherTestRoutes)
				require.True(t, ok)
				routes.channel = 88
			default:
				target := &p.CipherRecovery.Targets[0]
				target.Route = "old-adapter"
				if change == "unverified" {
					target.Route = ""
				}
				encoded, err := json.Marshal(p)
				require.NoError(t, err)
				require.NoError(t, s.settingService.settingRepo.Set(ctx, SettingKeyOpenAICollaborationSettings, string(encoded)))
				target.Route = cipherRoute(a)
				require.NoError(t, s.settingService.SetOpenAICollaborationSettings(ctx, p))
			}
			body := []byte(cipherTestInput)
			_, err := s.Forward(ctx, newCollaborationTestContext(body, 11), a, body)
			require.Error(t, err)
			require.Len(t, u.bodies, 1)
			require.Contains(t, string(u.bodies[0]), "opaque-1")
		})
	}
}

func TestCipherRecoveryStatsPolicyWindow(t *testing.T) {
	ctx := context.Background()
	s := configureCipherTest(t, &httpUpstreamRecorder{}, "mixed").settingService
	r := &s.cipherRecovery
	old := r.currentWindow()
	r.decision(old, "single", true)
	require.EqualValues(t, 1, s.CipherRecoveryStats().Eligible)
	p := s.GetOpenAICollaborationSettingsCached(ctx)
	require.NoError(t, s.SetOpenAICollaborationSettings(ctx, p))
	require.NotNil(t, s.CipherRecoveryStats())
	p.CipherRecovery.Mode = "protect"
	require.NoError(t, s.SetOpenAICollaborationSettings(ctx, p))
	r.decision(old, "mixed", true)
	require.Nil(t, s.CipherRecoveryStats())
	require.ErrorIs(t, s.SetOpenAICollaborationSettings(WithCollaborationRevision(ctx, "expired"), p), ErrCollaborationChanged)
}
