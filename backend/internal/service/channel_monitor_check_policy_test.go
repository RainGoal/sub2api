package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestMonitorProbeCheckBudget(t *testing.T) {
	tests := []struct {
		name            string
		runtime         ChannelMonitorRuntime
		header, request time.Duration
	}{
		{name: "defaults", header: 35 * time.Second, request: 50 * time.Second},
		{name: "one account", runtime: ChannelMonitorRuntime{ProbeAttemptTimeoutSeconds: 3}, header: 8 * time.Second, request: 23 * time.Second},
		{name: "capped", runtime: ChannelMonitorRuntime{ProbeAttemptTimeoutSeconds: 30, ProbeMaxAccountSwitches: 10}, header: 120 * time.Second, request: 135 * time.Second},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			policy := tt.runtime.probeCheckPolicy()
			require.Equal(t, tt.header, policy.headerTimeout())
			require.Equal(t, tt.request, policy.requestTimeout())
		})
	}
}

func TestMonitorProbeResponseDeadlines(t *testing.T) {
	t.Run("waiting for headers", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(time.Second):
			}
		}))
		defer server.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_, status, _, err := postRawJSON(ctx, server.Client(), server.URL, nil, nil, 20*time.Millisecond)
		require.ErrorIs(t, err, context.DeadlineExceeded)
		require.Zero(t, status)
	})

	t.Run("reading body uses request deadline", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			if err := http.NewResponseController(w).Flush(); err != nil {
				t.Error(err)
				return
			}
			<-r.Context().Done()
		}))
		defer server.Close()
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_, status, _, err := postRawJSON(ctx, server.Client(), server.URL, nil, nil, 500*time.Millisecond)
		require.ErrorIs(t, err, context.DeadlineExceeded)
		require.ErrorContains(t, err, "read body")
		require.Equal(t, http.StatusOK, status)
	})

	t.Run("body can arrive after the header budget", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			if err := http.NewResponseController(w).Flush(); err != nil {
				t.Error(err)
				return
			}
			time.Sleep(400 * time.Millisecond)
			_, _ = w.Write([]byte("ready"))
		}))
		defer server.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		body, status, _, err := postRawJSON(ctx, server.Client(), server.URL, nil, nil, 300*time.Millisecond)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, status)
		require.Equal(t, "ready", string(body))
	})
}
