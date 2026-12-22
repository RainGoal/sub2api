package service

import (
	"bytes"
	"context"
	"expvar"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func replayBody(n int, extra string) []byte {
	const prefix = `{"model":"gpt-5","input":"`
	suffix := `"` + extra + "}"
	data := bytes.Repeat([]byte{'a'}, n)
	copy(data, prefix)
	copy(data[n-len(suffix):], suffix)
	return data
}

func TestTimeoutReplayJSON(t *testing.T) {
	for _, tc := range []struct{ body, risk string }{
		{`{"input":[{"role":"user","content":[{"type":"input_image","image_url":"data:image/png;base64,AA"}]}],"tools":[{"type":"namespace","children":[{"type":"custom"}]}]}`, ""},
		{`{"input":[{"type":"additional_tools","additional_tools":[{"type":"function","parameters":{"type":"object","properties":{"file_id":{}}}}]}],"background":false}`, ""},
		{`{"input":[{"type":"additional_tools","tools":[{"type":"namespace","tools":[{"type":"mcp"}]}]}]}`, "hosted_tool"},
		{`{"tools":[{"type":"mystery"}]}`, "unknown_tool"},
		{`{"input":[{"type":"item_reference","id":"x"}]}`, "stateful_context"},
		{`{"input":[{"content":[{"type":"input_file","file_id":"x"}]}]}`, "stateful_context"},
		{`{"previous_response_id":"resp"}`, "stateful_context"},
		{`{"web_search_options":{}}`, "stateful_context"},
		{`{"conversation":"x"}`, "stateful_context"},
		{`{"tool_choice":{"type":"web_search"}}`, "hosted_tool"},
		{`{"tools":[],"t\u006fols":[]}`, "ambiguous_json"},
		{`{"input":[{"content":[{"type":"input_text","type":"input_text"}]}]}`, "ambiguous_json"},
		{`{"tools":[{"type":"namespace","children":{}}]}`, "ambiguous_json"},
		{`{"tools":[{"type":"function","tools":[]}]}`, "ambiguous_json"},
		{`{}{}`, "ambiguous_json"}, {`{"input":[`, "ambiguous_json"}, {"", "body_unavailable"},
	} {
		require.Equal(t, tc.risk, timeoutReplayRisk([]byte(tc.body)), tc.body)
	}
	deep := `{"tools":[` + strings.Repeat(`{"type":"namespace","children":[`, 70) + `{"type":"custom"}` + strings.Repeat("]}", 71)
	require.Equal(t, "ambiguous_json", timeoutReplayRisk([]byte(deep)))
	long := `{"input":[` + strings.Repeat(`{"type":"input_text","text":"ok"},`, 5000) + `{"type":"item_reference"}]}`
	require.Equal(t, "stateful_context", timeoutReplayRisk([]byte(long)))
}

func TestTimeoutReplayPrelude(t *testing.T) {
	for _, safe := range []string{"", ": ping\n\n", ": keepalive\r\n\r\n", "data: {\"type\":\"ping\"}\n\n",
		"event: response.created\ndata: {\"response\":{\"status\":\"in_progress\",\"output\":[],\"usage\":null}}\n\n"} {
		require.True(t, replaySafePrelude([]byte(safe)), safe)
	}
	for _, unsafe := range []string{"  ", "\n\n", ": ping\n", "data: {", "data: [DONE]\n\n",
		"event: unknown\ndata: {\"type\":\"ping\"}\n\n",
		"data: {\"type\":\"response.created\",\"response\":{\"usage\":{\"input_tokens\":1}}}\n\n",
		"data: {\"type\":\"response.created\",\"response\":{\"output\":[{\"type\":\"function_call\"}]}}\n\n",
		"data: {\"type\":\"response.output_text.delta\",\"delta\":\"abc\"}\n\n",
		": ping\n\ndata: {\"type\":\"response.completed\"}\n"} {
		require.False(t, replaySafePrelude([]byte(unsafe)), unsafe)
	}
}

type replayFixture struct {
	*testing.T
	svc    *TimeoutService
	store  *timeoutDispatchStore
	ctx    context.Context
	c      *gin.Context
	replay *ResponsesTimeoutReplay
	calls  int
}

func newReplayFixture(t *testing.T, body []byte, mode string, budget int64) *replayFixture {
	t.Helper()
	svc, store := newDispatchTimeout()
	store.policy.LargeRequestReplayMode = mode
	store.policy.MaxSwitches = 1
	ctx, release := httputil.WithRequestBodyMemoryBudget(t.Context(), httputil.NewBodyMemoryBudget(budget))
	t.Cleanup(release)
	c := newCollaborationTestContext(nil, 11)
	c.Request = c.Request.WithContext(ctx)
	SetOpenAIClientTransport(c, OpenAIClientTransportHTTP)
	r := NewResponsesTimeoutReplay(body)
	t.Cleanup(r.Close)
	return &replayFixture{T: t, svc: svc, store: store, ctx: ctx, c: c, replay: r}
}

func (f *replayFixture) attempt(id int64, input []byte) (context.Context, *timeoutAttempt, error) {
	account := &Account{ID: id, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
	ctx, a := beginTimeoutAttempt(f.ctx, f.c, f.svc, account, input, false)
	return ctx, a, f.replay.bind(a, f.c, account, input, true)
}

func (f *replayFixture) send(id int64, input, body []byte, plugin, expire bool) error {
	ctx, a, err := f.attempt(id, input)
	if err != nil {
		return err
	}
	req, err := newResponsesJSONRequest(ctx, openaiPlatformAPIURL, body, "native")
	require.NoError(f, err)
	resp, err := timeoutHTTPRoute(req, f.svc, id, plugin, func(*http.Request) (*http.Response, error) {
		f.calls++
		if expire {
			// Simulate return at the header deadline without sleeping per case.
			a.event.At = time.Now().Add(-2 * time.Second)
			a.deadline = a.event.At.Add(time.Second)
			return nil, context.DeadlineExceeded
		}
		return collaborationTestResponse(200, collaborationCompletedJSON, false), nil
	})
	if err == nil {
		require.NoError(f, resp.Body.Close())
		a.success(true, nil)
	}
	return err
}

func expectReplay(t *testing.T, err error, retry bool) {
	t.Helper()
	var fail *UpstreamFailoverError
	require.ErrorAs(t, err, &fail)
	require.True(t, fail.IsGroupTimeout())
	require.Equal(t, retry, fail.ShouldRetryNextAccount())
	require.False(t, fail.ShouldReportAccountScheduleFailure())
}

func TestTimeoutReplayBoundary(t *testing.T) {
	require.Equal(t, 8<<20, openAIFirstOutputStageMaxBytes)
	for _, n := range []int{8<<20 - 1, 8 << 20, 8<<20 + 1, 10690203, 40 << 20} {
		body := replayBody(n, "")
		for _, mode := range []string{"legacy", "observe", "enabled"} {
			t.Run(fmt.Sprintf("%d/%s", n, mode), func(t *testing.T) {
				f := newReplayFixture(t, body, mode, 256<<20)
				small := []byte(`{"model":"gpt-5","input":"ok"}`)
				retry := n <= 8<<20 || mode == "enabled"
				expectReplay(t, f.send(1, small, body, false, true), retry)
				require.Equal(t, 1, f.calls)
				require.Equal(t, n > 8<<20 && retry, f.replay.Active())
				require.Equal(t, retry, GroupTimeoutPending(f.c))
				if !retry {
					require.Equal(t, "unsafe_replay", f.store.events[0].Reason)
					return
				}
				require.NoError(t, f.send(2, small, body, false, false))
				require.Equal(t, 2, f.calls)
				var kinds []string
				for _, e := range f.store.events {
					kinds = append(kinds, e.Kind)
				}
				require.Equal(t, []string{"timeout", "switch", "success", "saved"}, kinds)
				require.Equal(t, int64(2), f.store.events[1].NextAccountID)
			})
		}
	}
}

func TestTimeoutReplayGuards(t *testing.T) {
	good := replayBody(8<<20+128, "")
	small := []byte(`{"model":"gpt-5","input":"ok"}`)
	unsafe := replayBody(len(good), `,"tools":[{"type":"web_search"}]`)
	for _, which := range []string{"original", "attempt", "final", "plugin", "disabled budget", "scan budget", "rebuild budget", "gateway limit"} {
		t.Run(which, func(t *testing.T) {
			orig, input, wire, budget := good, small, good, int64(128<<20)
			switch which {
			case "original":
				orig = unsafe
			case "attempt":
				input = unsafe
			case "final":
				wire = unsafe
			case "disabled budget":
				budget = 0
			case "scan budget":
				budget = 1024
			case "rebuild budget":
				budget = 2 << 20
			}
			f := newReplayFixture(t, orig, "enabled", budget)
			if which == "gateway limit" {
				ctx, a, err := f.attempt(1, small)
				require.NoError(t, err)
				a.canSwitch = false
				req, err := newResponsesJSONRequest(ctx, openaiPlatformAPIURL, good, "native")
				require.NoError(t, err)
				w := a.inspectWire(req, false)
				require.NoError(t, a.start())
				expectReplay(t, a.expiredWire("response_headers", true, w, true), false)
			} else {
				expectReplay(t, f.send(1, input, wire, which == "plugin", true), false)
				require.Equal(t, 1, f.calls)
			}
			require.False(t, f.replay.Active())
			require.False(t, largeReplayBusy.Load())
		})
	}
	for _, which := range []string{"B rewritten", "B input", "B plugin", "B smaller", "B blocked", "disabled", "read failure", "revision", "group", "route", "budget", "same account", "second timeout", "canceled"} {
		t.Run(which, func(t *testing.T) {
			f := newReplayFixture(t, good, "enabled", 128<<20)
			expectReplay(t, f.send(1, small, good, false, true), true)
			input, wire, id := small, good, int64(2)
			switch which {
			case "B rewritten":
				wire = unsafe
			case "B input":
				input = unsafe
			case "B smaller":
				wire = []byte(`{"input":[{"type":"item_reference","id":"r"}]}`)
			case "B blocked":
				f.store.blocked = map[int64]bool{2: true}
			case "disabled":
				f.store.policy.Enabled = false
			case "read failure":
				f.svc.store = nil
			case "revision":
				f.store.policy.Revision++
			case "group":
				f.ctx = context.WithValue(f.ctx, iqDispatchGroupKey{}, int64(8))
			case "route":
				SetOpenAIClientTransport(f.c, OpenAIClientTransportWS)
			case "budget":
				f.replay.request.deadline = time.Now().Add(-time.Second)
			case "same account":
				id = 1
			case "canceled":
				ctx, cancel := context.WithCancel(f.ctx)
				f.ctx = ctx
				cancel()
			}
			expectReplay(t, f.send(id, input, wire, which == "B plugin", true), false)
			if which == "second timeout" {
				require.Equal(t, 2, f.calls)
				require.Len(t, f.store.events, 3)
				require.Equal(t, "timeout", f.store.events[2].Kind)
			} else {
				require.Equal(t, 1, f.calls)
				require.Len(t, f.store.events, 1)
			}
			f.replay.Close()
			require.False(t, largeReplayBusy.Load())
			require.NoError(t, httputil.ReserveRequestBodyMemory(f.ctx, 128<<20))
		})
	}
}

func TestTimeoutReplayResourceRelease(t *testing.T) {
	body := replayBody(8<<20+1, "")
	input := []byte(`{"model":"gpt-5"}`)
	f := newReplayFixture(t, body, "enabled", 128<<20)
	expectReplay(t, f.send(1, input, body, false, true), true)
	g := newReplayFixture(t, body, "enabled", 128<<20)
	g.ctx = context.WithValue(g.ctx, iqDispatchGroupKey{}, int64(8))
	expectReplay(t, g.send(11, input, body, false, true), false)
	require.False(t, g.replay.Active())
	recordTimeoutNoCandidate(f.c, f.svc)
	require.Equal(t, "no_candidates", f.store.events[1].Reason)
	f.replay.Close()
	f.replay.Close()
	require.False(t, largeReplayBusy.Load())
	require.NoError(t, httputil.ReserveRequestBodyMemory(f.ctx, 128<<20))
}

func TestTimeoutReplayConcurrentGroups(t *testing.T) {
	body := replayBody(8<<20+1, "")
	input := []byte(`{"model":"gpt-5"}`)
	start := make(chan struct{})
	done := make(chan bool, 4)
	for i := int64(1); i <= 4; i++ {
		f := newReplayFixture(t, body, "enabled", 128<<20)
		f.ctx = context.WithValue(f.ctx, iqDispatchGroupKey{}, i)
		ctx, a, err := f.attempt(i, input)
		require.NoError(t, err)
		req, err := newResponsesJSONRequest(ctx, openaiPlatformAPIURL, body, "native")
		require.NoError(t, err)
		wire := a.inspectWire(req, false)
		require.NoError(t, a.start())
		go func() {
			<-start
			_ = a.expiredWire("response_headers", true, wire, true)
			done <- f.replay.Active()
		}()
	}
	close(start)
	n := 0
	for range 4 {
		if <-done {
			n++
		}
	}
	require.Equal(t, 1, n)
}

type unavailableReplayPolicy struct{ *timeoutDispatchStore }

func (*unavailableReplayPolicy) Policy(context.Context, int64) (TimeoutPolicy, error) {
	return TimeoutPolicy{}, context.DeadlineExceeded
}

func TestTimeoutReplayFinalRecheck(t *testing.T) {
	body := replayBody(8<<20+1, "")
	small := []byte(`{"model":"gpt-5","input":"ok"}`)
	for _, change := range []string{"revision", "mode", "read error", "missing GetBody", "changed GetBody", "read failed", "encoding", "canceled"} {
		t.Run(change, func(t *testing.T) {
			f := newReplayFixture(t, body, "enabled", 128<<20)
			expectReplay(t, f.send(1, small, body, false, true), true)
			client, cancel := context.WithCancel(f.ctx)
			defer cancel()
			f.ctx = client
			ctx, _, err := f.attempt(2, small)
			require.NoError(t, err)
			req, err := newResponsesJSONRequest(ctx, openaiPlatformAPIURL, small, "native")
			require.NoError(t, err)
			switch change {
			case "revision":
				f.store.policy.Revision++
			case "mode":
				f.store.policy.LargeRequestReplayMode = TimeoutReplayLegacy
			case "read error":
				f.svc.store = &unavailableReplayPolicy{f.store}
			case "missing GetBody":
				req.GetBody = nil
			case "changed GetBody":
				req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(bytes.Clone(small))), nil }
			case "read failed":
				req.GetBody = func() (io.ReadCloser, error) { return nil, io.ErrUnexpectedEOF }
			case "encoding":
				req.Header.Set("Content-Encoding", "gzip")
			case "canceled":
				cancel()
			}
			_, err = timeoutHTTP(req, f.svc, 2, func(*http.Request) (*http.Response, error) {
				t.Fatal("blocked replay was sent")
				return nil, nil
			})
			expectReplay(t, err, false)
			require.Len(t, f.store.events, 1)
		})
	}
}

