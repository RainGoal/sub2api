//go:build unit

package handler

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

type groupTimeoutHandlerStore struct {
	service.TimeoutStore
	policy service.TimeoutPolicy
	events []service.TimeoutEvent
}

func (s *groupTimeoutHandlerStore) Due(context.Context, int) ([]int64, error) { return nil, nil }
func (s *groupTimeoutHandlerStore) Policy(_ context.Context, id int64) (service.TimeoutPolicy, error) {
	if id != s.policy.GroupID {
		return service.DefaultTimeoutPolicy(id), nil
	}
	return s.policy, nil
}
func (s *groupTimeoutHandlerStore) Blocked(context.Context, int64, int64) (bool, error) {
	return false, nil
}
func (s *groupTimeoutHandlerStore) Record(_ context.Context, e service.TimeoutEvent) (*service.TimeoutRecord, error) {
	s.events = append(s.events, e)
	return nil, nil
}

type groupTimeoutHandlerUpstream struct {
	service.HTTPUpstream
	ids   []int64
	stall bool
}

func (u *groupTimeoutHandlerUpstream) Do(req *http.Request, _ string, id int64, _ int) (*http.Response, error) {
	u.ids = append(u.ids, id)
	if len(u.ids) == 1 || u.stall {
		select {
		case <-req.Context().Done():
			return nil, req.Context().Err()
		case <-time.After(3 * time.Second):
			return nil, context.DeadlineExceeded
		}
	}
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(
		"data: " + `{"type":"response.completed","response":{"id":"resp_group_ok","status":"completed","model":"gpt-5.1","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":1,"output_tokens":1}}}` + "\n\n"))}, nil
}
func TestGroupTimeoutResponsesHandler(t *testing.T) {
	for _, tc := range []struct {
		name        string
		maxSwitches int
		stall       bool
		wantIDs     []int64
		wantKinds   []string
	}{
		{"disabled switching", 0, false, []int64{1}, []string{"timeout"}},
		{"deny isolation still switches", 1, false, []int64{1, 2}, []string{"timeout", "switch", "success", "saved"}},
		{"no candidates", 2, true, []int64{1, 2}, []string{"timeout", "switch", "timeout", "blocked"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u := &groupTimeoutHandlerUpstream{stall: tc.stall}
			h := newOpenAIResponsesFailoverTestHandler(t, u)
			store := &groupTimeoutHandlerStore{policy: service.TimeoutPolicy{GroupID: 3131, Revision: 3, Enabled: true, TimeoutSeconds: 1, MaxSwitches: tc.maxSwitches, TotalSeconds: 10, Overrides: map[int64]string{1: "deny"}}}
			svc := service.ProvideTimeoutService(store, nil, &service.GatewayService{}, h.gatewayService, nil, nil, nil, nil)
			t.Cleanup(svc.Stop)
			c, rec := newOpenAIResponsesFailoverTestContext(t, nil)
			h.Responses(c)
			require.Equal(t, tc.wantIDs, u.ids, rec.Body.String())
			var kinds []string
			for _, e := range store.events {
				kinds = append(kinds, e.Kind)
				require.Equal(t, int64(3131), e.GroupID)
				require.Equal(t, int64(3), e.Revision)
				require.NotEmpty(t, e.RequestID)
				require.Equal(t, store.events[0].RequestID, e.RequestID)
				require.False(t, e.At.IsZero())
				if e.Kind == "switch" || e.Kind == "saved" {
					require.Equal(t, int64(1), e.AccountID)
					require.Equal(t, int64(2), e.NextAccountID)
					require.Equal(t, store.events[0].At, e.At)
				}
				if e.Kind == "success" {
					require.Equal(t, int64(2), e.AccountID)
					require.Equal(t, int64(2), e.AttemptID)
				}
			}
			require.Equal(t, tc.wantKinds, kinds, rec.Body.String())
			if !tc.stall && tc.maxSwitches == 1 {
				require.Equal(t, http.StatusOK, rec.Code)
				require.Contains(t, rec.Body.String(), "resp_group_ok")
			}
		})
	}
}
