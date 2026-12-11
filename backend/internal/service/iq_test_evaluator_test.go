package service

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestIQTestEvaluatorTextAndLegacyFormat(t *testing.T) {
	prompt := &domain.IQTestPrompt{RenderMode: "text", ValidationRules: json.RawMessage(`{
		"exact_text":"答案: 042", "must_contain_all":["答案","042"],
		"must_contain_any":["not present","042"], "must_not_contain":["答"],
		"regex_match":"042$", "min_output_chars":8
	}`)}
	run := evaluatedIQTestRun(prompt, "答案: 042")
	require.True(t, run.FormatValid)
	require.InDelta(t, 100*4.0/6, *run.RuleScore, 1e-10)
	require.Equal(t, run.RuleScore, run.AutoScore)
	assertIQTestRuleFlags(t, run, map[string]bool{
		"format_valid": true, "exact_text": true, "must_contain_all": true, "must_contain_any": true,
		"must_not_contain": false, "regex_match": true, "min_output_chars": false,
	})

	run = evaluatedIQTestRun(prompt, "答案: 043")
	require.False(t, run.FormatValid)
	require.Zero(t, *run.RuleScore)
	require.Zero(t, *run.AutoScore)
	require.Equal(t, "abnormal", run.AutoVerdict)

	prompt.ValidationRules = json.RawMessage(`{"min_output_chars":2}`)
	require.Equal(t, 100.0, *evaluatedIQTestRun(prompt, "好评").RuleScore)
	require.Zero(t, *evaluatedIQTestRun(prompt, "好").RuleScore)
}

func TestIQTestEvaluatorJSONDottedPathsAndNumericEquality(t *testing.T) {
	prompt := &domain.IQTestPrompt{RenderMode: "json", ValidationRules: json.RawMessage(`{
		"required_keys":["code","check"],
		"expected_json_fields":{"code":"042","check.sum":30,"check.big":9007199254740993,
		"check.small":0.00123,"check.null":null,"check.parts":[true,{"name":" part  "}],"check.exponent":1e123456789012345678901}
	}`)}
	run := evaluatedIQTestRun(prompt, "```json\n"+`{"code":" 042 ","check":{"sum":3e1,"big":9007199254740993.0,"small":123e-5,"null":null,"parts":[true,{"name":"part"}],"exponent":10e123456789012345678900}}`+"\n```")
	assertIQTestRuleFlags(t, run, map[string]bool{"format_valid": true, "required_keys": true, "expected_json_fields": true})
	require.Equal(t, 100.0, *run.RuleScore)
	incorrect := strings.Replace(run.ExtractedArtifact, "9007199254740993.0", "9007199254740992", 1)
	run = evaluatedIQTestRun(prompt, incorrect)
	assertIQTestRuleFlags(t, run, map[string]bool{"format_valid": true, "required_keys": true, "expected_json_fields": false})
	require.Equal(t, 50.0, *run.RuleScore)
	require.Contains(t, run.RuleDetails[2].Detail, `"check.big"`)
	run = evaluatedIQTestRun(prompt, `{"code":"042"}`)
	require.False(t, run.FormatValid)
	require.Zero(t, *run.RuleScore)
	run = evaluatedIQTestRun(prompt, `{"code":`)
	require.False(t, run.FormatValid)
	require.Equal(t, "abnormal", run.AutoVerdict)
}

