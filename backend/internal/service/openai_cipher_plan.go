package service

import (
	"encoding/json"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// Locations refer to the final outbound array. A malformed hint must never
// expand a precise rejection into an unlocated batch.
var (
	cipherPosition = regexp.MustCompile(`\binput(?:\[([0-9]+)\]|\.([0-9]+))(?:\.encrypted_content)?`)
	cipherIndex    = regexp.MustCompile(`(?i)\binput\s+(?:item\s+)?(?:at\s+)?index\s+([0-9]+)\b`)
	cipherItemID   = regexp.MustCompile(`^(?:rs|amsg|cmp|comp|fc|msg|call)_[a-zA-Z0-9_-]+$`)
	cipherToken    = regexp.MustCompile(`[a-zA-Z0-9_-]+`)
	cipherHint     = regexp.MustCompile(`(?i)\b(?:input\s*(?:item\b|at\b|index\b|[#:0-9(])|(?:index|item(?:_id)?)\s*(?:is\b|at\b|id\b|[=:#0-9\[]))`)
)

func cipherLocation(errObj gjson.Result, items []gjson.Result) (int, bool) {
	byID := make(map[string]int, len(items))
	for i, item := range items {
		if id := item.Get("id").Str; id != "" {
			if _, dup := byID[id]; dup {
				return -1, false
			}
			byID[id] = i
		}
	}
	selected := -1
	match := func(i int) bool {
		if i < 0 || i >= len(items) || (selected >= 0 && selected != i) {
			return false
		}
		selected = i
		return true
	}
	for _, field := range []string{"param", "path", "message", "item_id"} {
		v := errObj.Get(field)
		if !v.Exists() || v.Type == gjson.Null {
			continue
		}
		if v.Type != gjson.String {
			return -1, false
		}
		value := strings.TrimSpace(v.Str)
		if value == "" {
			continue
		}
		if field == "message" {
			// Only an explicit index has the array's zero-based semantics.
			// An ordinal like "input #2" is ambiguous and must block recovery.
			value = cipherIndex.ReplaceAllString(value, "input[$1]")
		}
		lower := strings.ToLower(value)
		if strings.Contains(lower, "compaction") || strings.Contains(lower, "agent") || strings.Contains(lower, "function") || strings.Contains(lower, "tool") || strings.HasPrefix(lower, "{") {
			return -1, false
		}
		locs := cipherPosition.FindAllStringSubmatchIndex(value, -1)
		if cipherHint.MatchString(value) || len(locs) != len(openAICollaborationPathHint.FindAllStringIndex(lower, -1)) {
			return -1, false
		}
		if field != "message" && field != "item_id" && cipherPosition.FindString(value) != value {
			return -1, false
		}
		for _, m := range locs {
			suffix := value[m[1]:]
			if suffix != "" && !strings.ContainsRune(" \n\r\t,):;!?.", rune(suffix[0])) || strings.HasPrefix(suffix, ".") && len(suffix) > 1 && suffix[1] != ' ' {
				return -1, false
			}
			j := 2
			if m[j] < 0 {
				j = 4
			}
			i, err := strconv.Atoi(value[m[j]:m[j+1]])
			if err != nil || !match(i) {
				return -1, false
			}
		}
		switch field {
		case "item_id":
			i, ok := byID[value]
			if !ok || !match(i) {
				return -1, false
			}
		case "message":
			for _, token := range cipherToken.FindAllString(value, -1) {
				i, ok := byID[token]
				if ok && !match(i) || !ok && cipherItemID.MatchString(token) {
					return -1, false
				}
			}
			for id, i := range byID {
				if cipherToken.FindString(id) != id && strings.Contains(value, id) && !match(i) {
					return -1, false
				}
			}
		}
	}
	return selected, true
}

type cipherPlan struct {
	location               int
	body                   []byte
	reason                 string
	count, selected, empty int
}

func cipherSummary(item gjson.Result) (bool, bool) {
	v := item.Get("summary")
	if v.Exists() && !v.IsArray() {
		return false, false
	}
	visible := false
	for _, s := range v.Array() {
		if !collaborationOnlyFields(s, "type text") || s.Get("type").String() != "summary_text" || s.Get("text").Type != gjson.String {
			return false, false
		}
		visible = visible || strings.TrimSpace(s.Get("text").Str) != ""
	}
	return visible, true
}

// Validate only the protocol structure, not arbitrary user strings as JSON.
func cipherUnique(v gjson.Result, depth int) bool {
	if !v.IsObject() && !v.IsArray() {
		return true
	}
	if depth > 64 || v.IsObject() && hasDuplicateJSONObjectKeys(v) {
		return false
	}
	valid := true
	v.ForEach(func(_, x gjson.Result) bool { valid = cipherUnique(x, depth+1); return valid })
	return valid
}

func cipherSafeInput(body []byte) bool {
	if timeoutUnsafeBody(body) || cipherUnsafeState(gjson.ParseBytes(body)) || !cipherUnique(gjson.ParseBytes(body), 0) {
		return false
	}
	if !gjson.GetBytes(body, "input").IsArray() {
		return false
	}
	ids := map[string]bool{}
	calls := map[string]string{}
	for _, item := range gjson.GetBytes(body, "input").Array() {
		if !item.IsObject() {
			return false
		}
		kind := item.Get("type").String()
		if field := item.Get("id"); field.Exists() {
			if field.Str == "" || ids[field.Str] {
				return false
			}
			ids[field.Str] = true
		}
		if item.Get("item_id").Exists() || item.Get("reasoning_id").Exists() || kind == "reasoning" && item.Get("call_id").Exists() {
			return false
		}
		id := item.Get("call_id").Str
		switch kind {
		case "function_call", "custom_tool_call":
			if id == "" || calls[id] != "" {
				return false
			}
			calls[id] = kind + "_output"
		case "function_call_output", "custom_tool_call_output":
			if calls[id] != kind {
				return false
			}
			calls[id] = "done"
		case "reasoning", "message", "agent_message", "compaction", "compaction_summary", "additional_tools":
		case "":
			if !item.Get("role").Exists() {
				return false
			}
		default:
			return false
		}
	}
	for _, state := range calls {
		if state != "done" {
			return false
		}
	}
	return true
}

func cipherOtherContent(item gjson.Result) bool {
	if item.Get("encrypted_content").Exists() {
		return true
	}
	for _, v := range item.Get("content").Array() {
		if v.Get("encrypted_content").Exists() || v.Get("type").String() == "encrypted_content" {
			return true
		}
	}
	return false
}

func planCipherRecovery(p *CipherRecoverySettings, original, body []byte, errObj gjson.Result) cipherPlan {
	var plan cipherPlan
	skip := func(why string) cipherPlan { plan.reason = why; plan.body = nil; return plan }
	if !cipherSafeInput(original) || !cipherSafeInput(body) {
		return skip("unsafe_input")
	}
	items := gjson.GetBytes(body, "input").Array()
	before := gjson.GetBytes(original, "input").Array()
	if len(items) != len(before) {
		return skip("mapping")
	}
	// A store=false normalization strips rs_ IDs. Restore the alias only
	// for lookup, after verifying the same item and opaque value at this index.
	indexed := append([]gjson.Result(nil), items...)
	for i, old := range before {
		if old.Get("type").Str != "reasoning" || old.Get("id").Str == items[i].Get("id").Str {
			continue
		}
		if gjson.GetBytes(body, "store").Type != gjson.False || !strings.HasPrefix(old.Get("id").Str, "rs_") || items[i].Get("id").Exists() || items[i].Get("type").Str != "reasoning" || old.Get("encrypted_content").Str != items[i].Get("encrypted_content").Str {
			return skip("mapping")
		}
		indexed[i] = old
	}
	pos, valid := cipherLocation(errObj, indexed)
	plan.location = pos
	if !valid {
		return skip("conflict")
	}
	mixed := false
	var selected []int
	for i, item := range items {
		kind := item.Get("type").String()
		// A proven byte-level repair is the only permitted change to a protected
		// block. Keep identity, item type, position and every other field identical.
		if kind == "reasoning" || kind == "compaction" || kind == "compaction_summary" || kind == "agent_message" {
			prior, current := before[i].Get("encrypted_content"), item.Get("encrypted_content")
			if prior.Str != current.Str {
				if (pos >= 0 && pos != i) || plan.body != nil || prior.Str == "" || current.Str == "" || item.Get("id").Str == "" || item.Get("id").Str != before[i].Get("id").Str {
					return skip("mapping")
				}
				fixed, err := sjson.SetRaw(item.Raw, "encrypted_content", prior.Raw)
				if err != nil || fixed != before[i].Raw {
					return skip("mapping")
				}
				repaired, err := sjson.SetRawBytes(body, "input."+strconv.Itoa(i)+".encrypted_content", []byte(prior.Raw))
				if err != nil {
					return skip("diff")
				}
				plan.reason, plan.selected, plan.body = "restore", 1, repaired
				continue
			}
		}
		if kind != "reasoning" {
			if pos == i {
				return skip("conflict")
			}
			if kind == "compaction" || kind == "compaction_summary" || kind == "agent_message" || strings.HasSuffix(kind, "_output") || before[i].Get("type").String() == "agent_message" || cipherOtherContent(item) || cipherOtherContent(before[i]) {
				mixed = true
			}
			continue
		}
		encrypted := item.Get("encrypted_content")
		if encrypted.Exists() && (encrypted.Type != gjson.String || strings.TrimSpace(encrypted.Str) == "") {
			return skip("ambiguous")
		}
		if !encrypted.Exists() {
			continue
		}
		plan.count++
		if pos >= 0 && pos != i {
			continue
		}
		// store=false removes rs_ IDs, may add an empty summary and may re-encode
		// objects. These are known first-send transformations only.
		oldID := before[i].Get("id").Str
		normalized := gjson.GetBytes(body, "store").Type == gjson.False
		idOK := oldID == item.Get("id").Str || normalized && strings.HasPrefix(oldID, "rs_") && !item.Get("id").Exists()
		summary, priorSummary := item.Get("summary"), before[i].Get("summary")
		summaryOK := summary.Raw == priorSummary.Raw || reflect.DeepEqual(summary.Value(), priorSummary.Value()) ||
			normalized && !priorSummary.Exists() && summary.Raw == "[]"
		if before[i].Get("type").String() != "reasoning" || !idOK || !summaryOK {
			return skip("mapping")
		}
		if before[i].Get("summary").Raw == "null" {
			continue
		}
		if item.Get("call_id").Exists() || item.Get("content").Exists() || !collaborationOnlyFields(item, "type summary encrypted_content id status") {
			continue
		}
		visible, ok := cipherSummary(item)
		if !ok {
			continue
		}
		if !visible {
			if !p.AllowEmptySummary || !item.Get("summary").IsArray() {
				continue
			}
			plan.empty++
		}
		selected = append(selected, i)
	}
	if plan.reason == "restore" {
		if p.level() == cipherObserve {
			return skip("observe_restore")
		}
		if p.level() < cipherRestore {
			return skip("level")
		}
		plan.empty = 0
		return plan
	}
	if len(selected) == 0 {
		return skip("no_candidate")
	}
	required := cipherSingle
	plan.reason = "single"
	switch {
	case pos >= 0:
		plan.reason = "exact"
	case mixed:
		required = cipherMixed
		plan.reason = "mixed"
	case plan.count > 1:
		required = cipherMultiple
		plan.reason = "multiple"
	}
	plan.selected = len(selected)
	if p.level() == cipherObserve {
		return skip("observe_" + plan.reason)
	}
	if p.level() < required {
		return skip("level")
	}
	// Rebuild the array once. Unselected items are copied byte-for-byte.
	raw := make([]string, len(items))
	next := 0
	for i, item := range items {
		raw[i] = item.Raw
		if next >= len(selected) || selected[next] != i {
			continue
		}
		changed, err := sjson.Delete(item.Raw, "encrypted_content")
		if err != nil || !json.Valid([]byte(changed)) || gjson.Get(changed, "encrypted_content").Exists() || gjson.Get(changed, "summary").Raw != item.Get("summary").Raw {
			return skip("diff")
		}
		raw[i] = changed
		next++
	}
	input := gjson.GetBytes(body, "input")
	if !input.IsArray() || next != len(selected) {
		return skip("diff")
	}
	plan.body = replaceOpenAIRawInput(body, input, raw)
	return plan
}