func TestTimeoutReplayObserveHasNoRetryReservation(t *testing.T) {
	body := replayBody(8<<20+1, "")
	f := newReplayFixture(t, body, "observe", 1<<20)
	const metric = "observe.response_headers.timeout.size_only"
	before, _ := largeReplayStats.Get(metric).(*expvar.Int)
	previous := int64(0)
	if before != nil {
		previous = before.Value()
	}
	expectReplay(t, f.send(1, body, body, false, true), false)
	after, ok := largeReplayStats.Get(metric).(*expvar.Int)
	require.True(t, ok)
	require.Equal(t, previous+1, after.Value())
	require.False(t, largeReplayBusy.Load())
	require.NoError(t, httputil.ReserveRequestBodyMemory(f.ctx, 1<<20))
}

func TestTimeoutReplayRouting(t *testing.T) {
	for _, route := range []string{"native", "passthrough"} {
		t.Run(route, func(t *testing.T) {
			body := replayBody(8<<20+512, "")
			f := newReplayFixture(t, body, "enabled", 256<<20)
			reader, writer := io.Pipe()
			defer func() { _ = writer.Close() }()
			go func() { _, _ = io.WriteString(writer, ": ping\n\n") }()
			first := collaborationTestResponse(200, "", true)
			first.Body = reader
			up := &httpUpstreamRecorder{responses: []*http.Response{first, collaborationTestResponse(200, collaborationCompletedJSON, false)}}
			svc := configureCollaborationTestService(t, up, false)
			svc.timeoutService = f.svc
			a, b := newOpenAIRejectedFieldTestAccount(), newOpenAIRejectedFieldTestAccount()
			a.Extra["openai_passthrough"] = route == "passthrough"
			b.ID++
			b.Credentials["api_key"] = "sk-test-second"
			result, err := svc.ForwardResponses(f.ctx, f.c, a, body, f.replay, true)
			require.Nil(t, result)
			expectReplay(t, err, true)
			require.True(t, f.replay.Active())
			result, err = svc.ForwardResponses(f.ctx, f.c, b, body, f.replay, false)
			require.NoError(t, err)
			require.NotNil(t, result)
			require.Len(t, up.requests, 2)
			require.NotEqual(t, up.requests[0].Header.Get("Authorization"), up.requests[1].Header.Get("Authorization"))
			require.Equal(t, "semantic_output", f.store.events[0].Phase)
			require.Equal(t, "saved", f.store.events[len(f.store.events)-1].Kind)
			recorder, ok := f.c.MustGet("collaboration_test_recorder").(*httptest.ResponseRecorder)
			require.True(t, ok)
			require.Equal(t, 1, strings.Count(recorder.Body.String(), `"usage"`))
		})
	}
}