func TestIQTestEvaluatorSanitizedArtifactStructure(t *testing.T) {
	const shapes = `<path/><circle/><ellipse/><rect/><polygon/><polyline/><line/><use href="#wheel"/>`
	for _, tc := range []struct{ mode, source string }{
		{"svg", `<svg viewBox="0 0 10 10">` + shapes + `<animate attributeName="opacity" values="0;1" dur="2s"/></svg>`},
		{"html", `<!DOCTYPE html><html><head><style>@keyframes spin { to { transform: rotate(360deg) } }</style></head><body><svg viewBox="0 0 10 10">` + shapes + `</svg></body></html>`},
	} {
		prompt := &domain.IQTestPrompt{RenderMode: tc.mode, ValidationRules: json.RawMessage(`{"min_svg_primitives":8,"require_viewbox":true,"require_animation":true,"min_artifact_bytes":30}`)}
		run := evaluatedIQTestRun(prompt, tc.source)
		require.True(t, iqInspectArtifact(tc.mode, run.ExtractedArtifact).Animation, "%s: %s", tc.mode, run.ExtractedArtifact)
		assertIQTestRuleFlags(t, run, map[string]bool{
			"format_valid": true, "min_svg_primitives": true, "require_viewbox": true, "require_animation": true, "min_artifact_bytes": true,
		})
		require.Equal(t, 100.0, *run.RuleScore)
	}
	prompt := &domain.IQTestPrompt{RenderMode: "html", ValidationRules: json.RawMessage(`{"min_svg_primitives":2,"require_viewbox":true,"require_animation":true,"min_artifact_bytes":9999}`)}
	run := evaluatedIQTestRun(prompt, `<html><head><style>/* @keyframes fake { a {} } */</style></head><body><svg><rect/></svg><p>&lt;rect&gt; @keyframes fake</p></body></html>`)
	assertIQTestRuleFlags(t, run, map[string]bool{
		"format_valid": true, "min_svg_primitives": false, "require_viewbox": false, "require_animation": false, "min_artifact_bytes": false,
	})
	require.Zero(t, *run.RuleScore)
	svgPrompt := &domain.IQTestPrompt{RenderMode: "svg", ValidationRules: json.RawMessage(`{"require_animation":true}`)}
	run = evaluatedIQTestRun(svgPrompt, `<svg><style>@keyframes spin { to { transform: rotate(360deg) } }</style><circle/></svg>`)
	assertIQTestRuleFlags(t, run, map[string]bool{"format_valid": true, "require_animation": false})
}

func TestIQTestEvaluatorValidatesRuleConfiguration(t *testing.T) {
	base := domain.IQTestPrompt{Name: "Example", UserPrompt: "Question", Category: "custom", RenderMode: "text", PassScore: 60, ExcellentScore: 85}
	for _, rules := range []string{
		`[]`, `{"must_contain_all":"a"}`, `{"regex_match":"("}`, `{"regex_match":"(?=x)"}`,
		`{"regex_match":"` + strings.Repeat("界", 342) + `"}`, `{"min_artifact_bytes":-1}`, `{"expected_json_fields":[]}`,
	} {
		prompt := base
		prompt.ValidationRules = json.RawMessage(rules)
		require.Error(t, normalizeIQTestPrompt(&prompt), rules)
	}
	modified := base
	modified.PassScore = 101
	require.Error(t, normalizeIQTestPrompt(&modified))
	modified.PassScore, modified.ExcellentScore = 0, 100
	require.NoError(t, normalizeIQTestPrompt(&modified))
	require.False(t, iqHasBusinessRules(&modified))
	require.Equal(t, 100.0, *evaluatedIQTestRun(&modified, "answer").RuleScore)
}

func evaluatedIQTestRun(prompt *domain.IQTestPrompt, response string) domain.IQTestRun {
	artifact, mime, valid := iqTestValidateOutput(prompt, response)
	run := domain.IQTestRun{
		Status: domain.IQTestStatusSuccess, ResponseText: response, ExtractedArtifact: artifact, ArtifactMIME: mime, FormatValid: valid,
	}
	evaluateIQRunRules(&run, prompt)
	setIQAutoVerdict(&run, prompt)
	return run
}

func assertIQTestRuleFlags(t *testing.T, run domain.IQTestRun, want map[string]bool) {
	t.Helper()
	got := make(map[string]bool)
	for _, detail := range run.RuleDetails {
		got[detail.Rule] = detail.Passed
		require.NotEmpty(t, detail.Detail)
	}
	require.Equal(t, want, got)
}
