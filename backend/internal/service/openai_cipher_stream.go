package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// Keep only a candidate failure line until its terminating empty line. Prelude
// staging, timing, cancellation and output tracking stay with the stream reader.
type cipherFrame struct {
	pending     string
	bytes       int
	blocked     string
	event, data bool
	placeholder collaborationPlaceholder
	rawJSON     strings.Builder
	started     bool
}

func (g *openAIBlankStreamGuard) cipherBlock(payload []byte) string {
	if g == nil {
		return "unguarded"
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.pendingErrorLocked() != nil || g.closed || g.finished {
		return "deadline"
	}
	if g.blocked {
		return "output_or_unknown"
	}
	p := g.placeholder
	if !p.responseMatches(payload) || p.hasOutput(payload) {
		return "ambiguous"
	}
	return ""
}

func (f *cipherFrame) process(ctx context.Context, s *OpenAIGatewayService, c *gin.Context, account *Account, resp *http.Response, g *openAIBlankStreamGuard, line string, event string, drained bool, process func(string, bool)) bool {
	if f.pending != "" {
		pending := f.pending
		f.pending = ""
		data, _ := extractOpenAISSEDataLine(pending)
		payload := []byte(data)
		if line != "" {
			f.blocked = "ambiguous"
		}
		if f.blocked == "" {
			f.blocked = g.cipherBlock(payload)
			if g != nil && f.blocked == "" {
				g.mu.Lock()
				a := currentCipher(c)
				if !g.deadline.IsZero() && (a.deadline.IsZero() || g.deadline.Before(a.deadline)) {
					a.deadline = g.deadline
				}
				g.mu.Unlock()
			}
		}
		if s.decideCipher(ctx, c, account, resp, payload, true, f.blocked) {
			return true
		}
		process(pending, false)
	}
	if line == "" {
		f.bytes++
		f.event, f.data = false, false
		process(line, drained)
		return false
	}
	a := currentCipher(c)
	f.bytes += len(line) + 1
	if f.bytes >= openAIBlankStreamMaxBytes {
		f.blocked = "size_limit"
	}
	if _, ok := extractOpenAISSEEventLine(line); ok {
		if f.event || f.data {
			f.blocked = "ambiguous"
		}
		f.event = true
	} else if data, ok := extractOpenAISSEDataLine(line); ok {
		if f.data {
			f.blocked = "ambiguous"
		}
		f.data = true
		root := gjson.Parse(data)
		typ := root.Get("type").Str
		a.noteID(root.Get("response_id"))
		a.noteID(root.Get("response.id"))
		if a.idConflict {
			f.blocked = "ambiguous"
		}
		if event != "" && event != typ {
			f.blocked = "ambiguous"
		}
		switch typ {
		case "response.completed", "response.done":
			f.blocked = "completed"
		case "error":
			f.blocked = "bare_error"
		case "response.failed":
			if gjson.Get(data, "response.error.code").Str == "invalid_encrypted_content" || currentCipher(c).retried {
				if f.blocked == "" && a.staging() {
					f.pending = line
					return false
				}
				if f.blocked == "" && f.placeholder.hasOutput([]byte(data)) {
					f.blocked = "output_or_unknown"
				}
				s.decideCipher(ctx, c, account, resp, []byte(data), true, f.blocked)
			}
			f.blocked = "terminal"
		default:
			if f.blocked == "" {
				payload := []byte(data)
				r := root.Get("response")
				status := r.Get("status")
				if !gjson.Valid(data) || !cipherUnique(root, 0) || cipherUnsafeState(r) || status.Exists() && status.Str != "in_progress" && status.Str != "queued" ||
					r.Get("error").Type != gjson.Null || root.Get("error").Type != gjson.Null || !f.placeholder.responseMatches(payload) {
					f.blocked = "ambiguous"
				} else {
					switch typ {
					case "response.created", "response.queued", "response.in_progress", "response.metadata", "keepalive":
						if !blankStreamEnvelopeKnown(payload) || f.placeholder.hasOutput(payload) {
							f.blocked = "output_or_unknown"
						}
					default:
						if !f.placeholder.accept(typ, payload) {
							f.blocked = "output_or_unknown"
						}
					}
				}
			}
		}
	} else if !strings.HasPrefix(line, ":") {
		f.blocked = "unknown_event"
	}
	process(line, drained)
	return false
}

// Use the stream's existing bounded reader and timers. A JSON error on a
// streaming request is a protocol mismatch: return it without replay.
func (f *cipherFrame) rawDocument(line string) ([]byte, bool) {
	if f.started {
		return nil, false
	}
	if f.rawJSON.Len() == 0 && !strings.HasPrefix(strings.TrimSpace(line), "{") {
		if strings.TrimSpace(line) != "" {
			f.started = true
		}
		return nil, false
	}
	if f.rawJSON.Len()+len(line)+1 > openAIBlankStreamMaxBytes {
		f.started = true
		return nil, false
	}
	_, _ = f.rawJSON.WriteString(line)
	_ = f.rawJSON.WriteByte('\n')
	if !strings.HasSuffix(strings.TrimSpace(line), "}") {
		return nil, true
	}
	body := []byte(f.rawJSON.String())
	var compact bytes.Buffer
	if err := json.Compact(&compact, body); err != nil {
		return nil, true
	}
	f.started = true
	return compact.Bytes(), true
}

func cipherErrorPayload(payload []byte) []byte {
	root := gjson.ParseBytes(payload)
	if root.Get("response.error").Exists() {
		return []byte(root.Get("response").Raw)
	}
	if root.Get("code").Str == "invalid_encrypted_content" {
		return []byte(`{"error":` + root.Raw + `}`)
	}
	return payload
}
func isCipherError(payload []byte) bool {
	root := gjson.ParseBytes(payload)
	return cipherError(root).Get("code").Str == "invalid_encrypted_content" || root.Get("type").Str == "error" && root.Get("code").Str == "invalid_encrypted_content"
}

func (a *cipherAttempt) deliverFailure(c *gin.Context, account *Account, payload []byte, stream bool) error {
	err := errors.New("upstream response failed: invalid_encrypted_content")
	a.failed = true
	if c.Request.Context().Err() != nil || c.Writer.Written() || IsResponseCommitted(c) {
		return err
	}
	source := cipherErrorPayload(payload)
	msg := extractOpenAISSEErrorMessage(source)
	MarkResponseCommitted(c)
	if stream {
		model := gjson.GetBytes(a.original, "model").Str
		id := gjson.GetBytes(source, "id").Str
		failure := buildOpenAIResponseFailedSSE(id, model, 0, source, msg)
		if openAIClientPrivacyApplies(account) {
			removeOpenAIClientDiagnosticHeaders(c.Writer.Header())
			failure = buildOpenAIClientResponseFailedSSE(id, openAIClientRequestedModel(c, model), source, msg)
		}
		c.Writer.Header().Set("Content-Type", "text/event-stream")
		n, writeErr := c.Writer.WriteString(failure)
		a.deliveryFailed = writeErr != nil || n != len(failure)
		if !a.deliveryFailed {
			c.Writer.Flush()
		}
	} else {
		c.Writer.Header().Set("Content-Type", "application/json; charset=utf-8")
		writeOpenAIUpstreamClientError(c, http.StatusBadRequest, source, msg, account)
	}
	a.failureDelivered = !a.deliveryFailed && len(c.Errors) == 0 && c.Writer.Written()
	return err
}