func TestTimeoutReplayWireView(t *testing.T) {
	body := replayBody(8<<20+512, `,"client_metadata":{"`+responsesLiteWSMetadataKey+`":"true"}`)
	body = bytes.Replace(body, []byte("gpt-5"), []byte("gpt-5.5"), 1)
	req, err := newResponsesJSONRequest(t.Context(), chatgptCodexURL, body, "passthrough")
	require.NoError(t, err)
	acct := &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth, Extra: map[string]any{"codex_request_compression": true}}
	require.NoError(t, applyMappedGPT55LiteCompatibility(req, acct, body))
	a := &timeoutAttempt{replay: NewResponsesTimeoutReplay(body)}
	w := a.inspectWire(req, false)
	require.Greater(t, w.size, 8<<20)
	require.Less(t, w.size, len(body))
	require.False(t, bytes.Contains(w.json, []byte(responsesLiteWSMetadataKey)))
	require.NoError(t, applyCodexRequestCompression(req, acct))
	require.Less(t, req.ContentLength, int64(8<<20))
	require.Nil(t, responsesJSONView(req))
	require.Empty(t, timeoutReplayRisk(w.json))
	req, err = newResponsesJSONRequest(t.Context(), openaiPlatformAPIURL, body, "native")
	require.NoError(t, err)
	req.Body = io.NopCloser(bytes.NewReader(bytes.Clone(body)))
	require.Nil(t, responsesJSONView(req))
	a.unsafe = false
	require.Equal(t, "fallback_too_large", a.inspectWire(req, false).reason)
	require.True(t, a.unsafe)
}

func BenchmarkTimeoutReplayScan(b *testing.B) {
	b.Run("100000_items", func(b *testing.B) {
		body := append([]byte(`{"input":[`), bytes.Repeat([]byte(`{"type":"input_text","text":"ok"},`), 100000)...)
		body = append(body, []byte(`{"type":"input_text","text":"ok"}]}`)...)
		b.ReportAllocs()
		b.SetBytes(int64(len(body)))
		for b.Loop() {
			if risk := timeoutReplayRisk(body); risk != "" {
				b.Fatal(risk)
			}
		}
	})
	for _, size := range []int{10690203, 40 << 20} {
		body := replayBody(size, "")
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(body)))
			for b.Loop() {
				if risk := timeoutReplayRisk(body); risk != "" {
					b.Fatal(risk)
				}
			}
		})
	}
}
