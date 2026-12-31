package service

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// SamplingRule matches the requested model before any channel or account remapping.
// Empty GroupIDs applies to all groups. Overlapping rules remove the union of fields.
type SamplingRule struct {
	Model    string   `json:"model"`
	GroupIDs []int64  `json:"group_ids"`
	Remove   []string `json:"remove"`
}

func validateSamplingRules(rules []SamplingRule) error {
	if len(rules) > 50 {
		return fmt.Errorf("too many sampling rules (max 50)")
	}
	for i := range rules {
		r := &rules[i]
		r.Model = strings.TrimSpace(r.Model)
		if r.Model == "" || len(r.Model) > 256 || strings.Contains(strings.TrimSuffix(r.Model, "*"), "*") ||
			strings.IndexFunc(r.Model, unicode.IsSpace) >= 0 {
			return fmt.Errorf("sampling rule %d: expected a model name or a prefix ending in *", i+1)
		}
		if r.GroupIDs == nil {
			r.GroupIDs = []int64{}
		}
		for _, id := range r.GroupIDs {
			if id <= 0 {
				return fmt.Errorf("sampling rule %d: invalid group ID", i+1)
			}
		}
		if len(r.Remove) == 0 || len(r.Remove) > 3 {
			return fmt.Errorf("sampling rule %d: select one to three sampling parameters", i+1)
		}
		for j, field := range r.Remove {
			if (field != "temperature" && field != "top_p" && field != "top_k") || slices.Contains(r.Remove[:j], field) {
				return fmt.Errorf("sampling rule %d: invalid or duplicate sampling parameter", i+1)
			}
		}
	}
	return nil
}

type cachedSamplingRules struct {
	rules   []SamplingRule
	expires time.Time
}

// Cache empty policies too. Saving clears this instance immediately, other
// instances refresh within the same interval as the gateway forwarding settings.
func (s *SettingService) samplingRules(ctx context.Context) []SamplingRule {
	if s == nil || s.settingRepo == nil {
		return nil
	}
	if cached := s.samplingRulesCache.Load(); cached != nil && time.Now().Before(cached.expires) {
		return cached.rules
	}
	s.samplingRulesMu.Lock()
	defer s.samplingRulesMu.Unlock()
	if cached := s.samplingRulesCache.Load(); cached != nil && time.Now().Before(cached.expires) {
		return cached.rules
	}
	dbCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer cancel()
	settings, err := s.GetRectifierSettings(dbCtx)
	cache := &cachedSamplingRules{expires: time.Now().Add(gatewayForwardingCacheTTL)}
	if err != nil {
		// Leave requests untouched on storage errors and retry soon.
		cache.expires = time.Now().Add(5 * time.Second)
	} else if settings.Enabled && settings.SamplingEnabled && validateSamplingRules(settings.SamplingRules) == nil {
		cache.rules = settings.SamplingRules
	}
	s.samplingRulesCache.Store(cache)
	return cache.rules
}

type omitTemperatureKey struct{}

// RectifySampling is called once at HTTP ingress, before protocol conversion
// and Claude sampling validation. Never mutate the original audit buffer.
func (s *SettingService) RectifySampling(ctx context.Context, groupID int64, body []byte) (context.Context, []byte, error) {
	rules := s.samplingRules(ctx)
	if len(rules) == 0 {
		return ctx, body, nil
	}
	model := gjson.GetBytes(body, "model")
	if model.Type != gjson.String || model.Str == "" {
		return ctx, body, nil
	}
	var remove []string
	for _, rule := range rules {
		if !matchModelPattern(rule.Model, model.Str) || (len(rule.GroupIDs) > 0 && !slices.Contains(rule.GroupIDs, groupID)) {
			continue
		}
		for _, field := range rule.Remove {
			if !slices.Contains(remove, field) {
				remove = append(remove, field)
			}
		}
	}
	if len(remove) == 0 || !gjson.ValidBytes(body) {
		return ctx, body, nil
	}
	if slices.Contains(remove, "temperature") {
		// Even an absent temperature must stay absent during OAuth normalization.
		ctx = context.WithValue(ctx, omitTemperatureKey{}, true)
	}
	out := body
	var charged int64
	for _, field := range remove {
		if !gjson.GetBytes(out, field).Exists() {
			continue
		}
		if err := httputil.ReserveRequestBodyMemory(ctx, int64(len(out))); err != nil {
			return ctx, body, err
		}
		next, err := sjson.DeleteBytes(out, field)
		if err != nil {
			return ctx, body, err
		}
		httputil.ReleaseRequestBodyMemory(ctx, charged)
		charged = int64(len(out))
		out = next
	}
	return ctx, out, nil
}
