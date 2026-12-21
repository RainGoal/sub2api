package service

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	coderws "github.com/coder/websocket"
	"github.com/stretchr/testify/require"
)

type timeoutDispatchStore struct {
	TimeoutStore
	policy          TimeoutPolicy
	blocked         map[int64]bool
	batches, checks int
	events          []TimeoutEvent
}

func (s *timeoutDispatchStore) Policy(_ context.Context, id int64) (TimeoutPolicy, error) {
	p := s.policy
	p.GroupID = id
	return p, nil
}
func (s *timeoutDispatchStore) Blocked(_ context.Context, group, id int64) (bool, error) {
	s.checks++
	return group == 7 && s.blocked[id], nil
}
func (s *timeoutDispatchStore) BlockedAccounts(_ context.Context, group int64) (map[int64]bool, error) {
	s.batches++
	if group != 7 {
		return nil, nil
	}
	return s.blocked, nil
}
func (s *timeoutDispatchStore) Record(_ context.Context, e TimeoutEvent) (*TimeoutRecord, error) {
	s.events = append(s.events, e)
	return nil, nil
}
func newDispatchTimeout() (*TimeoutService, *timeoutDispatchStore) {
	p := DefaultTimeoutPolicy(7)
	p.Enabled = true
	p.Revision = 4
	p.TimeoutSeconds = 1
	p.MaxSwitches = 2
	st := &timeoutDispatchStore{policy: p}
	return &TimeoutService{store: st}, st
}

func TestGroupTimeoutDispatchBatchAndRecheck(t *testing.T) {
	svc, st := newDispatchTimeout()
	st.blocked = map[int64]bool{10: true}
	a := []Account{{ID: 10}, {ID: 11}, {ID: 12}}
	g := int64(7)
	ctx := context.Background()
	got := filterTimeoutAccounts(ctx, svc, &g, a)
	require.Equal(t, a[1:], got)
	require.Equal(t, int64(10), a[0].ID)
	require.Equal(t, 1, st.batches)
	require.Zero(t, st.checks)
	g = 8
	require.Equal(t, a, filterTimeoutAccounts(ctx, svc, &g, a))
	sel := &AccountSelectionResult{iqDispatchGroupID: 7, timeoutDispatch: svc}
	ctx = sel.DispatchContext(ctx)
	st.blocked[11] = true
	require.Error(t, checkSelectedTimeout(ctx, 11))
	require.NoError(t, checkTimeoutDispatch(ctx, svc, 8, 11))
	gw := &OpenAIGatewayService{timeoutService: svc}
	require.Error(t, gw.checkWSDispatch(ctx, 11, 7))
	require.NoError(t, gw.checkWSDispatch(ctx, 11, 8))
}

func TestGroupTimeoutPreludeRoutes(t *testing.T) {
	for _, route := range []string{"forward", "passthrough", "bridge"} {
		t.Run(route, func(t *testing.T) {
			reader, writer := io.Pipe()
			defer func() { _ = reader.Close() }()
			defer func() { _ = writer.Close() }()
			response := collaborationTestResponse(200, "", true)
			response.Body = reader
			svc := configureCollaborationTestService(t, &httpUpstreamRecorder{responses: []*http.Response{response}}, false)
			ts, st := newDispatchTimeout()
			svc.timeoutService = ts
			svc.cfg.Gateway.OpenAIFirstOutputTimeoutSeconds = 60
			account := newOpenAIRejectedFieldTestAccount()
			account.Extra["openai_passthrough"] = route == "passthrough"
			body := []byte(blankStreamRouteRequest)
			go func() {
				_, _ = io.WriteString(writer, collaborationProbeWhitespacePrelude)
				for {
					if _, err := io.WriteString(writer, ": ping\n\n"); err != nil {
						return
					}
					time.Sleep(30 * time.Millisecond)
				}
			}()
			_, output, err := forwardCollaborationProviderTest(t, svc, newCollaborationTestContext(body, 11), account, body, route, 1)
			var fail *UpstreamFailoverError
			require.ErrorAs(t, err, &fail)
			require.True(t, fail.IsGroupTimeout())
			require.True(t, fail.ShouldRetryNextAccount())
			require.False(t, fail.ShouldReportAccountScheduleFailure())
			require.Empty(t, output)
			require.Len(t, st.events, 1)
			require.Equal(t, "semantic_output", st.events[0].Phase)
			require.Equal(t, int64(7), st.events[0].GroupID)
		})
	}
}

func TestGroupTimeoutUnsafeAndBudget(t *testing.T) {
	body := []byte(`{"model":"gpt-5","reasoning":{"effort":"high"},"tools":[{"type":"web_search"}]}`)
	for _, tc := range []struct {
		name                string
		turn, short, cancel bool
		want                string
	}{
		{"hosted", false, false, false, "timeout"},
		{"later WS turn", true, false, false, "timeout"},
		{"shortened last attempt", false, true, false, "blocked"},
		{"canceled", false, false, true, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ts, st := newDispatchTimeout()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			wire := body
			if tc.turn {
				wire = []byte(blankStreamRouteRequest)
			}
			_, a := beginTimeoutAttempt(ctx, newCollaborationTestContext(wire, 11), ts, &Account{ID: 5}, wire, tc.turn)
			if tc.short {
				a.request.deadline = time.Now().Add(time.Second)
			}
			require.NoError(t, a.start())
			if !tc.short && !tc.turn {
				require.Equal(t, 120*time.Second, a.deadline.Sub(a.event.At))
			}
			if tc.cancel {
				cancel()
			}
			err := a.expired("semantic_output", true)
			if tc.cancel {
				require.ErrorIs(t, err, context.Canceled)
				require.Empty(t, st.events)
				return
			}
			var fail *UpstreamFailoverError
			require.ErrorAs(t, err, &fail)
			require.False(t, fail.ShouldRetryNextAccount())
			require.False(t, fail.ShouldReportAccountScheduleFailure())
			require.Len(t, st.events, 1)
			require.Equal(t, tc.want, st.events[0].Kind)
		})
	}
}

