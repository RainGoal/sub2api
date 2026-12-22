package service

import (
	"bytes"
	"encoding/json/jsontext"
	"io"
)

// jsontext reads directly from a bytes.Buffer and rejects duplicate names
// (including escaped aliases), invalid UTF-8 and malformed skipped values.
// Never materialize input text, inline images or function schemas as strings.
func timeoutReplayRisk(body []byte) string {
	if len(body) == 0 {
		return "body_unavailable"
	}
	d := jsontext.NewDecoder(bytes.NewBuffer(body))
	if reason := replayObject(d, "request"); reason != "" {
		return reason
	}
	if _, err := d.ReadToken(); err != io.EOF {
		return "ambiguous_json"
	}
	return ""
}

func replayList(d *jsontext.Decoder, role string) string {
	if d.PeekKind() != '[' {
		return "ambiguous_json"
	}
	if _, err := d.ReadToken(); err != nil {
		return "ambiguous_json"
	}
	for d.PeekKind() != ']' {
		if reason := replayObject(d, role); reason != "" {
			return reason
		}
	}
	if _, err := d.ReadToken(); err != nil {
		return "ambiguous_json"
	}
	return ""
}

// Borrow ordinary names until the next decoder call. Only escaped names
// need a separate decoding buffer, even for a very long array of messages.
func replayName(d *jsontext.Decoder) ([]byte, bool) {
	if d.PeekKind() != '"' {
		return nil, false
	}
	raw, err := d.ReadValue()
	if err != nil || len(raw) > 1024 {
		return nil, false
	}
	if bytes.IndexByte(raw, '\\') < 0 {
		return raw[1 : len(raw)-1], true
	}
	name, err := jsontext.AppendUnquote(nil, raw)
	return name, err == nil
}

func replayObject(d *jsontext.Decoder, role string) string {
	if d.PeekKind() != '{' || d.StackDepth() > 128 {
		return "ambiguous_json"
	}
	if _, err := d.ReadToken(); err != nil {
		return "ambiguous_json"
	}
	var hasType, needsChildren, nested bool
	for d.PeekKind() != '}' {
		rawKey, ok := replayName(d)
		if !ok {
			return "ambiguous_json"
		}
		key := string(rawKey)
		switch key {
		case "type":
			value, valid := replayName(d)
			if !valid || len(value) == 0 {
				return "ambiguous_json"
			}
			hasType = true
			var risk string
			needsChildren, risk = replayKind(role, value)
			if risk != "" {
				return risk
			}
		case "previous_response_id", "conversation", "background", "web_search_options", "prompt",
			"file_id", "vector_store_ids", "container_id", "encrypted_content", "response_id", "item_id":
			value, err := d.ReadValue()
			if err != nil {
				return "ambiguous_json"
			}
			if !bytes.Equal(value, []byte("null")) && !bytes.Equal(value, []byte("false")) && !bytes.Equal(value, []byte(`""`)) {
				return "stateful_context"
			}
		case "tools", "children", "additional_tools":
			if nested || (role == "request" && key != "tools") || (role == "tool" && key == "additional_tools") {
				return "ambiguous_json"
			}
			nested = true
			if reason := replayList(d, "tool"); reason != "" {
				return reason
			}
		case "tool_choice":
			if d.PeekKind() == '{' {
				if reason := replayObject(d, "tool"); reason != "" {
					return reason
				}
			} else if d.PeekKind() == '"' {
				value, valid := replayName(d)
				name := string(value)
				if !valid || (name != "auto" && name != "required" && name != "none") {
					return "unknown_tool"
				}
			} else if d.PeekKind() != 'n' || d.SkipValue() != nil {
				return "ambiguous_json"
			}
		case "input", "content", "output":
			if d.PeekKind() == '[' {
				if reason := replayList(d, "item"); reason != "" {
					return reason
				}
			} else if (d.PeekKind() != '"' && d.PeekKind() != 'n') || d.SkipValue() != nil {
				return "ambiguous_json"
			}
		default:
			if d.SkipValue() != nil {
				return "ambiguous_json"
			}
		}
	}
	if _, err := d.ReadToken(); err != nil {
		return "ambiguous_json"
	}
	if (role == "tool" && !hasType) || (role != "request" && nested != needsChildren) {
		return "ambiguous_json"
	}
	return ""
}

// Classify before the next decoder read so no string must be retained per
// array element. Only namespace and additional_tools carry nested definitions.
func replayKind(role string, kind []byte) (needsChildren bool, risk string) {
	switch role {
	case "tool":
		switch string(kind) {
		case "function", "custom":
		case "namespace":
			return true, ""
		case "web_search", "web_search_preview", "file_search", "code_interpreter", "image_generation", "computer_use_preview", "mcp":
			return false, "hosted_tool"
		default:
			return false, "unknown_tool"
		}
	case "item":
		switch string(kind) {
		case "item_reference", "file", "file_reference", "reference":
			return false, "stateful_context"
		case "additional_tools":
			return true, ""
		case "message", "agent_message", "input_text", "output_text", "input_image", "input_file",
			"reasoning", "function_call", "function_call_output", "custom_tool_call", "custom_tool_call_output":
		default:
			return false, "unknown_item"
		}
	}
	return false, ""
}
