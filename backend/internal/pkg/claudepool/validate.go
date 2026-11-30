package claudepool

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"time"
)

var decimalPattern = regexp.MustCompile(`^-?[0-9]+(?:\.[0-9]{1,6})?$`)

func object(raw json.RawMessage) (map[string]json.RawMessage, bool) {
	var result map[string]json.RawMessage
	if json.Unmarshal(raw, &result) != nil || result == nil {
		return nil, false
	}
	return result, true
}

func field[T any](m map[string]json.RawMessage, key string) (T, bool) {
	var result T
	v, ok := m[key]
	if !ok || bytes.Equal(v, []byte("null")) || json.Unmarshal(v, &result) != nil {
		return result, false
	}
	return result, true
}

func nullable[T any](m map[string]json.RawMessage, key string, check func(T) bool) bool {
	v, ok := m[key]
	if !ok {
		return false
	}
	if bytes.Equal(v, []byte("null")) {
		return true
	}
	value, ok := field[T](m, key)
	return ok && check(value)
}

func hasStrings(m map[string]json.RawMessage, keys ...string) bool {
	for _, key := range keys {
		if _, ok := field[string](m, key); !ok {
			return false
		}
	}
	return true
}
func hasBools(m map[string]json.RawMessage, keys ...string) bool {
	for _, key := range keys {
		if _, ok := field[bool](m, key); !ok {
			return false
		}
	}
	return true
}

func hasStringArray(m map[string]json.RawMessage, key string) bool {
	values, ok := field[[]*string](m, key)
	if !ok {
		return false
	}
	for _, value := range values {
		if value == nil {
			return false
		}
	}
	return true
}

func nonnegativeInts(m map[string]json.RawMessage, keys ...string) bool {
	for _, key := range keys {
		value, ok := field[int64](m, key)
		if !ok || value < 0 {
			return false
		}
	}
	return true
}
func isString(string) bool             { return true }
func isNonnegative(value float64) bool { return value >= 0 }

func invalidData() error {
	return Failure("INVALID_RESPONSE", "号池服务返回的数据格式无效，请稍后重试。", 502)
}

func ValidateBalance(raw json.RawMessage) error {
	m, ok := object(raw)
	if !ok || !hasStrings(m, "currency") || !hasBools(m, "suspended", "billing_exempt") {
		return invalidData()
	}
	for _, key := range []string{"balance", "min_balance", "today_cost", "week_cost"} {
		value, ok := field[string](m, key)
		if !ok || !decimalPattern.MatchString(value) {
			return invalidData()
		}
	}
	return nil
}

// ValidateNode requires the documented structure while preserving every raw
// value, including nullable utilization/reset data and future extra fields.
func ValidateNode(raw json.RawMessage) error {
	m, ok := object(raw)
	if !ok {
		return invalidNodeField("node", "JSON 对象")
	}
	id, idOK := field[string](m, "id")
	if !idOK || id == "" {
		return invalidNodeField("id", "非空字符串")
	}
	for _, key := range []string{"name", "remark", "platform", "state", "updated_at"} {
		if !hasStrings(m, key) {
			return invalidNodeField(key, "字符串")
		}
	}
	for _, key := range []string{"enabled", "online"} {
		if !hasBools(m, key) {
			return invalidNodeField(key, "布尔值")
		}
	}
	if _, exists := m["risk_pool"]; exists && !hasBools(m, "risk_pool") {
		return invalidNodeField("risk_pool", "布尔值")
	}
	updated, _ := field[string](m, "updated_at")
	if _, err := time.Parse(time.RFC3339Nano, updated); err != nil {
		return invalidNodeField("updated_at", "RFC3339 时间字符串")
	}
	slotGroup, slotKeys := "sessions", []string{"count", "total_slots"}
	if _, exists := m["slots"]; exists {
		slotGroup, slotKeys = "slots", []string{"active", "limit"}
	}
	for _, group := range []struct {
		name string
		keys []string
	}{{"limits", []string{"max_concurrent", "rpm_limit"}}, {slotGroup, slotKeys}} {
		values, ok := object(m[group.name])
		if !ok {
			return invalidNodeField(group.name, "JSON 对象")
		}
		for _, key := range group.keys {
			if !nonnegativeInts(values, key) {
				return invalidNodeField(group.name+"."+key, "非负整数")
			}
		}
	}
	quota, ok := object(m["quota"])
	if !ok {
		return invalidNodeField("quota", "JSON 对象")
	}
	if !nonnegativeInts(quota, "today_requests") {
		return invalidNodeField("quota.today_requests", "非负整数")
	}
	if !hasBools(quota, "fable_exhausted") {
		return invalidNodeField("quota.fable_exhausted", "布尔值")
	}
	if _, exists := quota["today_cache_hit_rate"]; exists && !nullable(quota, "today_cache_hit_rate", func(value float64) bool { return value >= 0 && value <= 1 }) {
		return invalidNodeField("quota.today_cache_hit_rate", "null 或 0 到 1 之间的数值")
	}
	for _, key := range []string{"five_hour_utilization", "seven_day_utilization", "fable_utilization"} {
		if !nullable(quota, key, func(value float64) bool { return value >= 0 && value <= 1 }) {
			return invalidNodeField("quota."+key, "null 或 0 到 1 之间的数值")
		}
	}
	for _, key := range []string{"five_hour_reset_at", "seven_day_reset_at", "fable_reset_at"} {
		if !nullable(quota, key, func(value string) bool { n, err := strconv.ParseInt(value, 10, 64); return err == nil && n >= 0 }) {
			return invalidNodeField("quota."+key, "null 或非负整数字符串")
		}
	}
	return nil
}

