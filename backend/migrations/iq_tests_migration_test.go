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
