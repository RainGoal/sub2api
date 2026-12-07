package repository

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestMonitorProbeTraceCacheSharedRedisTTL(t *testing.T) {
	redisServer := miniredis.RunT(t)
	writer := redis.NewClient(&redis.Options{Addr: redisServer.Addr()})
	t.Cleanup(func() { require.NoError(t, writer.Close()) })
	reader := redis.NewClient(&redis.Options{Addr: redisServer.Addr()})
	t.Cleanup(func() { require.NoError(t, reader.Close()) })
	ctx := context.Background()
	payload := []byte(`{"group_id":1,"attempts":[]}`)
	require.NoError(t, NewMonitorProbeTraceCache(writer).SetProbeTrace(ctx, "probe", payload, 2*time.Minute))
	require.Equal(t, 2*time.Minute, redisServer.TTL("monitor:probe_trace:probe"))
	data, err := NewMonitorProbeTraceCache(reader).GetProbeTrace(ctx, "probe")
	require.NoError(t, err)
	require.Equal(t, payload, data)
	redisServer.FastForward(2 * time.Minute)
	_, err = NewMonitorProbeTraceCache(reader).GetProbeTrace(ctx, "probe")
	require.ErrorIs(t, err, redis.Nil)
}
