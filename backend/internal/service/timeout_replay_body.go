package service

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
)

// This limit applies only to the legacy request inspection. Response staging,
// SSE line limits and WebSocket frames have independent limits.
const timeoutReplayReadLimit = 8 << 20

// A fresh reader per open, all borrowing the exact same immutable JSON. Only
// the two Responses builders can attest to the route and final representation.
type responsesJSONBody struct {
	reader *bytes.Reader
	data   []byte
	route  string
}

func (*responsesJSONBody) Close() error                 { return nil }
func (b *responsesJSONBody) Read(p []byte) (int, error) { return b.reader.Read(p) }

func newResponsesJSONRequest(ctx context.Context, url string, data []byte, route string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, nil)
	if err != nil {
		return nil, err
	}
	setResponsesJSONBody(req, data, route)
	return req, nil
}

func setResponsesJSONBody(req *http.Request, data []byte, route string) {
	open := func() (io.ReadCloser, error) {
		return &responsesJSONBody{bytes.NewReader(data), data, route}, nil
	}
	req.Body, _ = open()
	req.GetBody = open
	req.ContentLength = int64(len(data))
	req.Header.Del("Content-Length")
}

func responsesJSONView(req *http.Request) *responsesJSONBody {
	body, ok := req.Body.(*responsesJSONBody)
	if !ok || req.GetBody == nil || len(body.data) == 0 || body.reader.Len() != len(body.data) || req.ContentLength != int64(len(body.data)) {
		return nil
	}
	other, err := req.GetBody()
	if err != nil || other == nil {
		return nil
	}
	defer func() { _ = other.Close() }()
	view, ok := other.(*responsesJSONBody)
	if !ok || view.reader.Len() != len(body.data) || len(view.data) != len(body.data) || &view.data[0] != &body.data[0] {
		return nil
	}
	return body
}

type replayWireInfo struct {
	size          int
	route, reason string
}

type timeoutWire struct {
	replayWireInfo
	json []byte
}

func (a *timeoutAttempt) inspectWire(req *http.Request, plugin bool) timeoutWire {
	w := timeoutWire{replayWireInfo: replayWireInfo{size: -1, route: "other"}}
	if body := responsesJSONView(req); body != nil {
		w.size, w.route = len(body.data), body.route
		if plugin {
			w.route = "plugin"
		}
		switch {
		case a.unsafe:
			w.reason = "input_unsafe"
		case req.Method != http.MethodPost || !strings.HasSuffix(strings.TrimSuffix(req.URL.Path, "/"), "/responses") ||
			(w.route != "native" && w.route != "passthrough") || req.Header.Get("Content-Encoding") != "":
			w.reason = "route_changed"
		case a.replay != nil && (a.replay.Active() || (a.policy.LargeRequestReplayMode != TimeoutReplayLegacy && w.size > timeoutReplayReadLimit)):
			w.json = body.data
		}
		// Preserve legacy behavior for small requests, including other routes.
		a.unsafe = a.unsafe || w.size > timeoutReplayReadLimit || timeoutUnsafeBody(body.data)
		if a.unsafe && w.size <= timeoutReplayReadLimit && w.reason == "" {
			w.reason = "wire_unsafe"
		}
		return w
	}
	w.reason = "body_unavailable"
	// A changed Body/GetBody pair is no longer a trustworthy representation.
	// In particular a shorter replacement GetBody must not authorize a
	// replay of the original, larger Body.
	if a.replay != nil && a.policy.LargeRequestReplayMode != TimeoutReplayLegacy {
		if _, changed := req.Body.(*responsesJSONBody); changed || req.GetBody == nil {
			a.unsafe = true
			return w
		}
	}
	if req.GetBody == nil || a.unsafe {
		return w
	}
	body, err := req.GetBody()
	if err != nil || body == nil {
		a.unsafe = true
		return w
	}
	defer func() { _ = body.Close() }()
	wire, err := io.ReadAll(io.LimitReader(body, timeoutReplayReadLimit+1))
	if len(wire) > timeoutReplayReadLimit {
		w.reason = "fallback_too_large"
	}
	incomplete := a.replay != nil && a.policy.LargeRequestReplayMode != TimeoutReplayLegacy && req.ContentLength > 0 && req.ContentLength != int64(len(wire))
	a.unsafe = err != nil || incomplete || len(wire) > timeoutReplayReadLimit || timeoutUnsafeBody(wire)
	return w
}
