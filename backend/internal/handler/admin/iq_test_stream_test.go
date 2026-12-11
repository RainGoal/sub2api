package admin

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

const (
	iqUpstreamThinking = "data: {\"type\":\"content_block_delta\",\"delta\":{\"thinking\":\"reasoning\"}}\n\n"
	iqUpstreamAnswer   = "data: {\"type\":\"content_block_delta\",\"delta\":{\"text\":\"answer\"}}\n\n"
	iqUpstreamPartial  = "data: {\"type\":\"content_block_delta\",\"delta\":{\"text\":\"partial\"}}\n\n"
	iqUpstreamStop     = "data: {\"type\":\"message_stop\"}\n\n"
)

type iqStreamRunRepo struct {
	service.IQTestRepository
	mu  sync.Mutex
	run domain.IQTestRun
}

type iqStreamRecorder struct {
	*httptest.ResponseRecorder
	mu      sync.Mutex
	flushes int
}

func (r *iqStreamRecorder) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.ResponseRecorder.Write(p)
}

func (r *iqStreamRecorder) Flush() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.flushes++
	r.ResponseRecorder.Flush()
}

func (r *iqStreamRecorder) snapshot() (string, int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.Body.String(), r.flushes
}

func (r *iqStreamRunRepo) CreateRun(_ context.Context, run *domain.IQTestRun) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	run.ID = 7
	r.run = *run
	return nil
}

func (r *iqStreamRunRepo) FinishRun(ctx context.Context, run *domain.IQTestRun) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.run = *run
	return nil
}

func (r *iqStreamRunRepo) GetRun(_ context.Context, id int64) (*domain.IQTestRun, error) {
	run := r.snapshot()
	if run.ID == 0 || run.ID != id {
		return nil, domain.ErrIQTestNotFound
	}
	return &run, nil
}

func (r *iqStreamRunRepo) snapshot() domain.IQTestRun {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.run
}

type iqStreamAccountRepo struct {
	service.AccountRepository
	accounts []service.Account
}

func (r iqStreamAccountRepo) GetByID(_ context.Context, id int64) (*service.Account, error) {
	for _, account := range r.accounts {
		if account.ID == id {
			return &account, nil
		}
	}
	return nil, domain.ErrIQTestNotFound
}

func (r iqStreamAccountRepo) ListSchedulableByGroupIDAndPlatforms(context.Context, int64, []string) ([]service.Account, error) {
	return r.accounts, nil
}

type iqStreamGroupRepo struct{ service.GroupRepository }

func (iqStreamGroupRepo) GetByIDLite(_ context.Context, id int64) (*service.Group, error) {
	return &service.Group{ID: id, Platform: service.PlatformAnthropic, Status: service.StatusActive}, nil
}

type iqStreamUpstream func(*http.Request, int64) (io.Reader, error)

func (f iqStreamUpstream) Do(req *http.Request, _ string, id int64, _ int) (*http.Response, error) {
	body, err := f(req, id)
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(body)}, nil
}

func (f iqStreamUpstream) DoWithTLS(req *http.Request, proxy string, id int64, concurrency int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return f.Do(req, proxy, id, concurrency)
}

type iqStreamTestFixture struct {
	accounts iqStreamAccountRepo
	cfg      *config.Config
	settings *service.SettingService
	gateway  *service.GatewayService
}

func newIQStreamTestFixture() iqStreamTestFixture {
	accounts := iqStreamAccountRepo{accounts: []service.Account{
		{ID: 1, Platform: service.PlatformAnthropic, Type: service.AccountTypeAPIKey, Status: service.StatusActive, Schedulable: true, Priority: 1, Credentials: map[string]any{"api_key": "test-key"}},
		{ID: 2, Platform: service.PlatformAnthropic, Type: service.AccountTypeAPIKey, Status: service.StatusActive, Schedulable: true, Priority: 2, Credentials: map[string]any{"api_key": "test-key"}},
	}}
	cfg := &config.Config{}
	settings := service.NewSettingService(&iqHandlerSettings{values: map[string]string{service.SettingKeyIQTestEnabled: "true"}}, cfg)
	gateway := service.NewGatewayService(accounts, iqStreamGroupRepo{}, nil, nil, nil, nil, nil, nil, cfg,
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, settings, nil, nil, nil, nil, nil, nil)
	return iqStreamTestFixture{accounts: accounts, cfg: cfg, settings: settings, gateway: gateway}
}

func (f iqStreamTestFixture) router(upstream iqStreamUpstream) (*gin.Engine, *service.IQTestService, *iqStreamRunRepo) {
	repo := &iqStreamRunRepo{}
	executor := service.NewAccountTestService(f.accounts, nil, nil, nil, nil, upstream, f.cfg, nil)
	svc := service.NewIQTestService(repo, f.accounts, f.gateway, f.settings, executor, f.cfg)
	handler := NewIQTestHandler(svc, f.settings)
	router := gin.New()
	router.POST("/run/account", handler.RunAccount)
	router.POST("/run/group", handler.RunGroup)
	router.GET("/runs/:id", handler.GetRun)
	return router, svc, repo
}

