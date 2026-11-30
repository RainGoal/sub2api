package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/claudepool"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type claudePoolBackend interface {
	claudePoolAccess
	Pool(context.Context, bool) (service.ClaudePoolResponse, error)
	QueryRequests(context.Context, claudepool.LogQuery) (service.ClaudePoolQueryResponse, error)
	QueryBans(context.Context, string) (service.ClaudePoolQueryResponse, error)
	GetSettings(context.Context) (service.ClaudePoolSettingsView, error)
	UpdateSettings(context.Context, service.ClaudePoolSettingsInput) (service.ClaudePoolSettingsView, error)
	Check(context.Context, string) (service.ClaudePoolCheckResult, error)
}

type ClaudePoolHandler struct {
	pool claudePoolBackend
}

func NewClaudePoolHandler(pool *service.ClaudePoolService) *ClaudePoolHandler {
	return &ClaudePoolHandler{pool: pool}
}

func (h *ClaudePoolHandler) RequirePermission(code string) gin.HandlerFunc {
	return func(c *gin.Context) {
		user := middleware.GetAuthenticatedUser(c)
		if user == nil {
			c.Abort()
			response.Unauthorized(c, "User not authenticated")
			return
		}
		if !hasClaudePoolPermission(user, code) {
			c.Abort()
			response.ErrorWithDetails(c, http.StatusForbidden, "Permission denied", "PERMISSION_DENIED", nil)
			return
		}
		if err := h.pool.AccessStatus(c.Request.Context()); err != nil {
			c.Abort()
			writeClaudePoolError(c, err)
			return
		}
		c.Next()
	}
}

func (h *ClaudePoolHandler) Pool(c *gin.Context) {
	includeBalance := hasClaudePoolPermission(middleware.GetAuthenticatedUser(c), domain.PermClaudePoolBalance)
	data, err := h.pool.Pool(c.Request.Context(), includeBalance)
	respondClaudePool(c, data, err)
}

func (h *ClaudePoolHandler) QueryRequests(c *gin.Context) {
	query, ok := bindClaudePoolJSON[claudepool.LogQuery](c)
	if !ok {
		return
	}
	if err := claudepool.ValidateLogQuery(query); err != nil {
		writeClaudePoolError(c, err)
		return
	}
	data, err := h.pool.QueryRequests(c.Request.Context(), *query)
	respondClaudePool(c, data, err)
}

func (h *ClaudePoolHandler) QueryBans(c *gin.Context) {
	query, ok := bindClaudePoolJSON[struct {
		SessionID string `json:"session_id"`
	}](c)
	if !ok {
		return
	}
	if err := claudepool.ValidateBanSession(query.SessionID); err != nil {
		writeClaudePoolError(c, err)
		return
	}
	data, err := h.pool.QueryBans(c.Request.Context(), query.SessionID)
	respondClaudePool(c, data, err)
}

func (h *ClaudePoolHandler) GetSettings(c *gin.Context) {
	data, err := h.pool.GetSettings(c.Request.Context())
	respondClaudePool(c, data, err)
}

func (h *ClaudePoolHandler) UpdateSettings(c *gin.Context) {
	input, ok := bindClaudePoolJSON[service.ClaudePoolSettingsInput](c)
	if !ok {
		return
	}
	data, err := h.pool.UpdateSettings(c.Request.Context(), *input)
	respondClaudePool(c, data, err)
}

func (h *ClaudePoolHandler) Check(c *gin.Context) {
	input, ok := bindClaudePoolJSON[struct {
		Scope string `json:"scope"`
	}](c)
	if !ok {
		return
	}
	data, err := h.pool.Check(c.Request.Context(), input.Scope)
	respondClaudePool(c, data, err)
}

func bindClaudePoolJSON[T any](c *gin.Context) (*T, bool) {
	body := http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
	decoder := json.NewDecoder(body)
	decoder.DisallowUnknownFields()
	var input *T
	if err := decoder.Decode(&input); err == nil && input != nil {
		var extra json.RawMessage
		if decoder.Decode(&extra) == io.EOF {
			return input, true
		}
	}
	response.ErrorWithDetails(c, http.StatusBadRequest, "Invalid JSON request", "INVALID_REQUEST", nil)
	return nil, false
}

func respondClaudePool(c *gin.Context, data any, err error) {
	if err != nil {
		writeClaudePoolError(c, err)
		return
	}
	response.Success(c, data)
}

func writeClaudePoolError(c *gin.Context, err error) {
	var gatewayErr *claudepool.Error
	if !errors.As(err, &gatewayErr) {
		response.ErrorFrom(c, err)
		return
	}
	metadata := map[string]string{}
	if gatewayErr.RequestID != "" {
		metadata["request_id"] = gatewayErr.RequestID
	}
	if gatewayErr.RetryAfter > 0 {
		retryAfter := strconv.Itoa(gatewayErr.RetryAfter)
		metadata["retry_after"] = retryAfter
		c.Header("Retry-After", retryAfter)
	}
	response.ErrorWithDetails(c, gatewayErr.Status, gatewayErr.Message, gatewayErr.Code, metadata)
}
