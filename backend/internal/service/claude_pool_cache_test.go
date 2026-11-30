package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/claudepool"
	"github.com/stretchr/testify/require"
)

const claudePoolTestBalance = `{"currency":"USD","balance":"12.30","min_balance":"0","today_cost":"1.23","week_cost":"6.45","suspended":false,"billing_exempt":false}`

type claudePoolProviderStub struct {
	claudepool.Provider
	nodes   func(context.Context, int, int) (claudepool.NodePage, error)
	balance func(context.Context) (json.RawMessage, error)
}

func (p *claudePoolProviderStub) Nodes(ctx context.Context, page, size int) (claudepool.NodePage, error) {
	return p.nodes(ctx, page, size)
}

func (p *claudePoolProviderStub) Balance(ctx context.Context) (json.RawMessage, error) {
	if p.balance != nil {
		return p.balance(ctx)
	}
	return json.RawMessage(claudePoolTestBalance), nil
}

func claudePoolTestNode(id int) json.RawMessage {
	return json.RawMessage(fmt.Sprintf(`{
		"id":"node-%d","name":"test","remark":"","platform":"claude","state":"active",
		"updated_at":"2026-11-30T00:00:00Z","enabled":true,"online":true,"risk_pool":false,
		"limits":{"max_concurrent":1,"rpm_limit":60},"slots":{"active":0,"limit":1},
		"quota":{"today_requests":0,"today_cache_hit_rate":null,"fable_exhausted":false,
			"five_hour_utilization":null,"seven_day_utilization":null,"fable_utilization":null,
			"five_hour_reset_at":null,"seven_day_reset_at":null,"fable_reset_at":null}
	}`, id))
}

func TestClaudePoolCacheCoalescesConcurrentRefreshes(t *testing.T) {
	started := make(chan struct{}, 1)
	proceed := make(chan struct{})
	var nodesCalls, balanceCalls atomic.Int32
	cache := &poolCache{ttl: 30 * time.Second, provider: &claudePoolProviderStub{
		nodes: func(ctx context.Context, _, _ int) (claudepool.NodePage, error) {
			if nodesCalls.Add(1) == 1 {
				started <- struct{}{}
			}
			select {
			case <-ctx.Done():
				return claudepool.NodePage{}, ctx.Err()
			case <-proceed:
				return claudepool.NodePage{Total: 1, Items: []json.RawMessage{claudePoolTestNode(1)}}, nil
			}
		},
		balance: func(context.Context) (json.RawMessage, error) {
			balanceCalls.Add(1)
			return json.RawMessage(claudePoolTestBalance), nil
		},
	}}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	const callers = 16
	var wg sync.WaitGroup
	type response struct {
		pool ClaudePoolResponse
		err  error
	}
	responses := make(chan response, callers)
	for range callers {
		wg.Go(func() {
			pool, err := cache.get(ctx, true)
			responses <- response{pool: pool, err: err}
		})
	}
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("refresh did not start")
	}
	close(proceed)
	wg.Wait()
	close(responses)
	for result := range responses {
		require.NoError(t, result.err)
		require.False(t, result.pool.Meta.Stale)
		require.Equal(t, 1, result.pool.Data.Total)
		require.JSONEq(t, claudePoolTestBalance, string(result.pool.Data.Balance))
		fetched, err := time.Parse(time.RFC3339Nano, result.pool.Meta.FetchedAt)
		require.NoError(t, err)
		expires, err := time.Parse(time.RFC3339Nano, result.pool.Meta.ExpiresAt)
		require.NoError(t, err)
		require.Equal(t, 30*time.Second, expires.Sub(fetched))
	}
	require.EqualValues(t, 1, nodesCalls.Load())
	require.EqualValues(t, 1, balanceCalls.Load())
}

func TestClaudePoolCacheKeepsStaleDataAndRedactsBalancePerCaller(t *testing.T) {
	ctx := t.Context()
	svc := NewClaudePoolService(&claudePoolSettingsRepoStub{}, newClaudePoolTestCipher(t))
	fail := false
	var nodesCalls atomic.Int32
	degraded := claudepool.Failure("UPSTREAM_UNAVAILABLE", "Upstream gateway is temporarily unavailable.", http.StatusBadGateway)
	stub := &claudePoolProviderStub{
		nodes: func(context.Context, int, int) (claudepool.NodePage, error) {
			nodesCalls.Add(1)
			if fail {
				return claudepool.NodePage{}, degraded
			}
			return claudepool.NodePage{Total: 1, Items: []json.RawMessage{claudePoolTestNode(42)}}, nil
		},
		balance: func(context.Context) (json.RawMessage, error) {
			if fail {
				return nil, degraded
			}
			return json.RawMessage(claudePoolTestBalance), nil
		},
	}
	svc.newProvider = func(_, _, _ string) (claudepool.Provider, error) { return stub, nil }
	_, err := svc.UpdateSettings(ctx, testClaudePoolInput(true))
	require.NoError(t, err)

	fresh, err := svc.Pool(ctx, true)
	require.NoError(t, err)
	require.False(t, fresh.Meta.Stale)
	require.Empty(t, fresh.Warnings)
	require.NotNil(t, fresh.Data.Balance)

	restrictedFresh, err := svc.Pool(ctx, false)
	require.NoError(t, err)
	serialized, err := json.Marshal(restrictedFresh)
	require.NoError(t, err)
	require.Contains(t, string(serialized), `"balance":null`)
	require.Contains(t, string(serialized), `"warnings":[]`)
	require.EqualValues(t, 1, nodesCalls.Load())

	runtime, err := svc.currentRuntime(ctx)
	require.NoError(t, err)
	fail = true
	runtime.cache.mu.Lock()
	runtime.cache.next = time.Time{}
	runtime.cache.mu.Unlock()
	restrictedStale, err := svc.Pool(ctx, false)
	require.NoError(t, err)
	require.True(t, restrictedStale.Meta.Stale)
	require.Nil(t, restrictedStale.Data.Balance)
	require.Equal(t, fresh.Data.Nodes, restrictedStale.Data.Nodes)
	require.Len(t, restrictedStale.Warnings, 1)
	require.Equal(t, "NODES_STALE", restrictedStale.Warnings[0].Code)

	privilegedStale, err := svc.Pool(ctx, true)
	require.NoError(t, err)
	require.True(t, privilegedStale.Meta.Stale)
	require.Equal(t, fresh.Meta.FetchedAt, privilegedStale.Meta.FetchedAt)
	require.Equal(t, fresh.Data, privilegedStale.Data)
	require.Len(t, privilegedStale.Warnings, 2)
	require.Equal(t, "BALANCE_UNAVAILABLE", privilegedStale.Warnings[1].Code)
	require.EqualValues(t, 2, nodesCalls.Load())
}

