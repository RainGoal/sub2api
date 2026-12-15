//go:build unit

package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai_compat"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type timeoutRecoveryStoreFake struct {
	TimeoutStore
	c       TimeoutCase
	p       TimeoutPolicy
	last    TimeoutEvent
	next    time.Time
	claimed bool
}

func (f *timeoutRecoveryStoreFake) Claim(_ context.Context, id int64, manual bool) (*TimeoutCase, error) {
	if f.claimed || id != f.c.ID || f.c.Status == "released" || !manual && f.c.Status != "active" {
		return nil, ErrTimeoutConflict
	}
	f.claimed = true
	f.c.Version++
	c := f.c
	return &c, nil
}
func (f *timeoutRecoveryStoreFake) Policy(context.Context, int64) (TimeoutPolicy, error) {
	return f.p, nil
}
func (f *timeoutRecoveryStoreFake) Get(context.Context, int64) (*TimeoutCase, error) {
	c := f.c
	return &c, nil
}
func (f *timeoutRecoveryStoreFake) Blocked(_ context.Context, gid, aid int64) (bool, error) {
	return f.c.GroupID == gid && f.c.AccountID == aid && f.c.Status != "released", nil
}
func (f *timeoutRecoveryStoreFake) Finish(ctx context.Context, c TimeoutCase, e TimeoutEvent, next time.Time) (*TimeoutCase, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if !f.claimed || c.Version != f.c.Version || e.Revision != f.p.Revision {
		return nil, ErrTimeoutConflict
	}
	f.claimed = false
	f.last, f.next = e, next
	return &f.c, nil
}

type timeoutProbeHTTP struct {
	HTTPUpstream
	calls int
	run   func(*http.Request, string, int64) (*http.Response, error)
}

func (h *timeoutProbeHTTP) DoWithTLS(r *http.Request, proxy string, id int64, _ int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	h.calls++
	return h.run(r, proxy, id)
}

func newTimeoutRecoveryFixture() (*TimeoutService, *timeoutRecoveryStoreFake, *Account, *timeoutProbeHTTP) {
	p := DefaultTimeoutPolicy(42)
	p.Revision, p.Enabled, p.Isolate = 3, true, true
	p.TimeoutSeconds, p.HighTimeoutSeconds = 1, 3
	p.RecoveryCron = "*/2 * * * *"
	f := &timeoutRecoveryStoreFake{p: p, c: TimeoutCase{ID: 8, GroupID: p.GroupID, AccountID: 14, Model: "gpt-5", Effort: "high", Status: "active", Version: 3, StartedAt: time.Now().Add(-10 * time.Minute)}}
	repo := iqBatchTestAccounts{iqSelectionAccountRepo{accounts: []Account{{ID: f.c.AccountID, Name: "original", GroupIDs: []int64{42, 43}, Status: StatusActive, Schedulable: true, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_key": "fake", "base_url": "https://example.test"}, Concurrency: 2}}}}
	g := &GatewayService{accountRepo: repo, groupRepo: iqSelectionGroupRepo{group: &Group{ID: p.GroupID, Status: StatusActive, Platform: PlatformOpenAI}}, billingService: newTestBillingService()}
	h := &timeoutProbeHTTP{}
	tester := &AccountTestService{accountRepo: repo, httpUpstream: h, cfg: &config.Config{}}
	s := &TimeoutService{store: f, gateway: g, accounts: repo, tester: tester, stop: make(chan struct{})}
	return s, f, &repo.accounts[0], h
}

const (
	timeoutProbeText = "data: {\"type\":\"response.output_text.delta\",\"delta\":\"OK\"}\n\n"
	timeoutProbeDone = "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\"}}\n\n"
)

func TestTimeoutRecoveryOriginalAccountAndSchedule(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, f, a, h := newTimeoutRecoveryFixture()
		a.IQQuarantinedGroupIDs = []int64{43}
		a.ProxyID = new(int64(13))
		a.Proxy = &Proxy{ID: 13, Status: StatusActive, Host: "proxy.test", Protocol: "http", Port: 1234}
		start := time.Now()
		h.run = func(r *http.Request, proxy string, id int64) (*http.Response, error) {
			require.Equal(t, a.ID, id)
			require.Equal(t, a.Proxy.URL(), proxy)
			require.Equal(t, "https://example.test/v1/responses", r.URL.String())
			body, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			payload := gjson.ParseBytes(body)
			require.Equal(t, "gpt-5", payload.Get("model").String())
			require.Equal(t, "high", payload.Get("reasoning.effort").String())
			require.Equal(t, "none", payload.Get("tool_choice").String())
			require.Empty(t, payload.Get("tools").Array())
			require.True(t, payload.Get("stream").Bool())
			require.Positive(t, payload.Get("max_output_tokens").Int())
			require.LessOrEqual(t, payload.Get("max_output_tokens").Int(), int64(128))
			time.Sleep(2 * time.Second)
			reader, writer := io.Pipe()
			go func() {
				defer writer.Close()
				_, _ = io.WriteString(writer, timeoutProbeText)
				time.Sleep(4 * time.Second)
				_, _ = io.WriteString(writer, "data: {\"type\":\"response.completed\",\"response\":{\"usage\":{\"input_tokens\":20,\"output_tokens\":2}}}\n\n")
			}()
			return &http.Response{StatusCode: 200, Body: reader}, nil
		}
		require.NoError(t, s.runTimeoutRecovery(t.Context(), f.c.ID, false, 0))
		require.Equal(t, 1, h.calls)
		require.Equal(t, "probe_pass", f.last.Kind)
		require.Equal(t, int64(2000), f.last.ElapsedMS)
		require.Equal(t, start, f.last.At)
		require.Contains(t, f.last.Reason, "input_tokens=20")
		require.NotNil(t, f.last.Cost)
		require.Positive(t, *f.last.Cost)
		require.True(t, f.next.Equal(start.Truncate(2*time.Minute).Add(2*time.Minute)))
	})
}

func TestTimeoutRecoveryRejectsIncompleteOrEmpty(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"heartbeat", ":ping\n\ndata: {\"type\":\"response.created\"}\n\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\" \"}\n\n" + timeoutProbeDone, "empty_output"},
		{"truncated", timeoutProbeText + "data: [DONE]\n\n", "stream_interrupted"},
		{"failed", timeoutProbeText + "data: {\"type\":\"response.failed\"}\n\n", "upstream_error"},
		{"incomplete", timeoutProbeText + "data: {\"type\":\"response.done\",\"response\":{\"status\":\"incomplete\"}}\n\n", "upstream_error"},
		{"tool", "data: {\"type\":\"response.function_call_arguments.delta\",\"delta\":\"{}\"}\n\n" + timeoutProbeDone, "unexpected_tool"},
		{"oversized", "data: {\"type\":\"response.output_text.delta\",\"delta\":\"" + strings.Repeat("x", 2500) + "\"}\n\n" + timeoutProbeDone, "output_limit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, f, _, h := newTimeoutRecoveryFixture()
			h.run = func(*http.Request, string, int64) (*http.Response, error) { return newJSONResponse(200, tc.body), nil }
			require.NoError(t, s.Retest(t.Context(), f.c.ID, 7))
			require.Equal(t, 1, h.calls)
			require.Equal(t, "probe_fail", f.last.Kind)
			require.Equal(t, tc.want, f.last.Reason)
			require.Nil(t, f.last.Cost)
		})
	}
}