func TestGroupTimeoutMultipleSwitches(t *testing.T) {
	ts, st := newDispatchTimeout()
	body := []byte(blankStreamRouteRequest)
	c := newCollaborationTestContext(body, 11)
	for i := int64(1); i <= 3; i++ {
		_, a := beginTimeoutAttempt(context.Background(), c, ts, &Account{ID: i}, body, false)
		require.NoError(t, a.start())
		var e *UpstreamFailoverError
		require.ErrorAs(t, a.expired("response_headers", true), &e)
		require.Equal(t, i < 3, e.ShouldRetryNextAccount())
		require.False(t, e.ShouldReportAccountScheduleFailure())
	}
	require.Len(t, st.events, 5)
	for i, e := range st.events {
		require.Equal(t, st.events[0].RequestID, e.RequestID)
		require.Equal(t, int64(4), e.Revision)
		require.Equal(t, int64(i/2+1), e.AttemptID)
		if i%2 == 1 {
			require.Equal(t, "switch", e.Kind)
			require.Equal(t, e.AccountID+1, e.NextAccountID)
		}
	}
}

func TestGroupTimeoutPassthroughWS(t *testing.T) {
	for _, later := range []bool{false, true} {
		t.Run(map[bool]string{false: "first", true: "second"}[later], func(t *testing.T) {
			ts, store := newDispatchTimeout()
			up := newStagedPassthroughConn()
			cfg := passthroughLifecycleConfig()
			cfg.Gateway.OpenAIFirstOutputTimeoutSeconds = 60
			cfg.Gateway.OpenAIWS.ReadTimeoutSeconds = 10
			svc := newPassthroughLifecycleService(cfg, up)
			svc.timeoutService = ts
			ctx, cancel := context.WithTimeout(context.WithValue(context.Background(), iqDispatchGroupKey{}, int64(7)), 5*time.Second)
			defer cancel()
			server, errs := startPassthroughLifecycleServer(t, ctx, svc, passthroughLifecycleAccount())
			defer server.Close()
			client := dialPassthroughLifecycleClient(t, server)
			defer func() { _ = client.CloseNow() }()
			requirePassthroughUpstreamWrite(t, up, 2*time.Second)
			if later {
				up.Send(`{"type":"response.completed","response":{"id":"resp_1","model":"gpt-5.1","usage":{"input_tokens":1,"output_tokens":1}}}`)
				_, err := readPassthroughLifecycleFrame(t, client, 2*time.Second)
				require.NoError(t, err)
				require.NoError(t, client.Write(ctx, coderws.MessageText, []byte(`{"type":"response.create","model":"gpt-5.1","previous_response_id":"resp_1"}`)))
				requirePassthroughUpstreamWrite(t, up, 2*time.Second)
			}
			up.Send(`{"type":"response.created","response":{"id":"resp_2","model":"gpt-5.1"}}`)
			if later {
				_, err := readPassthroughLifecycleFrame(t, client, 3*time.Second)
				var closed coderws.CloseError
				require.ErrorAs(t, err, &closed)
				require.Equal(t, coderws.StatusGoingAway, closed.Code)
			}
			select {
			case err := <-errs:
				var fail *UpstreamFailoverError
				require.ErrorAs(t, err, &fail)
				require.True(t, fail.IsGroupTimeout())
				require.Equal(t, !later, fail.ShouldRetryNextAccount())
				require.False(t, fail.ShouldReportAccountScheduleFailure())
				require.NotEmpty(t, store.events)
				require.Equal(t, "timeout", store.events[len(store.events)-1].Kind)
				if later {
					require.Len(t, store.events, 2)
					require.Equal(t, "success", store.events[0].Kind)
					require.NotEqual(t, store.events[0].RequestID, store.events[1].RequestID)
				}
			case <-ctx.Done():
				t.Fatal("group first output deadline ignored")
			}
		})
	}
}

func TestGroupTimeoutStopsAtSemanticOutput(t *testing.T) {
	for _, frame := range []string{
		`{"type":"response.reasoning.delta","delta":"r"}`,
		`{"type":"response.output_item.added","item":{"type":"function_call","arguments":""}}`,
		`{"type":"response.output_text.delta","delta":"yes"}`,
		`{"type":"response.output_text.delta","delta":" ","audio":"audio"}`,
		`{"choices":[{"delta":{"tool_calls":[{}]}}]}`,
	} {
		require.False(t, timeoutPrelude("", []byte(frame)), frame)
	}
	ts, st := newDispatchTimeout()
	body := []byte(blankStreamRouteRequest)
	ctx, _ := beginTimeoutAttempt(context.Background(), newCollaborationTestContext(body, 11), ts, &Account{ID: 1}, body, false)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://example.test", strings.NewReader(string(body)))
	require.NoError(t, err)
	reader, writer := io.Pipe()
	defer func() { _ = writer.Close() }()
	data := ": ping\n\ndata: " + `{"type":"response.output_text.delta","delta":"answer"}` + "\n\n"
	go func() { _, _ = io.WriteString(writer, data) }()
	resp, err := timeoutHTTP(req, ts, 1, func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: reader}, nil
	})
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	got := make([]byte, len(data))
	_, err = io.ReadFull(resp.Body, got)
	require.NoError(t, err)
	require.Equal(t, data, string(got))
	require.Empty(t, st.events)
}
