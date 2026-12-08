package handler

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type monitorProbeAttempt struct {
	trace          *service.ProbeTraceCollector
	startedAt      time.Time
	upstreamErrors int
}

func beginMonitorProbeAttempt(c *gin.Context) monitorProbeAttempt {
	trace := service.ProbeTraceFromContext(c.Request.Context())
	if trace == nil {
		return monitorProbeAttempt{}
	}
	return monitorProbeAttempt{trace: trace, startedAt: time.Now(), upstreamErrors: len(monitorProbeUpstreamErrors(c))}
}

func (attempt monitorProbeAttempt) context(ctx context.Context) (context.Context, context.CancelFunc) {
	return service.ChannelMonitorProbeAttemptContext(ctx)
}

// finish converts an expired probe account budget into failover only before the
// response is committed. It records the original status using the attempt's
// upstream events and never copies raw errors, payloads, or headers.
func (attempt monitorProbeAttempt) finish(c *gin.Context, ctx context.Context, groupID *int64, account *service.Account, err error) error {
	if err != nil && service.IsChannelMonitorProbeContext(c) && errors.Is(ctx.Err(), context.DeadlineExceeded) && c.Request.Context().Err() == nil {
		if !c.Writer.Written() {
			if timeout := service.NewChannelMonitorProbeTimeoutFailoverError(c, nil, context.DeadlineExceeded); timeout != nil {
				err = timeout
			}
		}
		if attempt.trace != nil {
			attempt.trace.RecordAttempt(account, derefGroupID(groupID), attempt.startedAt, http.StatusGatewayTimeout,
				service.MonitorProbeOutcomeTimeout, "monitor_probe_timeout", false)
		}
		return err
	}
	if attempt.trace != nil {
		status, outcome, errorType := attempt.outcome(c, account.ID, err)
		attempt.trace.RecordAttempt(account, derefGroupID(groupID), attempt.startedAt, status, outcome, errorType, false)
	}
	return err
}

func (attempt monitorProbeAttempt) outcome(c *gin.Context, accountID int64, err error) (int, string, string) {
	var failoverErr *service.UpstreamFailoverError
	if errors.As(err, &failoverErr) && failoverErr.MonitorProbeTimeout {
		return http.StatusGatewayTimeout, service.MonitorProbeOutcomeTimeout, "monitor_probe_timeout"
	}
	if err == nil && c.Writer.Status() >= 200 && c.Writer.Status() < 300 {
		return c.Writer.Status(), service.MonitorProbeOutcomeSuccess, ""
	}
	events := monitorProbeUpstreamErrors(c)
	for i := len(events) - 1; i >= attempt.upstreamErrors; i-- {
		event := events[i]
		if event == nil || event.AccountID != accountID {
			continue
		}
		if event.UpstreamStatusCode >= 400 {
			return event.UpstreamStatusCode, service.MonitorProbeOutcomeUpstreamError, "upstream_http"
		}
		if event.Kind == "request_error" {
			return 0, service.MonitorProbeOutcomeUpstreamError, "upstream_transport"
		}
	}
	if failoverErr != nil {
		if failoverErr.IsCredentialFailure() {
			return failoverErr.StatusCode, service.MonitorProbeOutcomeLocalError, "local_error"
		}
		return failoverErr.StatusCode, service.MonitorProbeOutcomeUpstreamError, "upstream_http"
	}
	if errors.Is(err, context.Canceled) || c.Request.Context().Err() != nil {
		return 0, service.MonitorProbeOutcomeLocalError, "client_canceled"
	}
	if c.Writer.Written() && c.Writer.Status() >= 400 {
		return c.Writer.Status(), service.MonitorProbeOutcomeLocalError, "local_error"
	}
	return 0, service.MonitorProbeOutcomeLocalError, "local_error"
}

func monitorProbeUpstreamErrors(c *gin.Context) []*service.OpsUpstreamErrorEvent {
	raw, _ := c.Get(service.OpsUpstreamErrorsKey)
	events, _ := raw.([]*service.OpsUpstreamErrorEvent)
	return events
}

func (h *GatewayHandler) SetProbeTraceStore(store *service.ProbeTraceStore) {
	h.probeTraceStore = store
}

func (h *OpenAIGatewayHandler) SetProbeTraceStore(store *service.ProbeTraceStore) {
	h.probeTraceStore = store
}
