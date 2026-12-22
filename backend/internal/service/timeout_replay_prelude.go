package service

import (
	"bytes"
	"encoding/json/jsontext"

	"github.com/tidwall/gjson"
)

// Re-check only the timed-out large replay. The ordinary prefix parser is
// intentionally more permissive because it also handles other protocols.
// Require complete SSE frames. A silent body after headers is also safe.
func replaySafePrelude(prefix []byte) bool {
	var event string
	var data []byte
	comment := false
	for len(prefix) != 0 {
		line, rest, ok := bytes.Cut(prefix, []byte{'\n'})
		if !ok {
			return false
		}
		prefix = rest
		line = bytes.TrimSuffix(line, []byte{'\r'})
		if bytes.IndexByte(line, '\r') >= 0 {
			return false
		}
		switch {
		case len(line) == 0:
			if data == nil {
				if !comment || event != "" {
					return false
				}
			} else if !replaySafeEvent(event, data) {
				return false
			}
			event, data, comment = "", nil, false
		case line[0] == ':':
			comment = true
		case bytes.HasPrefix(line, []byte("event:")) && event == "" && len(line) < 128:
			event = string(bytes.TrimSpace(line[6:]))
			if event == "" {
				return false
			}
		case bytes.HasPrefix(line, []byte("data:")) && data == nil:
			data = bytes.TrimSpace(line[5:])
			if len(data) == 0 {
				return false
			}
		default:
			return false
		}
	}
	return event == "" && data == nil && !comment
}

func replaySafeEvent(event string, data []byte) bool {
	if !jsontext.Value(data).IsValid() {
		return false
	}
	root := gjson.ParseBytes(data)
	kind := root.Get("type").String()
	if event != "" && kind != "" && event != kind {
		return false
	}
	if kind == "" {
		kind = event
	}
	switch kind {
	case "ping", "keepalive", "response.created", "response.queued", "response.in_progress", "response.metadata":
	default:
		return false
	}
	for _, path := range []string{"usage", "response.usage", "error", "response.error", "response.completed_at", "response.incomplete_details", "message"} {
		if v := root.Get(path); v.Exists() && v.Type != gjson.Null {
			return false
		}
	}
	for _, path := range []string{"output", "response.output"} {
		if v := root.Get(path); v.Exists() && (!v.IsArray() || v.Get("#").Int() != 0) {
			return false
		}
	}
	switch root.Get("response.status").String() {
	case "", "queued", "in_progress":
		return timeoutPrelude(kind, data)
	}
	return false
}