func invalidNodeField(path, expected string) error {
	return Failure("INVALID_RESPONSE", fmt.Sprintf("节点字段 %s 缺失或格式无效，预期为%s。", path, expected), 502)
}

func ValidateLogs(raw json.RawMessage) error {
	m, ok := object(raw)
	if !ok || !hasStrings(m, "next") {
		return invalidData()
	}
	items, ok := field[[]json.RawMessage](m, "items")
	if !ok {
		return invalidData()
	}
	for _, rawItem := range items {
		item, ok := object(rawItem)
		if !ok || !hasStrings(item, "request_id", "upstream_request_id", "outcome", "model", "created_at") || !hasBools(item, "stream") {
			return invalidData()
		}
		status, ok := field[int](item, "status")
		if !ok || status < 100 || status > 599 {
			return invalidData()
		}
		outcome, _ := field[string](item, "outcome")
		if outcome != "success" && outcome != "error" && outcome != "rejected" {
			return invalidData()
		}
		key, ok := object(item["key"])
		if !ok || !hasStrings(key, "name") || !nonnegativeInts(key, "id") {
			return invalidData()
		}
		client, ok := object(item["client"])
		if !ok || !hasStrings(client, "session_id", "session_source", "agent_id", "client_request_id", "user_agent", "ip") {
			return invalidData()
		}
		headers, ok := object(client["headers"])
		if !ok {
			return invalidData()
		}
		for key := range headers {
			if !hasStrings(headers, key) {
				return invalidData()
			}
		}
		if !nullable(item, "node", func(node map[string]json.RawMessage) bool { return node != nil && hasStrings(node, "id", "name") }) {
			return invalidData()
		}
		if !nullable(item, "cost", func(value string) bool { return decimalPattern.MatchString(value) }) {
			return invalidData()
		}
		usage, ok := object(item["usage"])
		if !ok || !nonnegativeInts(usage, "input_tokens", "output_tokens", "cache_read_tokens", "cache_create_tokens") {
			return invalidData()
		}
		timing, ok := object(item["timing"])
		if !ok || !nullable(timing, "ttft_ms", isNonnegative) || !nullable(timing, "ttfb_ms", isNonnegative) || !nullable(timing, "duration_ms", isNonnegative) {
			return invalidData()
		}
		if !nullable(item, "response", func(response map[string]json.RawMessage) bool {
			return response != nil && hasStrings(response, "body", "encoding", "content_type", "content_encoding") && hasBools(response, "truncated", "complete") && nonnegativeInts(response, "size")
		}) {
			return invalidData()
		}
	}
	return nil
}

func ValidateBans(raw json.RawMessage, session string) error {
	m, ok := object(raw)
	actual, sessionOK := field[string](m, "session_id")
	restricted, restrictedOK := field[bool](m, "details_restricted")
	if !ok || !sessionOK || actual != session || !restrictedOK {
		return invalidData()
	}
	sessionBans, ok := field[[]json.RawMessage](m, "session_bans")
	if !ok || (restricted && len(sessionBans) > 0) {
		return invalidData()
	}
	deviceBans, ok := field[[]json.RawMessage](m, "device_bans")
	if !ok {
		return invalidData()
	}
	for _, entry := range sessionBans {
		ban, ok := object(entry)
		if !ok || !hasStrings(ban, "source", "reason") || !nullable(ban, "banned_at", isString) {
			return invalidData()
		}
		if !hasStringArray(ban, "categories") {
			return invalidData()
		}
	}
	for _, entry := range deviceBans {
		ban, ok := object(entry)
		if !ok {
			return invalidData()
		}
		if !nullable(ban, "banned_at", isString) {
			return invalidData()
		}
		for _, key := range []string{"reasons", "categories", "labels"} {
			if restricted {
				if value, present := ban[key]; !present || !bytes.Equal(value, []byte("null")) {
					return invalidData()
				}
			} else if !hasStringArray(ban, key) {
				return invalidData()
			}
		}
		if restricted && !bytes.Equal(ban["banned_at"], []byte("null")) {
			return invalidData()
		}
	}
	return nil
}
