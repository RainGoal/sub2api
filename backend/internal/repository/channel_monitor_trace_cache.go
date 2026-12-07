package repository

import (
	"context"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
)

const monitorProbeTracePrefix = "monitor:probe_trace:"
const monitorProbeRedisTimeout = 200 * time.Millisecond

type monitorProbeTraceCache struct {
	client *redis.Client
}

func NewMonitorProbeTraceCache(client *redis.Client) service.ProbeTraceCache {
	if client == nil {
		return nil
	}
	return &monitorProbeTraceCache{client: client.WithTimeout(monitorProbeRedisTimeout)}
}

func (c *monitorProbeTraceCache) SetProbeTrace(ctx context.Context, probeID string, data []byte, ttl time.Duration) error {
	return c.client.Set(ctx, monitorProbeTracePrefix+probeID, data, ttl).Err()
}

func (c *monitorProbeTraceCache) GetProbeTrace(ctx context.Context, probeID string) ([]byte, error) {
	return c.client.Get(ctx, monitorProbeTracePrefix+probeID).Bytes()
}