func (s *iqHandlerSettings) GetValue(context.Context, string) (string, error) {
	return "", service.ErrSettingNotFound
}

func TestIQTestStreamRequestCancellationLeavesSuccessfulResult(t *testing.T) {
	// The gateway constructor starts cache janitors that run independently of the fake clock.
	fixture := newIQStreamTestFixture()
	for _, tc := range []struct {
		name, path, accept, target, trigger string
	}{
		{"account SSE", "/run/account", "text/event-stream", `"account_id":1`, domain.IQTestTriggerManualAccount},
		{"group SSE", "/run/group", "application/json, text/event-stream", `"group_id":1`, domain.IQTestTriggerManualGroup},
		{"group JSON", "/run/group", "application/json", `"group_id":1`, domain.IQTestTriggerManualGroup},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				release := make(chan struct{})
				router, svc, repo := fixture.router(func(req *http.Request, _ int64) (io.Reader, error) {
					select {
					case <-req.Context().Done():
						return nil, req.Context().Err()
					case <-release:
						return strings.NewReader(iqUpstreamThinking + iqUpstreamAnswer + iqUpstreamStop), nil
					}
				})
				defer svc.Stop()
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				body := `{` + tc.target + `,"model_id":"claude-sonnet-4-6","custom_prompt":"question","render_mode":"text"}`
				req := httptest.NewRequestWithContext(ctx, http.MethodPost, tc.path, strings.NewReader(body))
				req.Header.Set("Accept", tc.accept)
				rec := &iqStreamRecorder{ResponseRecorder: httptest.NewRecorder()}
				done := make(chan struct{})
				go func() {
					router.ServeHTTP(rec, req)
					close(done)
				}()
				synctest.Wait()
				initial := repo.snapshot()
				require.Positive(t, initial.ID)
				require.Equal(t, domain.IQTestStatusRunning, initial.Status)
				require.Equal(t, tc.trigger, initial.TriggerSource)
				stream := strings.Contains(tc.accept, "text/event-stream")
				if stream {
					require.Equal(t, "text/event-stream", rec.Header().Get("Content-Type"))
					require.Equal(t, "no", rec.Header().Get("X-Accel-Buffering"))
					body, flushes := rec.snapshot()
					require.Positive(t, flushes)
					requireIQStreamStart(t, body, initial.ID)
					time.Sleep(15 * time.Second)
					synctest.Wait()
					body, _ = rec.snapshot()
					require.Contains(t, body, ": keepalive\n\n")
				}
				beforeCancel, _ := rec.snapshot()
				cancel()
				synctest.Wait()
				select {
				case <-done:
				default:
					t.Fatal("handler still waiting after the HTTP request was canceled")
				}
				afterCancel, _ := rec.snapshot()
				require.Equal(t, beforeCancel, afterCancel)
				require.Equal(t, domain.IQTestStatusRunning, repo.snapshot().Status)
				close(release)
				synctest.Wait()
				finished := repo.snapshot()
				require.Equal(t, domain.IQTestStatusSuccess, finished.Status)
				require.Equal(t, "answer", finished.ResponseText)
				require.Equal(t, "reasoning", finished.ThinkingText)
				afterRun, _ := rec.snapshot()
				require.Equal(t, beforeCancel, afterRun)
				record := httptest.NewRecorder()
				router.ServeHTTP(record, httptest.NewRequest(http.MethodGet, "/runs/7", nil))
				require.Equal(t, http.StatusOK, record.Code)
				require.Equal(t, domain.IQTestStatusSuccess, decodeIQTestRunResponse(t, record).Status)
			})
		})
	}
}

func requireIQStreamStart(t *testing.T, body string, runID int64) {
	t.Helper()
	frame, _, _ := strings.Cut(body, "\n\n")
	event, data, _ := strings.Cut(frame, "\ndata: ")
	require.Equal(t, "event: start", event)
	var payload struct {
		RunID int64            `json:"run_id"`
		Run   domain.IQTestRun `json:"run"`
	}
	require.NoError(t, json.Unmarshal([]byte(data), &payload))
	require.Equal(t, runID, payload.RunID)
	require.Equal(t, runID, payload.Run.ID)
	require.Equal(t, domain.IQTestStatusRunning, payload.Run.Status)
}

