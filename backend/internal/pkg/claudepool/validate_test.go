package claudepool

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

const balanceJSON = "{\"currency\":\"USD\",\"balance\":\"-0.012345\",\"min_balance\":\"0\",\"today_cost\":\"1.23\",\"week_cost\":\"45\",\"suspended\":false,\"billing_exempt\":false}"

const nodeJSON = "{\"id\":\"node-1\",\"name\":\"pool\",\"remark\":\"\",\"platform\":\"claude\",\"state\":\"active\",\"updated_at\":\"2026-11-30T04:00:00Z\",\"enabled\":true,\"online\":false,\"risk_pool\":true,\"limits\":{\"max_concurrent\":2,\"rpm_limit\":60},\"slots\":{\"active\":1,\"limit\":2},\"quota\":{\"today_requests\":0,\"today_cache_hit_rate\":null,\"fable_exhausted\":false,\"five_hour_utilization\":0.3,\"seven_day_utilization\":1,\"fable_utilization\":null,\"five_hour_reset_at\":\"1700000000\",\"seven_day_reset_at\":null,\"fable_reset_at\":null}}"

const logsJSON = "{\"next\":\"\",\"items\":[{\"request_id\":\"r\",\"upstream_request_id\":\"u\",\"outcome\":\"success\",\"model\":\"claude\",\"created_at\":\"2026-11-30T04:00:00Z\",\"stream\":true,\"status\":200,\"key\":{\"name\":\"key\",\"id\":2},\"client\":{\"session_id\":\"s\",\"session_source\":\"\",\"agent_id\":\"\",\"client_request_id\":\"\",\"user_agent\":\"\",\"ip\":\"\",\"headers\":{\"content-type\":\"application/json\"}},\"node\":null,\"cost\":\"1.2\",\"usage\":{\"input_tokens\":2,\"output_tokens\":3,\"cache_read_tokens\":0,\"cache_create_tokens\":0},\"timing\":{\"ttft_ms\":null,\"ttfb_ms\":0,\"duration_ms\":0.2},\"response\":{\"body\":\"\",\"encoding\":\"\",\"content_type\":\"\",\"content_encoding\":\"\",\"truncated\":false,\"complete\":true,\"size\":0}}]}"

const bansJSON = "{\"session_id\":\"s\",\"details_restricted\":false,\"session_bans\":[{\"source\":\"gateway\",\"reason\":\"\",\"banned_at\":null,\"categories\":[]}],\"device_bans\":[{\"banned_at\":\"2026-11-30T04:00:00Z\",\"reasons\":[],\"categories\":[],\"labels\":[\"flagged\"]}]}"

const restrictedBansJSON = "{\"session_id\":\"s\",\"details_restricted\":true,\"session_bans\":[],\"device_bans\":[{\"banned_at\":null,\"reasons\":null,\"categories\":null,\"labels\":null}]}"

func TestValidateResponseFields(t *testing.T) {
	validateBans := func(raw json.RawMessage) error { return ValidateBans(raw, "s") }
	for _, tt := range []struct {
		name     string
		valid    string
		validate func(json.RawMessage) error
		invalid  []string
	}{
		{"balance", balanceJSON, ValidateBalance, []string{
			strings.Replace(balanceJSON, "\"-0.012345\"", "\"0.0123456\"", 1),
			strings.Replace(balanceJSON, "\"1.23\"", "1.23", 1),
			strings.Replace(balanceJSON, "\"USD\"", "null", 1),
		}},
		{"nodes", nodeJSON, ValidateNode, []string{
			strings.Replace(nodeJSON, "\"risk_pool\":true", "\"risk_pool\":null", 1),
			strings.Replace(nodeJSON, "\"today_cache_hit_rate\":null", "\"today_cache_hit_rate\":1.00001", 1),
			strings.Replace(nodeJSON, "\"today_cache_hit_rate\":null", "\"today_cache_hit_rate\":-0.1", 1),
			strings.Replace(nodeJSON, "\"today_cache_hit_rate\":null", "\"today_cache_hit_rate\":\"0.5\"", 1),
			strings.Replace(nodeJSON, "\"limit\":2", "\"limit\":-1", 1),
			strings.Replace(nodeJSON, "\"1700000000\"", "1700000000", 1),
			strings.Replace(nodeJSON, "\"2026-11-30T04:00:00Z\"", "\"yesterday\"", 1),
		}},
		{"logs", logsJSON, ValidateLogs, []string{
			strings.Replace(logsJSON, "\"success\"", "\"other\"", 1),
			strings.Replace(logsJSON, "\"status\":200", "\"status\":600", 1),
			strings.Replace(logsJSON, "\"application/json\"", "null", 1),
			strings.Replace(logsJSON, "\"duration_ms\":0.2", "\"duration_ms\":-1", 1),
			strings.Replace(logsJSON, "\"size\":0", "\"size\":-1", 1),
		}},
		{"bans", bansJSON, validateBans, []string{
			strings.Replace(bansJSON, "\"s\"", "\"foreign-session\"", 1),
			strings.Replace(bansJSON, "\"flagged\"", "null", 1),
			strings.Replace(bansJSON, "\"details_restricted\":false", "\"details_restricted\":true", 1),
		}},
		{"restricted bans", restrictedBansJSON, validateBans, []string{
			strings.Replace(restrictedBansJSON, "\"reasons\":null", "\"reasons\":[]", 1),
			strings.Replace(restrictedBansJSON, "\"banned_at\":null", "\"banned_at\":\"2026-11-30T04:00:00Z\"", 1),
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.validate(json.RawMessage(tt.valid)); err != nil {
				t.Fatalf("valid payload failed: %v", err)
			}
			for _, invalid := range tt.invalid {
				wantError(t, tt.validate(json.RawMessage(invalid)), "INVALID_RESPONSE", http.StatusBadGateway, "", 0)
			}
		})
	}
}

func TestValidateLegacyNodeSessions(t *testing.T) {
	legacy := strings.NewReplacer(
		"\"risk_pool\":true,", "",
		"\"today_cache_hit_rate\":null,", "",
		"\"slots\":{\"active\":1,\"limit\":2}", "\"sessions\":{\"count\":1,\"total_slots\":2}",
	).Replace(nodeJSON)
	if err := ValidateNode(json.RawMessage(legacy)); err != nil {
		t.Fatal(err)
	}
	invalid := strings.Replace(legacy, "\"total_slots\":2", "\"total_slots\":null", 1)
	wantError(t, ValidateNode(json.RawMessage(invalid)), "INVALID_RESPONSE", http.StatusBadGateway, "", 0)
}
