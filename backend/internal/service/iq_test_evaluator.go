package service

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"golang.org/x/net/html"
)

const (
	IQTestDefaultPassScore      = 60
	IQTestDefaultExcellentScore = 85
	iqTestMaxRegexBytes         = 1024
	iqTestMaxRuleBytes          = 8192
)

// These two rules also participate in the original format gate.
type iqFormatRules struct {
	ExactText    *string  `json:"exact_text"`
	RequiredKeys []string `json:"required_keys"`
}

type iqValidationRules struct {
	iqFormatRules
	MustContainAll     []string       `json:"must_contain_all"`
	MustContainAny     []string       `json:"must_contain_any"`
	MustNotContain     []string       `json:"must_not_contain"`
	RegexMatch         string         `json:"regex_match"`
	MinOutputChars     int            `json:"min_output_chars"`
	ExpectedJSONFields map[string]any `json:"expected_json_fields"`
	RequireViewBox     bool           `json:"require_viewbox"`
	MinSVGPrimitives   int            `json:"min_svg_primitives"`
	RequireAnimation   bool           `json:"require_animation"`
	MinArtifactBytes   int            `json:"min_artifact_bytes"`
	regex              *regexp.Regexp
}

func validIQScore(score float64) bool { return score >= 0 && score <= 100 }

func parseIQValidationRules(raw json.RawMessage) (iqValidationRules, error) {
	var rules iqValidationRules
	if len(raw) == 0 {
		return rules, nil
	}
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || len(raw) > iqTestMaxRuleBytes || raw[0] != '{' || !json.Valid(raw) {
		return rules, iqTestBadRequest("Validation rules must be a JSON object of at most 8192 bytes")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&rules); err != nil {
		return rules, iqTestBadRequest("Invalid benchmark rule value")
	}
	if rules.MinOutputChars < 0 || rules.MinArtifactBytes < 0 || rules.MinSVGPrimitives < 0 {
		return rules, iqTestBadRequest("Benchmark rule minimums must be non-negative")
	}
	if rules.RegexMatch != "" {
		if len(rules.RegexMatch) > iqTestMaxRegexBytes {
			return rules, iqTestBadRequest("The benchmark regular expression must be at most 1024 bytes")
		}
		var err error
		rules.regex, err = regexp.Compile(rules.RegexMatch)
		if err != nil {
			return rules, iqTestBadRequest("Invalid Go regular expression in benchmark rules")
		}
	}
	return rules, nil
}

func iqHasBusinessRules(prompt *domain.IQTestPrompt) bool {
	rules, err := parseIQValidationRules(prompt.ValidationRules)
	return err == nil && rules.hasBusinessRules(prompt.RenderMode)
}

func (rules iqValidationRules) hasBusinessRules(mode string) bool {
	return rules.ExactText != nil || len(rules.MustContainAll)+len(rules.MustContainAny)+len(rules.MustNotContain) > 0 ||
		rules.regex != nil || rules.MinOutputChars > 0 || len(rules.ExpectedJSONFields) > 0 ||
		(mode == "json" && len(rules.RequiredKeys) > 0) ||
		(isIQVisualMode(mode) && (rules.RequireViewBox || rules.MinSVGPrimitives > 0 || rules.RequireAnimation || rules.MinArtifactBytes > 0))
}

func isIQVisualMode(mode string) bool { return mode == "svg" || mode == "html" }

func evaluateIQRunRules(run *domain.IQTestRun, prompt *domain.IQTestPrompt) bool {
	run.RuleDetails = []domain.IQTestRuleDetail{}
	if run.JudgeStatus == "" {
		run.JudgeStatus = domain.IQTestJudgeSkipped
	}
	if run.Status != domain.IQTestStatusSuccess {
		return false
	}
	rules, err := parseIQValidationRules(prompt.ValidationRules)
	if err == nil {
		run.RuleDetails = rules.evaluate(run, prompt.RenderMode)
	}
	score := 100.0
	if len(run.RuleDetails) > 0 {
		passed := 0
		for _, detail := range run.RuleDetails {
			if detail.Passed {
				passed++
			}
		}
		score = 100 * float64(passed) / float64(len(run.RuleDetails))
	}
	if !run.FormatValid {
		score = 0
	}
	ruleScore, autoScore := score, score
	run.RuleScore, run.AutoScore = &ruleScore, &autoScore
	run.RuleDetails = append([]domain.IQTestRuleDetail{{Rule: "format_valid", Passed: run.FormatValid, Detail: "Checked the output format and legacy format rules"}}, run.RuleDetails...)
	return err == nil && rules.hasBusinessRules(prompt.RenderMode)
}

