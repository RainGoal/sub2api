package claudepool

import (
	"context"
	"encoding/json"
)

// Provider keeps the browser contract independent from the encrypted transport.
type Provider interface {
	Balance(context.Context) (json.RawMessage, error)
	Nodes(context.Context, int, int) (NodePage, error)
	Logs(context.Context, LogQuery) (json.RawMessage, error)
	Bans(context.Context, string) (json.RawMessage, error)
}

type NodePage struct {
	Total int               `json:"total"`
	Items []json.RawMessage `json:"items"`
}

type LogQuery struct {
	RequestID         string `json:"request_id,omitempty"`
	UpstreamRequestID string `json:"upstream_request_id,omitempty"`
	SessionID         string `json:"session_id,omitempty"`
	From              int64  `json:"from,omitempty"`
	To                int64  `json:"to,omitempty"`
	Cursor            string `json:"cursor,omitempty"`
	PageSize          int    `json:"page_size,omitempty"`
}

type Error struct {
	Code       string `json:"code"`
	Message    string `json:"message"`
	RequestID  string `json:"request_id,omitempty"`
	RetryAfter int    `json:"retry_after,omitempty"`
	Status     int    `json:"-"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

func Failure(code, message string, status int) *Error {
	return &Error{Code: code, Message: message, Status: status}
}
