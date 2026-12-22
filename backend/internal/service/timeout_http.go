package service

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/tidwall/gjson"
)

// Run before any protocol adapter can commit headers, prelude bytes or usage.
// Reinsert exactly the consumed bytes for the original parser after success.
func timeoutHTTP(req *http.Request, svc *TimeoutService, id int64, send func(*http.Request) (*http.Response, error)) (*http.Response, error) {
	return timeoutHTTPRoute(req, svc, id, false, send)
}

func timeoutHTTPRoute(req *http.Request, svc *TimeoutService, id int64, plugin bool, send func(*http.Request) (*http.Response, error)) (*http.Response, error) {
	ctx := req.Context()
	a := currentTimeoutAttempt(ctx)
	if a == nil || !a.replay.Active() {
		if err := checkTimeoutDispatch(ctx, svc, 0, id); err != nil {
			return nil, err
		}
	} else if a.event.AccountID != id || svc != a.service {
		return nil, a.replay.block("route_changed")
	}
	if a == nil || a.event.AccountID != id {
		return send(req)
	}
	wire := a.inspectWire(req, plugin)
	if err := a.checkReplayDispatch(ctx, wire); err != nil {
		return nil, err
	}
	if err := a.start(); err != nil {
		return nil, err
	}
	wireCtx, cancel := context.WithCancel(ctx)
	stopClient := context.AfterFunc(a.client, cancel)
	timer := time.AfterFunc(time.Until(a.deadline), cancel)
	if e := a.replaySwitch; e != nil {
		defer a.flushReplaySwitch()
		recordReplayDecision(*e, a.policy.LargeRequestReplayMode, a.replay.target, "switch", "started")
	}
	resp, err := send(req.WithContext(wireCtx))
	timedOut := !timer.Stop() || !time.Now().Before(a.deadline)
	if timedOut || err != nil || resp == nil || resp.Body == nil || a.client.Err() != nil {
		stopClient()
		cancel()
		if resp != nil && resp.Body != nil {
			_ = resp.Body.Close()
		}
		if timedOut {
			return nil, a.expiredWire("response_headers", true, wire, resp == nil)
		}
		if a.client.Err() != nil {
			return nil, a.client.Err()
		}
		return resp, err
	}
	source := resp.Body
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		// Closing is necessary for bodies backed by a pipe or plugin that do
		// not unblock when the transport context is canceled.
		closeBody := sync.OnceFunc(func() { cancel(); _ = source.Close() })
		stopBody := context.AfterFunc(a.client, closeBody)
		timer = time.AfterFunc(time.Until(a.deadline), closeBody)
		reader := bufio.NewReader(source)
		var prefix bytes.Buffer
		readErr := firstOutputPrefix(reader, &prefix, strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream"))
		timedOut = !timer.Stop()
		stopBody()
		if timedOut || a.client.Err() != nil {
			stopClient()
			cancel()
			if timedOut {
				closeBody()
				return nil, a.expiredWire("semantic_output", true, wire, wire.json != nil && readErr != nil && replaySafePrelude(prefix.Bytes()))
			}
			return nil, a.client.Err()
		}
		var tail io.Reader = reader
		if readErr != nil && readErr != io.EOF {
			tail = timeoutReadError{readErr}
		}
		resp.Body = struct {
			io.Reader
			io.Closer
		}{io.MultiReader(&prefix, tail), source}
	}
	stopClient()
	resp.Body = &openAIRequestContextReadCloser{ReadCloser: resp.Body, cleanup: cancel}
	return resp, nil
}

// Keep the original read failure visible to stream and billing handlers.
type timeoutReadError struct{ err error }

func (r timeoutReadError) Read([]byte) (int, error) { return 0, r.err }

// Bound pre-output buffering. Unknown events and oversized preludes pass
// through immediately and disable replay. A partial SSE frame never counts.
func firstOutputPrefix(r *bufio.Reader, prefix *bytes.Buffer, sse bool) error {
	start := 0
	for prefix.Len() < openAIFirstOutputStageMaxBytes {
		line, err := r.ReadSlice('\n')
		_, _ = prefix.Write(line)
		if err != nil && err != bufio.ErrBufferFull {
			return err
		}
		if !sse {
			if start == 0 && len(bytes.TrimSpace(prefix.Bytes())) > 0 {
				b := bytes.TrimSpace(prefix.Bytes())
				sse = bytes.HasPrefix(b, []byte("data:")) || bytes.HasPrefix(b, []byte("event:")) || b[0] == ':'
				if !sse {
					start = -1
				}
			}
			if !sse {
				continue
			}
		}
		if err != nil || !bytes.HasSuffix(prefix.Bytes(), []byte("\n\n")) && !bytes.HasSuffix(prefix.Bytes(), []byte("\r\n\r\n")) {
			continue
		}
		kind, payload := collaborationSSEEvent(prefix.Bytes()[start:])
		start = prefix.Len()
		if len(payload) > 0 && !timeoutPrelude(kind, payload) {
			return nil
		}
	}
	return nil
}

func timeoutPrelude(kind string, payload []byte) bool {
	if !gjson.ValidBytes(payload) {
		return false
	}
	root := gjson.ParseBytes(payload)
	if kind == "" {
		kind = root.Get("type").String()
	}
	switch kind {
	case "response.queued", "response.created", "response.in_progress", "response.metadata", "ping", "keepalive":
		return !collaborationPayloadHasOutput(payload) && blankStreamEnvelopeKnown(payload)
	case "response.output_item.added", "response.output_item.done":
		item := root.Get("item")
		if item.Get("type").String() != "message" || !collaborationOnlyFields(item, "id type status role content") {
			return false
		}
		for _, part := range item.Get("content").Array() {
			if part.Get("type").String() != "output_text" || strings.TrimSpace(part.Get("text").String()) != "" || !collaborationOnlyFields(part, "type text annotations logprobs") {
				return false
			}
		}
		return true
	case "response.content_part.added", "response.content_part.done":
		return root.Get("part.type").String() == "output_text" && strings.TrimSpace(root.Get("part.text").String()) == ""
	case "response.output_text.delta", "response.output_text.done":
		return collaborationOnlyFields(root, "type sequence_number response_id item_id output_index content_index delta text logprobs obfuscation") && strings.TrimSpace(root.Get("delta").String()+root.Get("text").String()) == ""
	case "message_start":
		return len(root.Get("message.content").Array()) == 0
	case "content_block_start":
		return root.Get("content_block.type").String() == "text" && root.Get("content_block.text").String() == ""
	case "content_block_delta":
		return root.Get("delta.type").String() == "text_delta" && strings.TrimSpace(root.Get("delta.text").String()) == ""
	case "":
		choices := root.Get("choices")
		if !choices.IsArray() {
			return false
		}
		for _, choice := range choices.Array() {
			delta := choice.Get("delta")
			if !delta.IsObject() || !collaborationOnlyFields(delta, "role content") || strings.TrimSpace(delta.Get("content").String()) != "" || choice.Get("finish_reason").String() != "" {
				return false
			}
		}
		return true
	}
	return false
}

func (s *GatewayService) doTimeoutUpstream(req *http.Request, proxy string, account *Account, profile *tlsfingerprint.Profile) (*http.Response, error) {
	return timeoutHTTP(req, s.timeoutService, account.ID, func(wire *http.Request) (*http.Response, error) {
		return s.httpUpstream.DoWithTLS(wire, proxy, account.ID, account.Concurrency, profile)
	})
}