func (rules iqValidationRules) evaluate(run *domain.IQTestRun, mode string) []domain.IQTestRuleDetail {
	details := make([]domain.IQTestRuleDetail, 0, 12)
	add := func(rule string, passed bool, detail string) {
		details = append(details, domain.IQTestRuleDetail{Rule: rule, Passed: passed, Detail: detail})
	}
	output := run.ResponseText
	if rules.ExactText != nil {
		add("exact_text", strings.TrimSpace(output) == *rules.ExactText, "Compared the trimmed response with the configured answer")
	}
	for _, check := range []struct {
		name  string
		terms []string
		pass  func(int, int) bool
	}{
		{"must_contain_all", rules.MustContainAll, func(found, total int) bool { return found == total }},
		{"must_contain_any", rules.MustContainAny, func(found, _ int) bool { return found > 0 }},
		{"must_not_contain", rules.MustNotContain, func(found, _ int) bool { return found == 0 }},
	} {
		if len(check.terms) != 0 {
			found := 0
			for _, term := range check.terms {
				if strings.Contains(output, term) {
					found++
				}
			}
			add(check.name, check.pass(found, len(check.terms)), fmt.Sprintf("Found %d/%d configured terms", found, len(check.terms)))
		}
	}
	if rules.regex != nil {
		add("regex_match", rules.regex.MatchString(output), "Checked the configured regular expression")
	}
	if rules.MinOutputChars > 0 {
		actual := utf8.RuneCountInString(output)
		add("min_output_chars", actual >= rules.MinOutputChars, fmt.Sprintf("%d characters, minimum %d", actual, rules.MinOutputChars))
	}
	if (mode == "json" && len(rules.RequiredKeys) > 0) || len(rules.ExpectedJSONFields) > 0 {
		details = append(details, rules.evaluateJSON(run, mode)...)
	}
	if isIQVisualMode(mode) && (rules.MinSVGPrimitives > 0 || rules.RequireViewBox || rules.RequireAnimation) {
		stats := iqInspectArtifact(mode, run.ExtractedArtifact)
		if rules.RequireViewBox {
			add("require_viewbox", stats.ViewBox, "Checked the SVG viewBox")
		}
		if rules.MinSVGPrimitives > 0 {
			add("min_svg_primitives", stats.Primitives >= rules.MinSVGPrimitives, fmt.Sprintf("%d SVG primitives, minimum %d", stats.Primitives, rules.MinSVGPrimitives))
		}
		if rules.RequireAnimation {
			add("require_animation", stats.Animation, "Checked for SMIL animation or CSS keyframes")
		}
	}
	if isIQVisualMode(mode) && rules.MinArtifactBytes > 0 {
		actual := len(run.ExtractedArtifact)
		add("min_artifact_bytes", actual >= rules.MinArtifactBytes, fmt.Sprintf("%d bytes, minimum %d", actual, rules.MinArtifactBytes))
	}
	return details
}

func (rules iqValidationRules) evaluateJSON(run *domain.IQTestRun, mode string) []domain.IQTestRuleDetail {
	var obj map[string]any
	text := run.ResponseText
	if mode == "json" {
		text = run.ExtractedArtifact
	}
	if json.Valid([]byte(text)) {
		decoder := json.NewDecoder(strings.NewReader(text))
		decoder.UseNumber()
		if err := decoder.Decode(&obj); err != nil {
			obj = nil
		}
	}
	var details []domain.IQTestRuleDetail
	if mode == "json" && len(rules.RequiredKeys) > 0 {
		var missing []string
		for _, key := range rules.RequiredKeys {
			if _, ok := obj[key]; !ok {
				missing = append(missing, key)
			}
		}
		details = append(details, iqTestJSONDetail("required_keys", len(rules.RequiredKeys), missing))
	}
	if len(rules.ExpectedJSONFields) > 0 {
		var mismatched []string
		for path, want := range rules.ExpectedJSONFields {
			if got, ok := iqJSONField(obj, path); !ok || !equalIQJSONValue(got, want) {
				mismatched = append(mismatched, path)
			}
		}
		slices.Sort(mismatched)
		details = append(details, iqTestJSONDetail("expected_json_fields", len(rules.ExpectedJSONFields), mismatched))
	}
	return details
}

func iqTestJSONDetail(rule string, total int, failed []string) domain.IQTestRuleDetail {
	detail := fmt.Sprintf("Matched %d/%d fields", total-len(failed), total)
	if len(failed) > 0 {
		detail += fmt.Sprintf(" (first unmatched field %q)", failed[0])
	}
	return domain.IQTestRuleDetail{Rule: rule, Passed: len(failed) == 0, Detail: detail}
}

func iqJSONField(obj map[string]any, path string) (any, bool) {
	key, rest, nested := strings.Cut(path, ".")
	value, ok := obj[key]
	if !ok || !nested {
		return value, ok
	}
	child, ok := value.(map[string]any)
	if !ok {
		return nil, false
	}
	return iqJSONField(child, rest)
}