func TestIQTestGroupStreamHeartbeatAndRetry(t *testing.T) {
	fixture := newIQStreamTestFixture()
	synctest.Test(t, func(t *testing.T) {
		attempts := make(chan int64, 2)
		router, svc, repo := fixture.router(func(_ *http.Request, id int64) (io.Reader, error) {
			attempts <- id
			if id == 1 {
				time.Sleep(31 * time.Second)
				return strings.NewReader(iqUpstreamPartial), nil
			}
			return strings.NewReader(iqUpstreamThinking + iqUpstreamAnswer + iqUpstreamStop), nil
		})
		defer svc.Stop()
		const body = `{"group_id":1,"model_id":"claude-sonnet-4-6","custom_prompt":"question","render_mode":"text"}`
		req := httptest.NewRequest(http.MethodPost, "/run/group", strings.NewReader(body))
		req.Header.Set("Accept", "text/event-stream")
		rec := &iqStreamRecorder{ResponseRecorder: httptest.NewRecorder()}
		done := make(chan struct{})
		go func() {
			router.ServeHTTP(rec, req)
			close(done)
		}()
		synctest.Wait()
		initial := repo.snapshot()
		stream, initialFlushes := rec.snapshot()
		requireIQStreamStart(t, stream, initial.ID)
		require.Len(t, attempts, 1)
		require.EqualValues(t, 1, <-attempts)
		require.NotContains(t, stream, ": keepalive")
		time.Sleep(15*time.Second - time.Millisecond)
		synctest.Wait()
		_, flushes := rec.snapshot()
		require.Equal(t, initialFlushes, flushes)
		time.Sleep(time.Millisecond)
		synctest.Wait()
		stream, flushes = rec.snapshot()
		require.Equal(t, 1, strings.Count(stream, ": keepalive\n\n"))
		require.Equal(t, initialFlushes+1, flushes)
		time.Sleep(15 * time.Second)
		synctest.Wait()
		stream, flushes = rec.snapshot()
		require.Equal(t, 2, strings.Count(stream, ": keepalive\n\n"))
		require.Equal(t, initialFlushes+2, flushes)
		require.Equal(t, domain.IQTestStatusRunning, repo.snapshot().Status)
		<-done

		var events []string
		var terminal struct {
			RunID int64            `json:"run_id"`
			Run   domain.IQTestRun `json:"run"`
		}
		for _, frame := range strings.Split(rec.Body.String(), "\n\n") {
			if !strings.HasPrefix(frame, "event: ") {
				continue
			}
			event, data, _ := strings.Cut(strings.TrimPrefix(frame, "event: "), "\ndata: ")
			events = append(events, event)
			if event == "complete" {
				require.NoError(t, json.Unmarshal([]byte(data), &terminal))
			}
		}
		require.Len(t, attempts, 1)
		require.EqualValues(t, 2, <-attempts)
		require.Equal(t, []string{"start", "content", "retry", "thinking", "content", "complete"}, events)
		require.Equal(t, repo.run.ID, terminal.RunID)
		require.Equal(t, repo.run, terminal.Run)
		require.Equal(t, domain.IQTestStatusSuccess, repo.run.Status)
		require.EqualValues(t, 2, *repo.run.AccountID)
		require.Equal(t, "answer", repo.run.ResponseText)
		require.Equal(t, "reasoning", repo.run.ThinkingText)
	})
}

func TestIQTestGroupKeepsJSONResponseWithoutStreamAccept(t *testing.T) {
	router, svc, repo := newIQStreamTestFixture().router(func(_ *http.Request, _ int64) (io.Reader, error) {
		return strings.NewReader(iqUpstreamAnswer + iqUpstreamStop), nil
	})
	defer svc.Stop()
	const body = `{"group_id":1,"model_id":"claude-sonnet-4-6","custom_prompt":"question","render_mode":"text"}`
	req := httptest.NewRequest(http.MethodPost, "/run/group", strings.NewReader(body))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Header().Get("Content-Type"), "application/json")
	run := decodeIQTestRunResponse(t, rec)
	require.Equal(t, repo.run.ID, run.ID)
	require.Equal(t, domain.IQTestStatusSuccess, run.Status)
	require.Equal(t, "answer", run.ResponseText)
}

func TestIQTestStreamErrorContainsPersistedRun(t *testing.T) {
	router, svc, repo := newIQStreamTestFixture().router(func(_ *http.Request, _ int64) (io.Reader, error) {
		return strings.NewReader(iqUpstreamPartial), nil
	})
	defer svc.Stop()
	const body = `{"account_id":1,"model_id":"claude-sonnet-4-6","custom_prompt":"question","render_mode":"text"}`
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/run/account", strings.NewReader(body)))
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), "event: content\n")
	require.Equal(t, domain.IQTestStatusFailed, repo.run.Status)
	require.Equal(t, "partial", repo.run.ResponseText)
	_, payload, ok := strings.Cut(rec.Body.String(), "event: error\ndata: ")
	require.True(t, ok)
	var terminal iqTestStreamData
	require.NoError(t, json.Unmarshal([]byte(payload), &terminal))
	require.Equal(t, repo.run.ID, terminal.RunID)
	require.NotNil(t, terminal.Run)
	require.Equal(t, repo.run, *terminal.Run)
	require.Equal(t, repo.run.ErrorMessage, terminal.Message)
}

func decodeIQTestRunResponse(t *testing.T, rec *httptest.ResponseRecorder) domain.IQTestRun {
	t.Helper()
	var response struct {
		Data domain.IQTestRun `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &response))
	return response.Data
}
