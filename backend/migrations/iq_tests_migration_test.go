package migrations

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestIQTestsMigration(t *testing.T) {
	raw, err := FS.ReadFile("265_add_iq_tests.sql")
	require.NoError(t, err)
	sql := strings.Join(strings.Fields(strings.ToLower(string(raw))), " ")
	require.Equal(t, 3, strings.Count(sql, "create table if not exists"))
	for _, fragment := range []string{
		"create table if not exists iq_test_prompts (",
		"create table if not exists iq_test_schedules (",
		"create table if not exists iq_test_runs (",
		"slug varchar(100) unique",
		"max_tokens integer not null default 4096",
		"timeout_seconds integer not null default 120",
		"max_results integer not null default 30",
		"references groups(id) on delete cascade",
		"references iq_test_prompts(id) on delete restrict",
		"references iq_test_schedules(id) on delete set null",
		"references iq_test_prompts(id) on delete set null",
		"publish_to_public boolean not null default false",
		"is_public boolean not null default false",
		"check (not is_public or (target_type = 'group' and group_id is not null and status = 'success'))",
		"on iq_test_runs(group_id, requested_model, prompt_id, finished_at desc) where is_public = true and status = 'success'",
		"'pelican_bicycle_svg'",
		"'logic_sequence_json'",
		"'instruction_exact_json'",
		"on conflict (slug) do nothing",
	} {
		require.Contains(t, sql, fragment)
	}
	require.NotContains(t, sql, "alter table")
	require.NotContains(t, sql, "usage_logs")
}

func TestIQTestHTMLRenderModeMigration(t *testing.T) {
	raw, err := FS.ReadFile("266_iq_test_html_render_mode.sql")
	require.NoError(t, err)
	sql := strings.Join(strings.Fields(strings.ToLower(string(raw))), " ")
	require.Contains(t, sql, "alter table iq_test_prompts drop constraint if exists iq_test_prompts_render_mode_check, add constraint iq_test_prompts_render_mode_check check (render_mode in ('svg', 'html', 'markdown', 'text', 'json'))")
	require.Contains(t, sql, "'pelican_bicycle_html', 'animated pelican riding a bicycle', 'self-contained html and svg animation.', 'svg', 'html'")
	require.Contains(t, sql, "true, true, 11) on conflict (slug) do nothing")
}

func TestIQTestPromptDefaultsMigration(t *testing.T) {
	raw, err := FS.ReadFile("267_iq_test_prompt_defaults.sql")
	require.NoError(t, err)
	sql := strings.Join(strings.Fields(strings.ToLower(string(raw))), " ")
	require.Contains(t, sql, "alter table iq_test_prompts alter column max_tokens set default 8192;")
	require.Contains(t, sql, "update iq_test_prompts set max_tokens = 8192 where slug in ('pelican_bicycle_svg', 'pelican_bicycle_html') and is_builtin = true and max_tokens = 4096 and reasoning_effort is null and updated_at = created_at;")
}

func TestIQTestDefaultLimitsMigration(t *testing.T) {
	raw, err := FS.ReadFile("268_iq_test_default_limits.sql")
	require.NoError(t, err)
	sql := strings.Join(strings.Fields(strings.ToLower(string(raw))), " ")
	require.Equal(t, "alter table iq_test_prompts alter column max_tokens set default 16384; "+
		"update iq_test_prompts set max_tokens = greatest(max_tokens, 16384), timeout_seconds = greatest(timeout_seconds, 240) "+
		"where slug in ('pelican_bicycle_svg', 'pelican_bicycle_html') and is_builtin = true and updated_at = created_at;", sql)
}

func TestIQTestAutoEvaluationMigration(t *testing.T) {
	raw, err := FS.ReadFile("269_iq_test_auto_evaluation.sql")
	require.NoError(t, err)
	sql := strings.Join(strings.Fields(strings.ToLower(string(raw))), " ")
	require.Equal(t, 14, strings.Count(sql, "add column if not exists"))
	require.Equal(t, 2, strings.Count(sql, "create index if not exists"))
	for _, fragment := range []string{
		"alter table iq_test_prompts add column if not exists judge_enabled boolean not null default false",
		"judge_rubric text not null default ''",
		"pass_score double precision not null default 60 check (pass_score between 0 and 100)",
		"excellent_score double precision not null default 85 check (excellent_score between 0 and 100)",
		"alter table iq_test_runs add column if not exists rule_score double precision check (rule_score between 0 and 100)",
		"rule_details jsonb not null default '[]'::jsonb check (jsonb_typeof(rule_details) = 'array')",
		"auto_score double precision check (auto_score between 0 and 100)",
		"auto_verdict varchar(16) check (auto_verdict in ('excellent', 'normal', 'degraded', 'abnormal'))",
		"judge_status varchar(16) not null default 'skipped' check (judge_status in ('skipped', 'pending', 'running', 'completed', 'failed'))",
		"judge_dimensions jsonb not null default '{}'::jsonb check (jsonb_typeof(judge_dimensions) = 'object')",
		"judge_error text not null default ''",
		"baseline_score double precision check (baseline_score between 0 and 100)",
		"baseline_delta double precision",
		"degradation_reason text not null default ''",
		"idx_iq_test_runs_baseline on iq_test_runs (group_id, requested_model, prompt_id, finished_at desc) where target_type = 'group' and status = 'success' and auto_score is not null",
		"idx_iq_test_runs_auto_verdict on iq_test_runs (auto_verdict, created_at desc) where auto_verdict is not null",
		`('logic_sequence_json', '{"expected_json_fields":{"code":"042"}}'::jsonb, '')`,
		`('instruction_exact_json', '{"expected_json_fields":{"check.sum":30}}'::jsonb, '')`,
		`('pelican_bicycle_svg', '{"min_svg_primitives":15,"require_viewbox":true}'::jsonb, 'score four dimensions`,
		`('pelican_bicycle_html', '{"min_svg_primitives":15,"require_viewbox":true,"require_animation":true}'::jsonb, 'score four dimensions`,
		"where p.slug = d.slug and p.is_builtin = true and p.updated_at = p.created_at",
		"set validation_rules = d.validation_rules || p.validation_rules, judge_rubric = coalesce(nullif(p.judge_rubric, ''), d.rubric)",
	} {
		require.Contains(t, sql, fragment)
	}
	for _, forbidden := range []string{"add column if not exists judge_score", "add column if not exists judge_summary", "add column if not exists judge_model", "judge_enabled = true", "usage_logs"} {
		require.NotContains(t, sql, forbidden)
	}
}