func TestTimeoutRecoveryDeadlinesCoverHeadersAndHeartbeats(t *testing.T) {
	for _, stage := range []string{"headers", "first_output", "stream"} {
		t.Run(stage, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s, f, _, h := newTimeoutRecoveryFixture()
				f.p.TotalSeconds = 6
				h.run = func(r *http.Request, _ string, _ int64) (*http.Response, error) {
					if stage == "headers" {
						<-r.Context().Done()
						return nil, r.Context().Err()
					}
					reader, writer := io.Pipe()
					go func() {
						defer writer.Close()
						if stage == "stream" {
							_, _ = io.WriteString(writer, timeoutProbeText)
						}
						for {
							select {
							case <-r.Context().Done():
								return
							case <-time.After(time.Second / 2):
							}
							if _, err := io.WriteString(writer, ": ping\n\n"); err != nil {
								return
							}
						}
					}()
					return &http.Response{StatusCode: 200, Body: reader}, nil
				}
				start := time.Now()
				require.NoError(t, s.Retest(t.Context(), f.c.ID, 7))
				require.Equal(t, stage, f.last.Phase)
				require.Equal(t, "probe_fail", f.last.Kind)
				if stage == "stream" {
					require.Equal(t, "total_timeout", f.last.Reason)
					require.Equal(t, 6*time.Second, time.Since(start))
				} else {
					require.Equal(t, "first_output_timeout", f.last.Reason)
					require.Equal(t, 3*time.Second, time.Since(start))
				}
			})
		})
	}
}

func TestTimeoutRecoveryOtherGatesAndEnrich(t *testing.T) {
	s, f, a, h := newTimeoutRecoveryFixture()
	a.IQQuarantinedGroupIDs = []int64{f.c.GroupID}
	a.Schedulable = false
	a.RateLimitResetAt = new(time.Now().Add(time.Hour))
	s.Enrich(t.Context(), &f.c)
	require.False(t, f.c.Schedulable)
	require.ElementsMatch(t, []string{"iq", "manual", "timeout", "rate_limited"}, f.c.Blockers)
	require.NoError(t, s.runTimeoutRecovery(t.Context(), f.c.ID, false, 0))
	require.Equal(t, "blocked", f.last.Kind)
	require.Zero(t, h.calls)
	f.c.Status = "released"
	s.Enrich(t.Context(), &f.c)
	require.ElementsMatch(t, []string{"iq", "manual", "rate_limited"}, f.c.Blockers)
	a.Schedulable = true
	a.RateLimitResetAt = nil
	a.IQQuarantinedGroupIDs = []int64{43}
	s.Enrich(t.Context(), &f.c)
	require.True(t, f.c.Schedulable)
	f.c.Status = "active"
	a.Credentials["model_mapping"] = map[string]any{"gpt-5": "changed"}
	require.NoError(t, s.runTimeoutRecovery(t.Context(), f.c.ID, false, 0))
	require.Equal(t, "manual", f.last.Kind)
	require.Equal(t, "model_changed", f.last.Reason)
	require.Zero(t, h.calls)
}

