package service

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

const AccountReasoningEffortMappingsExtraKey = "reasoning_effort_mappings"

func normalizeAccountReasoningEffortExtra(platform string, extra map[string]any) error {
	raw, present := extra[AccountReasoningEffortMappingsExtraKey]
	if !present {
		return nil
	}
	const code = "INVALID_ACCOUNT_REASONING_EFFORT_MAPPINGS"
	if platform != PlatformOpenAI {
		return infraerrors.BadRequest(code, "extra.reasoning_effort_mappings is only supported for OpenAI accounts")
	}
	rules, err := accountEffortRules(raw)
	if err != nil {
		return infraerrors.BadRequest(code, "extra.reasoning_effort_mappings: "+err.Error())
	}
	// An explicit [] also clears the setting on incremental JSONB updates.
	extra[AccountReasoningEffortMappingsExtraKey] = rules
	return nil
}

func accountEffortRules(raw any) ([]ReasoningEffortMapping, error) {
	// Extra may hold typed rules before persistence or generic JSON after a
	// database/cache round trip. Decode into a fresh slice in either case.
	var rules []ReasoningEffortMapping
	if typed, ok := raw.([]ReasoningEffortMapping); ok {
		rules = slices.Clone(typed)
	} else {
		data, err := json.Marshal(raw)
		if err != nil || json.Unmarshal(data, &rules) != nil || rules == nil {
			return nil, fmt.Errorf("expected an array of mapping objects")
		}
	}
	if len(rules) == 0 {
		return []ReasoningEffortMapping{}, nil
	}
	if len(rules) > maxReasoningEffortMappings {
		return nil, fmt.Errorf("cannot exceed %d entries", maxReasoningEffortMappings)
	}
	seen := make(map[string]bool, len(rules))
	for i := range rules {
		r := &rules[i]
		r.From = strings.ToLower(strings.TrimSpace(r.From))
		r.To = strings.ToLower(strings.TrimSpace(r.To))
		if r.From != "none" && r.From != "disabled" && !slices.Contains(openAIReasoningEffortValues, r.From) {
			return nil, fmt.Errorf("rule %d has invalid from %q", i+1, r.From)
		}
		if r.To != "persistent" && r.To != "disabled" && !slices.Contains(openAIReasoningEffortValues, r.To) {
			return nil, fmt.Errorf("rule %d has invalid to %q", i+1, r.To)
		}
		r.Model = strings.TrimSpace(r.Model)
		if len(r.Model) > maxReasoningEffortModelLen {
			return nil, fmt.Errorf("rule %d model cannot exceed %d bytes", i+1, maxReasoningEffortModelLen)
		}
		// Check explicit types even for all-model rules, then omit the type.
		matchType, err := normalizeReasoningEffortMatchType(r.MatchType, firstNonEmpty(r.Model, "*"))
		if err != nil {
			return nil, fmt.Errorf("rule %d: %w", i+1, err)
		}
		r.MatchType = matchType
		if r.Model == "" {
			r.MatchType = ""
		}
		key := reasoningEffortMappingDuplicateKey(r.From, r.MatchType, r.Model)
		if seen[key] {
			return nil, fmt.Errorf("rule %d duplicates source %q for the same model scope", i+1, r.From)
		}
		seen[key] = true
	}
	return rules, nil
}

// Keep account wire values out of group policy validation and ranking.
func normalizeOpenAIWireEffort(raw string) string {
	if strings.EqualFold(strings.TrimSpace(raw), "persistent") {
		return "persistent"
	}
	return normalizeRequestedOpenAIEffort(raw)
}

type accountEffortMapper struct {
	rules  []ReasoningEffortMapping
	models []string
}

func (a *Account) effortMapper(models ...string) accountEffortMapper {
	if a == nil || a.Platform != PlatformOpenAI || a.Extra[AccountReasoningEffortMappingsExtraKey] == nil {
		return accountEffortMapper{}
	}
	rules, err := accountEffortRules(a.Extra[AccountReasoningEffortMappingsExtraKey])
	if err != nil || len(rules) == 0 {
		return accountEffortMapper{}
	}
	m := accountEffortMapper{rules: rules}
	for _, model := range models {
		m.models = append(m.models, model)
		for _, alias := range []string{openai.CanonicalizeOpenAIModelAliasSpelling(model), openai.GPT63ModelID(model)} {
			if alias != "" && !slices.Contains(m.models, alias) {
				m.models = append(m.models, alias)
			}
		}
	}
	return m
}

func (m accountEffortMapper) target(raw string) string {
	if len(m.rules) == 0 {
		return ""
	}
	rule, _ := selectEffortMappingForModels(m.rules, normalizeOpenAIWireEffort(raw), normalizeOpenAIWireEffort, m.models...)
	return rule.To
}

func latestRecognizedEffortUpdate(body []byte, recognized func(string) bool) (int, string) {
	if !bytes.Contains(body, []byte(responsesConfigurationUpdate)) && !JSONMayEscapePlainASCII(body) {
		return -1, ""
	}
	input := parseRawJSONView(body).Get("input")
	if !input.IsArray() {
		return -1, ""
	}
	idx, last, value := 0, -1, ""
	input.ForEach(func(_, item gjson.Result) bool {
		if item.Get("type").Str == responsesConfigurationUpdate {
			effort := strings.TrimSpace(item.Get("reasoning.effort").Str)
			if effort != "" && recognized(effort) {
				last, value = idx, effort
			}
		}
		idx++
		return true
	})
	return last, value
}

// sjson.SetBytes leaves the input unchanged. Only the outbound attempt may
// see these replacements, including when a WS turn is replayed on failover.
func (m accountEffortMapper) apply(body []byte) ([]byte, bool, error) {
	if len(m.rules) == 0 {
		return body, false, nil
	}
	out := body
	changed := false
	paths := []string{"reasoning.effort", "reasoning_effort"}
	if idx, _ := latestRecognizedEffortUpdate(body, func(raw string) bool { return normalizeOpenAIWireEffort(raw) != "" }); idx >= 0 {
		paths = append(paths, fmt.Sprintf("input.%d.reasoning.effort", idx))
	}
	for _, path := range paths {
		raw := gjson.GetBytes(body, path).Str
		if raw == "" {
			continue
		}
		if to := m.target(raw); to != "" && to != raw {
			next, err := sjson.SetBytes(out, path, to)
			if err != nil {
				return body, false, fmt.Errorf("map account effort at %s: %w", path, err)
			}
			out, changed = next, true
		}
	}
	return out, changed, nil
}
