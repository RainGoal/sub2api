package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestChannelMonitorGatewayRoutesRequireSignedProbe(t *testing.T) {
	store := service.NewProbeTraceStore(nil)
	gateway := &GatewayHandler{probeTraceStore: store}
	openAI := &OpenAIGatewayHandler{probeTraceStore: store}
	const key = "test-monitor-key"
	now := time.Now()
	paths := []struct {
		path string
		call func(*gin.Context)
	}{
		{"/v1/messages", gateway.Messages},
		{"/v1/chat/completions", gateway.ChatCompletions},
		{"/v1/responses", gateway.Responses},
		{"/v1beta/models/gemini-2.5-flash:generateContent", gateway.GeminiV1BetaModels},
		{"/v1/messages", openAI.Messages},
		{"/v1/chat/completions", openAI.ChatCompletions},
		{"/v1/responses", openAI.Responses},
	}
	tests := []struct {
		name   string
		header string
		marked bool
		trace  bool
	}{
		{name: "unsigned"},
		{name: "invalid", header: service.BuildChannelMonitorProbeHeaderWithID("different-key", now, uuid.NewString())},
		{name: "legacy", header: service.BuildChannelMonitorProbeHeader(key, now), marked: true},
		{name: "signed", header: service.BuildChannelMonitorProbeHeaderWithID(key, now, uuid.NewString()), marked: true, trace: true},
	}
	for _, route := range paths {
		for _, tt := range tests {
			t.Run(route.path+"/"+tt.name, func(t *testing.T) {
				recorder := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(recorder)
				c.Request = httptest.NewRequest(http.MethodPost, route.path, nil)
				if tt.header != "" {
					c.Request.Header.Set(service.ChannelMonitorProbeHeaderName, tt.header)
				}
				c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{Key: key})
				// Missing auth subject ends the request before scheduling.
				route.call(c)
				require.Equal(t, tt.marked, service.IsChannelMonitorProbe(c.Request.Context()))
				require.Equal(t, tt.trace, service.ProbeTraceFromContext(c.Request.Context()) != nil)
				require.Empty(t, recorder.Header().Get(service.ChannelMonitorProbeHeaderName))
				require.NotContains(t, recorder.Body.String(), "diagnostic")
			})
		}
	}
}

func TestMonitorProbeAttemptDistinguishesTimeoutsAndOrdinaryRequests(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
	account := &service.Account{ID: 1}
	ordinaryErr := errors.New("ordinary request error")
	allocations := testing.AllocsPerRun(20, func() {
		if finish := service.BeginChannelMonitorProbe(c, "test-key", nil); finish != nil {
			t.Fatal("unsigned request created a trace")
		}
		attempt := beginMonitorProbeAttempt(c)
		ctx, cancel := attempt.context(c.Request.Context())
		if attempt.finish(c, ctx, nil, account, ordinaryErr) != ordinaryErr {
			t.Fatal("unsigned request error changed")
		}
		cancel()
	})
	require.Zero(t, allocations)

	c.Request.Header.Set(service.ChannelMonitorProbeHeaderName, service.BuildChannelMonitorProbeHeaderWithID("test-key", time.Now(), uuid.NewString()))
	finish := service.BeginChannelMonitorProbe(c, "test-key", service.NewProbeTraceStore(nil))
	require.NotNil(t, finish)
	defer finish()
	attempt := beginMonitorProbeAttempt(c)

	upstreamErr := &service.UpstreamFailoverError{StatusCode: http.StatusGatewayTimeout}
	code, outcome, _ := attempt.outcome(c, account.ID, upstreamErr)
	require.Equal(t, http.StatusGatewayTimeout, code)
	require.Equal(t, service.MonitorProbeOutcomeUpstreamError, outcome)

	ctx, cancel := context.WithDeadline(c.Request.Context(), time.Now().Add(-time.Millisecond))
	defer cancel()
	err := attempt.finish(c, ctx, nil, account, ctx.Err())
	var timeoutErr *service.UpstreamFailoverError
	require.ErrorAs(t, err, &timeoutErr)
	require.True(t, timeoutErr.MonitorProbeTimeout)
	_, outcome, _ = attempt.outcome(c, account.ID, timeoutErr)
	require.Equal(t, service.MonitorProbeOutcomeTimeout, outcome)
}