func TestTimeoutRecoveryProtocolSelection(t *testing.T) {
	for _, protocol := range []string{"chat", "anthropic", "oauth"} {
		t.Run(protocol, func(t *testing.T) {
			s, f, a, h := newTimeoutRecoveryFixture()
			stream := timeoutProbeText + timeoutProbeDone
			switch protocol {
			case "chat":
				a.Extra = map[string]any{openai_compat.ExtraKeyResponsesMode: "force_chat_completions"}
				stream = "data: {\"choices\":[{\"delta\":{\"content\":\"OK\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"
			case "anthropic":
				s.gateway.groupRepo.(iqSelectionGroupRepo).group.Platform = PlatformAnthropic
				a.Platform = PlatformAnthropic
				f.c.Model = "claude-sonnet-4-6"
				stream = "data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"OK\"}}\n\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"}}\n\ndata: {\"type\":\"message_stop\"}\n\n"
			case "oauth":
				a.Type = AccountTypeOAuth
				a.Credentials = map[string]any{"access_token": "fake"}
			}
			h.run = func(r *http.Request, _ string, _ int64) (*http.Response, error) {
				body, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				data := gjson.ParseBytes(body)
				expectedModel := f.c.Model
				if protocol == "oauth" {
					expectedModel = normalizeOpenAIModelForUpstream(a, expectedModel)
				}
				require.Equal(t, expectedModel, data.Get("model").String())
				require.Empty(t, data.Get("tools").Array())
				switch protocol {
				case "chat":
					require.True(t, strings.HasSuffix(r.URL.Path, "/chat/completions"))
					require.Equal(t, "high", data.Get("reasoning_effort").String())
					require.Positive(t, data.Get("max_completion_tokens").Int())
				case "anthropic":
					require.True(t, strings.HasSuffix(r.URL.Path, "/messages"))
					require.Equal(t, "high", data.Get("output_config.effort").String())
					require.Equal(t, timeoutProbePrompt, data.Get("messages.0.content.0.text").String())
					require.Positive(t, data.Get("max_tokens").Int())
				case "oauth":
					require.False(t, data.Get("max_output_tokens").Exists())
					require.Equal(t, "high", data.Get("reasoning.effort").String())
					require.Equal(t, "none", data.Get("tool_choice").String())
				}
				return newJSONResponse(200, stream), nil
			}
			require.NoError(t, s.Retest(t.Context(), f.c.ID, 7))
			require.Equal(t, "probe_pass", f.last.Kind, f.last.Reason)
			require.Equal(t, 1, h.calls)
		})
	}
}

func TestTimeoutRecoveryClaimAndManualPriority(t *testing.T) {
	s, f, _, h := newTimeoutRecoveryFixture()
	f.c.Status = "paused"
	require.ErrorIs(t, s.runTimeoutRecovery(t.Context(), f.c.ID, false, 0), ErrTimeoutConflict)
	h.run = func(*http.Request, string, int64) (*http.Response, error) {
		require.ErrorIs(t, s.Retest(t.Context(), f.c.ID, 8), ErrTimeoutConflict)
		f.c.Version++
		f.c.Status = "released"
		return newJSONResponse(200, timeoutProbeText+timeoutProbeDone), nil
	}
	require.ErrorIs(t, s.Retest(t.Context(), f.c.ID, 7), ErrTimeoutConflict)
	require.Equal(t, 1, h.calls)
	require.Empty(t, f.last.Kind)
}

func TestTimeoutRecoveryCooldownCapsAndCancellation(t *testing.T) {
	s, f, _, h := newTimeoutRecoveryFixture()
	f.c.StartedAt = time.Now()
	require.NoError(t, s.runTimeoutRecovery(t.Context(), f.c.ID, false, 0))
	require.False(t, f.next.Before(f.c.StartedAt.Add(time.Duration(f.p.CooldownMinutes)*time.Minute)))
	f.c.StartedAt = time.Now().Add(-time.Hour)
	require.NoError(t, s.runTimeoutRecovery(t.Context(), f.c.ID, false, 0))
	require.Equal(t, "manual", f.last.Kind)
	f.c.StartedAt = time.Now().Add(-10 * time.Minute)
	f.c.Probes = f.p.MaxProbes
	require.NoError(t, s.runTimeoutRecovery(t.Context(), f.c.ID, false, 0))
	require.Equal(t, "manual", f.last.Kind)
	require.Zero(t, h.calls)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	h.run = func(*http.Request, string, int64) (*http.Response, error) {
		cancel()
		return nil, errors.New("upstream stopped")
	}
	require.ErrorIs(t, s.Retest(ctx, f.c.ID, 7), context.Canceled)
	require.Equal(t, "blocked", f.last.Kind)
	require.Equal(t, "cancelled", f.last.Reason)
	require.False(t, f.claimed)
}