func TestClaudePoolCacheHidesBalanceOnlyRefreshFailure(t *testing.T) {
	var nodeCalls, balanceCalls atomic.Int32
	cache := &poolCache{ttl: 30 * time.Second, provider: &claudePoolProviderStub{
		nodes: func(context.Context, int, int) (claudepool.NodePage, error) {
			node := claudePoolTestNode(int(nodeCalls.Add(1)))
			return claudepool.NodePage{Total: 1, Items: []json.RawMessage{node}}, nil
		},
		balance: func(context.Context) (json.RawMessage, error) {
			if balanceCalls.Add(1) == 1 {
				return json.RawMessage(claudePoolTestBalance), nil
			}
			return nil, claudepool.Failure("UPSTREAM_UNAVAILABLE", "Upstream gateway is temporarily unavailable.", http.StatusBadGateway)
		},
	}}
	ctx := t.Context()
	fresh, err := cache.get(ctx, true)
	require.NoError(t, err)
	require.False(t, fresh.Meta.Stale)
	cache.mu.Lock()
	cache.next = time.Time{}
	cache.mu.Unlock()

	nodesOnly, err := cache.get(ctx, false)
	require.NoError(t, err)
	require.False(t, nodesOnly.Meta.Stale)
	require.Equal(t, []json.RawMessage{claudePoolTestNode(2)}, nodesOnly.Data.Nodes)
	require.NotNil(t, nodesOnly.Warnings)
	require.Empty(t, nodesOnly.Warnings)
	require.Nil(t, nodesOnly.Data.Balance)

	withBalance, err := cache.get(ctx, true)
	require.NoError(t, err)
	require.True(t, withBalance.Meta.Stale)
	require.Equal(t, nodesOnly.Data.Nodes, withBalance.Data.Nodes)
	require.Equal(t, fresh.Data.Balance, withBalance.Data.Balance)
	require.Len(t, withBalance.Warnings, 1)
	require.Equal(t, "BALANCE_UNAVAILABLE", withBalance.Warnings[0].Code)
	require.EqualValues(t, 2, balanceCalls.Load())
}

func TestClaudePoolNodePagination(t *testing.T) {
	firstPage := make([]json.RawMessage, claudePoolPageSize)
	for i := range firstPage {
		firstPage[i] = claudePoolTestNode(i)
	}
	nextNode := claudePoolTestNode(claudePoolPageSize)
	for _, tt := range []struct {
		name     string
		pages    []claudepool.NodePage
		wantCode string
	}{
		{
			name: "complete",
			pages: []claudepool.NodePage{
				{Total: claudePoolPageSize + 1, Items: firstPage},
				{Total: claudePoolPageSize + 1, Items: []json.RawMessage{nextNode}},
			},
		},
		{
			name: "duplicate across pages",
			pages: []claudepool.NodePage{
				{Total: claudePoolPageSize + 1, Items: firstPage},
				{Total: claudePoolPageSize + 1, Items: []json.RawMessage{firstPage[0]}},
			},
			wantCode: "INVALID_RESPONSE",
		},
		{
			name: "total changed",
			pages: []claudepool.NodePage{
				{Total: claudePoolPageSize + 1, Items: firstPage},
				{Total: claudePoolPageSize + 2, Items: []json.RawMessage{nextNode}},
			},
			wantCode: "NODES_CHANGED",
		},
		{
			name:     "incomplete",
			pages:    []claudepool.NodePage{{Total: 2, Items: []json.RawMessage{nextNode}}},
			wantCode: "INVALID_RESPONSE",
		},
		{
			name:     "over limit",
			pages:    []claudepool.NodePage{{Total: claudePoolMaxNodes + 1, Items: firstPage}},
			wantCode: "NODE_LIMIT_EXCEEDED",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			stub := &claudePoolProviderStub{nodes: func(_ context.Context, page, size int) (claudepool.NodePage, error) {
				calls++
				require.Equal(t, claudePoolPageSize, size)
				require.Equal(t, calls, page)
				require.LessOrEqual(t, page, len(tt.pages))
				return tt.pages[page-1], nil
			}}
			result, err := allClaudePoolNodes(t.Context(), stub)
			require.Equal(t, len(tt.pages), calls)
			if tt.wantCode == "" {
				require.NoError(t, err)
				require.Len(t, result, claudePoolPageSize+1)
				require.Equal(t, nextNode, result[claudePoolPageSize])
			} else {
				require.Nil(t, result)
				require.Equal(t, tt.wantCode, claudePoolErrorDetail(err).Code)
			}
		})
	}
}
