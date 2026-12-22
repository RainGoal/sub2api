//go:build unit

package handler

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai_compat"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type largeTimeoutStore struct {
	service.TimeoutStore
	mode   string
	events []string
}

func (s *largeTimeoutStore) Policy(_ context.Context, group int64) (service.TimeoutPolicy, error) {
	p := service.DefaultTimeoutPolicy(group)
	p.Enabled, p.TimeoutSeconds, p.Revision, p.LargeRequestReplayMode = true, 1, 2, s.mode
	return p, nil
}
func (*largeTimeoutStore) Blocked(context.Context, int64, int64) (bool, error) { return false, nil }
func (*largeTimeoutStore) Due(context.Context, int) ([]int64, error)           { return nil, nil }
func (s *largeTimeoutStore) Record(_ context.Context, e service.TimeoutEvent) (*service.TimeoutRecord, error) {
	s.events = append(s.events, e.Kind)
	return nil, nil
}

type largeTimeoutHTTP struct {
	service.HTTPUpstream
	ids        []int64
	failSecond bool
}

func (u *largeTimeoutHTTP) Do(req *http.Request, _ string, id int64, _ int) (*http.Response, error) {
	u.ids = append(u.ids, id)
	if len(u.ids) == 1 || (u.failSecond && len(u.ids) == 2) {
		<-req.Context().Done()
		return nil, req.Context().Err()
	}
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(strings.NewReader(`{"id":"resp_second","object":"response","model":"gpt-5","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":5,"output_tokens":1}}`))}, nil
}

type largeTimeoutUsage struct {
	service.UsageLogRepository
	ids []int64
}

func (u *largeTimeoutUsage) Create(_ context.Context, log *service.UsageLog) (bool, error) {
	u.ids = append(u.ids, log.AccountID)
	return true, nil
}

func TestResponsesLargeTimeoutLoop(t *testing.T) {
	for _, scenario := range []string{"observe", "saved", "second timeout"} {
		t.Run(scenario, func(t *testing.T) {
			cfg := &config.Config{RunMode: config.RunModeSimple}
			cfg.Gateway.MaxBodySize = 32 << 20
			cfg.Gateway.MaxAccountSwitches = 3
			repo := &grokCredentialHandlerRepo{}
			for i := 1; i <= 3; i++ {
				repo.accounts = append(repo.accounts, service.Account{ID: int64(i), Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey,
					Status: service.StatusActive, Schedulable: true, Concurrency: 1, Priority: i,
					Credentials: map[string]any{"api_key": fmt.Sprintf("test-%d", i)},
					Extra:       map[string]any{openai_compat.ExtraKeyResponsesSupported: true}})
			}
			usage, up := &largeTimeoutUsage{}, &largeTimeoutHTTP{failSecond: scenario == "second timeout"}
			billing := service.NewBillingCacheService(nil, nil, nil, nil, nil, nil, cfg, nil)
			defer billing.Stop()
			gateway := service.NewOpenAIGatewayService(repo, usage, nil, nil, nil, nil, nil, cfg, nil, nil,
				service.NewBillingService(cfg, nil), nil, billing, up, &service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil)
			store := &largeTimeoutStore{mode: service.TimeoutReplayEnabled}
			if scenario == "observe" {
				store.mode = service.TimeoutReplayObserve
			}
			ts := service.ProvideTimeoutService(store, repo, &service.GatewayService{}, gateway, nil, nil, cfg, nil)
			defer ts.Stop()
			cache := &concurrencyCacheMock{
				acquireUserSlotFn:    func(context.Context, int64, int, string) (bool, error) { return true, nil },
				acquireAccountSlotFn: func(context.Context, int64, int, string) (bool, error) { return true, nil },
			}
			h := NewOpenAIGatewayHandler(gateway, service.NewConcurrencyService(cache), billing, &service.APIKeyService{}, nil, nil, nil, nil, cfg)
			group := int64(7)
			key := &service.APIKey{ID: 13, GroupID: &group, User: &service.User{ID: 17, Status: service.StatusActive},
				Group: &service.Group{ID: group, Platform: service.PlatformOpenAI, Status: service.StatusActive}}
			router := gin.New()
			router.Use(middleware.RequestBodyLimit(32<<20, httputil.NewBodyMemoryBudget(256<<20)))
			router.POST("/v1/responses", func(c *gin.Context) {
				c.Set(string(middleware.ContextKeyAPIKey), key)
				c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: key.User.ID, Concurrency: 1})
				h.Responses(c)
			})
			body := `{"model":"gpt-5","input":"` + strings.Repeat("a", 8<<20) + `"}`
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(body)))
			switch scenario {
			case "observe":
				require.Len(t, up.ids, 1)
				require.Equal(t, []string{"timeout"}, store.events)
				require.Empty(t, usage.ids)
			case "saved":
				require.Equal(t, http.StatusOK, w.Code, w.Body.String())
				require.Len(t, up.ids, 2)
				require.NotEqual(t, up.ids[0], up.ids[1])
				require.Equal(t, 1, strings.Count(w.Body.String(), "resp_second"))
				require.Equal(t, []string{"timeout", "switch", "success", "saved"}, store.events)
				require.Equal(t, up.ids[1:], usage.ids)
			case "second timeout":
				require.Len(t, up.ids, 2)
				require.Equal(t, []string{"timeout", "switch", "timeout"}, store.events)
				require.Empty(t, usage.ids)
			}
		})
	}
}
