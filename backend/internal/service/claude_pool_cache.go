package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/claudepool"
)

const (
	claudePoolPageSize = 200
	claudePoolMaxNodes = 10000
)

type ClaudePoolWarning struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type ClaudePoolMeta struct {
	FetchedAt string `json:"fetched_at"`
	ExpiresAt string `json:"expires_at,omitempty"`
	Stale     bool   `json:"stale"`
	Mode      string `json:"mode"`
}

type ClaudePoolData struct {
	Nodes   []json.RawMessage `json:"nodes"`
	Total   int               `json:"total"`
	Balance json.RawMessage   `json:"balance"`
}

type ClaudePoolResponse struct {
	Data     ClaudePoolData      `json:"data"`
	Meta     ClaudePoolMeta      `json:"meta"`
	Warnings []ClaudePoolWarning `json:"warnings"`
}

type poolCache struct {
	mu       sync.Mutex
	provider claudepool.Provider
	ttl      time.Duration
	value    *ClaudePoolResponse
	err      error
	next     time.Time
	loading  chan struct{}
}

func (c *poolCache) get(ctx context.Context, includeBalance bool) (ClaudePoolResponse, error) {
	for {
		c.mu.Lock()
		if time.Now().Before(c.next) {
			value, err := c.value, c.err
			c.mu.Unlock()
			if value != nil {
				return value.forCaller(includeBalance), nil
			}
			return ClaudePoolResponse{}, err
		}
		if c.loading == nil {
			c.loading = make(chan struct{})
			go c.refresh()
		}
		done := c.loading
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return ClaudePoolResponse{}, claudePoolErrorDetail(ctx.Err())
		case <-done:
		}
	}
}

func (r *ClaudePoolResponse) forCaller(includeBalance bool) ClaudePoolResponse {
	// Assemble warnings separately. The cached node bytes are immutable.
	result := *r
	result.Warnings = slices.Clone(r.Warnings)
	if !includeBalance {
		result.Data.Balance = nil
		result.Warnings = slices.DeleteFunc(result.Warnings, func(w ClaudePoolWarning) bool {
			return w.Code == "BALANCE_UNAVAILABLE"
		})
		result.Meta.Stale = slices.ContainsFunc(result.Warnings, func(w ClaudePoolWarning) bool {
			return w.Code == "NODES_STALE"
		})
	}
	return result
}

func (c *poolCache) refresh() {
	ctx, cancel := context.WithTimeout(context.Background(), claudePoolRefreshTimeout)
	defer cancel()
	var nodes []json.RawMessage
	var balance json.RawMessage
	var nodeErr, balanceErr error
	var wg sync.WaitGroup
	wg.Go(func() { nodes, nodeErr = allClaudePoolNodes(ctx, c.provider) })
	wg.Go(func() { balance, balanceErr = c.provider.Balance(ctx) })
	wg.Wait()

	now := time.Now().UTC()
	c.mu.Lock()
	defer c.mu.Unlock()
	defer func() {
		close(c.loading)
		c.loading = nil
	}()
	c.next = now.Add(c.ttl)
	if nodeErr != nil && c.value == nil {
		c.err = nodeErr
		return
	}

	result := ClaudePoolResponse{
		Data: ClaudePoolData{Nodes: nodes, Total: len(nodes), Balance: balance},
		Meta: ClaudePoolMeta{
			FetchedAt: now.Format(time.RFC3339Nano),
			ExpiresAt: c.next.Format(time.RFC3339Nano),
			Stale:     nodeErr != nil || balanceErr != nil,
			Mode:      claudePoolMode,
		},
		Warnings: []ClaudePoolWarning{},
	}
	if nodeErr != nil {
		result.Data.Nodes = c.value.Data.Nodes
		result.Data.Total = c.value.Data.Total
		result.Meta.FetchedAt = c.value.Meta.FetchedAt
		result.Warnings = append(result.Warnings, ClaudePoolWarning{
			Code: "NODES_STALE", Message: "Showing the last available node data. " + claudePoolErrorDetail(nodeErr).Error(),
		})
	}
	if balanceErr != nil {
		result.Data.Balance = nil
		if c.value != nil {
			result.Data.Balance = c.value.Data.Balance
		}
		result.Warnings = append(result.Warnings, ClaudePoolWarning{
			Code: "BALANCE_UNAVAILABLE", Message: "Could not refresh the balance. " + claudePoolErrorDetail(balanceErr).Error(),
		})
	}
	c.value = &result
	c.err = nil
}

func allClaudePoolNodes(ctx context.Context, provider claudepool.Provider) ([]json.RawMessage, error) {
	nodes := make([]json.RawMessage, 0)
	seen := make(map[string]struct{})
	total := -1
	for page := 1; page <= claudePoolMaxNodes/claudePoolPageSize; page++ {
		result, err := provider.Nodes(ctx, page, claudePoolPageSize)
		if err != nil {
			return nil, err
		}
		if result.Total > claudePoolMaxNodes {
			return nil, claudepool.Failure("NODE_LIMIT_EXCEEDED", fmt.Sprintf("Claude Pool returned more than %d nodes.", claudePoolMaxNodes), http.StatusBadGateway)
		}
		if total == -1 {
			total = result.Total
		} else if total != result.Total {
			return nil, claudepool.Failure("NODES_CHANGED", "The Claude Pool node count changed during pagination. Please try again.", http.StatusServiceUnavailable)
		}
		if total < 0 || result.Items == nil || len(result.Items) > claudePoolPageSize || len(nodes)+len(result.Items) > total {
			return nil, claudepool.Failure("INVALID_RESPONSE", "Claude Pool node pagination is inconsistent.", http.StatusBadGateway)
		}
		for _, node := range result.Items {
			if err := claudepool.ValidateNode(node); err != nil {
				return nil, err
			}
			var identity struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal(node, &identity); err != nil {
				return nil, claudepool.Failure("INVALID_RESPONSE", "Claude Pool returned an invalid node.", http.StatusBadGateway)
			}
			if _, exists := seen[identity.ID]; exists {
				return nil, claudepool.Failure("INVALID_RESPONSE", "Claude Pool returned duplicate nodes.", http.StatusBadGateway)
			}
			seen[identity.ID] = struct{}{}
			nodes = append(nodes, node)
		}
		if len(nodes) == total {
			return nodes, nil
		}
		if len(result.Items) < claudePoolPageSize {
			return nil, claudepool.Failure("INVALID_RESPONSE", "Claude Pool returned an incomplete node page.", http.StatusBadGateway)
		}
	}
	return nil, claudepool.Failure("NODE_LIMIT_EXCEEDED", "Claude Pool node pagination exceeded its limit.", http.StatusBadGateway)
}