func equalIQJSONValue(got, want any) bool {
	switch want := want.(type) {
	case nil:
		return got == nil
	case bool:
		value, ok := got.(bool)
		return ok && value == want
	case string:
		value, ok := got.(string)
		return ok && strings.TrimSpace(value) == strings.TrimSpace(want)
	case json.Number:
		value, ok := got.(json.Number)
		return ok && equalIQJSONNumber(value, want)
	case []any:
		value, ok := got.([]any)
		return ok && slices.EqualFunc(value, want, equalIQJSONValue)
	case map[string]any:
		value, ok := got.(map[string]any)
		if !ok || len(want) != len(value) {
			return false
		}
		for key, expected := range want {
			if actual, ok := value[key]; !ok || !equalIQJSONValue(actual, expected) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func equalIQJSONNumber(a, b json.Number) bool {
	if a == b {
		return true
	}
	// Normalize decimal digits without expanding exponents supplied by the model.
	aDigits, aExponent := iqJSONNumberParts(a)
	bDigits, bExponent := iqJSONNumberParts(b)
	return aDigits == bDigits && aExponent != nil && bExponent != nil && aExponent.Cmp(bExponent) == 0
}

func iqJSONNumberParts(number json.Number) (string, *big.Int) {
	mantissa, exponentText, hasExponent := strings.Cut(strings.ToLower(string(number)), "e")
	negative := strings.HasPrefix(mantissa, "-")
	whole, fraction, _ := strings.Cut(strings.TrimPrefix(mantissa, "-"), ".")
	digits := strings.TrimLeft(whole+fraction, "0")
	if digits == "" {
		return "0", new(big.Int)
	}
	exponent := new(big.Int)
	if hasExponent {
		unsigned := strings.TrimPrefix(strings.TrimPrefix(exponentText, "-"), "+")
		unsigned = strings.TrimLeft(unsigned, "0")
		// An exponent this large cannot match any configured number, even after adjustment.
		if len(unsigned) > iqTestMaxRuleBytes+1 {
			return "", nil
		}
		if unsigned != "" {
			exponent.SetString(unsigned, 10)
			if strings.HasPrefix(exponentText, "-") {
				exponent.Neg(exponent)
			}
		}
	}
	significant := strings.TrimRight(digits, "0")
	exponent.Add(exponent, big.NewInt(int64(len(digits)-len(significant)-len(fraction))))
	if negative {
		significant = "-" + significant
	}
	return significant, exponent
}

type iqArtifactStats struct {
	Primitives         int
	ViewBox, Animation bool
}

func (stats *iqArtifactStats) inspectSVGElement(name string) {
	switch strings.ToLower(name) {
	case "path", "circle", "ellipse", "rect", "polygon", "polyline", "line", "use":
		stats.Primitives++
	case "animate", "animatemotion", "animatetransform", "animatecolor", "set":
		stats.Animation = true
	}
}

var iqCSSKeyframes = regexp.MustCompile(`(?i)(?:^|[{}])[\t\n\f\r ]*@(?:-webkit-)?keyframes[\t\n\f\r ]+[^{};]+\{`)

func iqHasCSSKeyframes(css string) bool {
	return iqCSSKeyframes.MatchString(iqHTMLCSSComment.ReplaceAllString(css, ""))
}

func iqInspectArtifact(mode, artifact string) iqArtifactStats {
	var stats iqArtifactStats
	switch mode {
	case "html":
		root, err := html.Parse(strings.NewReader(artifact))
		if err != nil {
			return stats
		}
		for node := range root.Descendants() {
			if node.Type != html.ElementNode {
				continue
			}
			if node.Namespace == "svg" {
				stats.inspectSVGElement(node.Data)
				if node.Data == "svg" {
					for _, attr := range node.Attr {
						stats.ViewBox = stats.ViewBox || (attr.Key == "viewBox" && strings.TrimSpace(attr.Val) != "")
					}
				}
			}
			if node.Data == "style" && node.FirstChild != nil && iqHasCSSKeyframes(node.FirstChild.Data) {
				stats.Animation = true
			}
		}
	case "svg":
		decoder := xml.NewDecoder(strings.NewReader(artifact))
		for {
			token, err := decoder.Token()
			if err != nil {
				break
			}
			if element, ok := token.(xml.StartElement); ok {
				stats.inspectSVGElement(element.Name.Local)
				if element.Name.Local == "svg" {
					for _, attr := range element.Attr {
						stats.ViewBox = stats.ViewBox || (attr.Name.Local == "viewBox" && strings.TrimSpace(attr.Value) != "")
					}
				}
			}
		}
	}
	return stats
}
