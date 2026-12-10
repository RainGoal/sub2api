CREATE TABLE IF NOT EXISTS iq_test_prompts (
    id BIGSERIAL PRIMARY KEY,
    slug VARCHAR(100) UNIQUE,
    name VARCHAR(200) NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    category VARCHAR(16) NOT NULL CHECK (category IN ('svg', 'reasoning', 'coding', 'instruction', 'custom')),
    render_mode VARCHAR(16) NOT NULL CHECK (render_mode IN ('svg', 'markdown', 'text', 'json')),
    system_prompt TEXT NOT NULL DEFAULT '',
    user_prompt TEXT NOT NULL CHECK (length(user_prompt) > 0),
    max_tokens INTEGER NOT NULL DEFAULT 4096 CHECK (max_tokens > 0),
    temperature DOUBLE PRECISION CHECK (temperature BETWEEN 0 AND 2),
    reasoning_effort VARCHAR(32),
    timeout_seconds INTEGER NOT NULL DEFAULT 120 CHECK (timeout_seconds > 0),
    validation_rules JSONB NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(validation_rules) = 'object'),
    is_builtin BOOLEAN NOT NULL DEFAULT FALSE,
    allow_public BOOLEAN NOT NULL DEFAULT FALSE,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    sort_order INTEGER NOT NULL DEFAULT 0,
    created_by BIGINT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS iq_test_schedules (
    id BIGSERIAL PRIMARY KEY,
    name VARCHAR(200) NOT NULL,
    group_id BIGINT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    prompt_id BIGINT NOT NULL REFERENCES iq_test_prompts(id) ON DELETE RESTRICT,
    model_id VARCHAR(256) NOT NULL,
    cron_expression VARCHAR(128) NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    publish_to_public BOOLEAN NOT NULL DEFAULT FALSE,
    max_results INTEGER NOT NULL DEFAULT 30 CHECK (max_results > 0),
    last_run_at TIMESTAMPTZ,
    next_run_at TIMESTAMPTZ,
    last_status VARCHAR(16) CHECK (last_status IN ('running', 'success', 'failed', 'timeout')),
    created_by BIGINT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_iq_test_schedules_group ON iq_test_schedules(group_id);
CREATE INDEX IF NOT EXISTS idx_iq_test_schedules_prompt ON iq_test_schedules(prompt_id);
CREATE INDEX IF NOT EXISTS idx_iq_test_schedules_due ON iq_test_schedules(next_run_at) WHERE enabled = TRUE;

CREATE TABLE IF NOT EXISTS iq_test_runs (
    id BIGSERIAL PRIMARY KEY,
    batch_id VARCHAR(64),
    trigger_source VARCHAR(20) NOT NULL CHECK (trigger_source IN ('manual_account', 'manual_group', 'manual_batch', 'scheduled')),
    schedule_id BIGINT REFERENCES iq_test_schedules(id) ON DELETE SET NULL,
    prompt_id BIGINT REFERENCES iq_test_prompts(id) ON DELETE SET NULL,
    prompt_snapshot JSONB NOT NULL CHECK (jsonb_typeof(prompt_snapshot) = 'object'),
    target_type VARCHAR(16) NOT NULL CHECK (target_type IN ('account', 'group')),
    group_id BIGINT,
    account_id BIGINT,
    requested_model VARCHAR(256) NOT NULL,
    resolved_model VARCHAR(256) NOT NULL DEFAULT '',
    status VARCHAR(16) NOT NULL DEFAULT 'running' CHECK (status IN ('running', 'success', 'failed', 'timeout')),
    response_text TEXT NOT NULL DEFAULT '',
    thinking_text TEXT NOT NULL DEFAULT '',
    extracted_artifact TEXT NOT NULL DEFAULT '',
    artifact_mime VARCHAR(100) NOT NULL DEFAULT '',
    format_valid BOOLEAN NOT NULL DEFAULT FALSE,
    latency_ms BIGINT CHECK (latency_ms >= 0),
    first_token_ms BIGINT CHECK (first_token_ms >= 0),
    output_chars INTEGER NOT NULL DEFAULT 0 CHECK (output_chars >= 0),
    error_message TEXT NOT NULL DEFAULT '',
    admin_verdict VARCHAR(16) CHECK (admin_verdict IN ('excellent', 'normal', 'degraded', 'abnormal')),
    admin_note TEXT NOT NULL DEFAULT '',
    judge_score DOUBLE PRECISION,
    judge_summary TEXT,
    judge_model VARCHAR(256),
    is_public BOOLEAN NOT NULL DEFAULT FALSE CHECK (NOT is_public OR (target_type = 'group' AND group_id IS NOT NULL AND status = 'success')),
    started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_iq_test_runs_created ON iq_test_runs(created_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_iq_test_runs_group ON iq_test_runs(group_id, created_at DESC) WHERE group_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_iq_test_runs_account ON iq_test_runs(account_id, created_at DESC) WHERE account_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_iq_test_runs_prompt ON iq_test_runs(prompt_id, created_at DESC) WHERE prompt_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_iq_test_runs_schedule ON iq_test_runs(schedule_id, finished_at DESC) WHERE schedule_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_iq_test_runs_public ON iq_test_runs(group_id, requested_model, prompt_id, finished_at DESC)
    WHERE is_public = TRUE AND status = 'success';

INSERT INTO iq_test_prompts (slug, name, description, category, render_mode, user_prompt, is_builtin, allow_public, sort_order)
VALUES
    ('pelican_bicycle_svg', 'Pelican riding a bicycle', 'SVG illustration and visual reasoning.', 'svg', 'svg',
     'Draw a pelican riding a bicycle. Return a single self-contained SVG with a viewBox. Use only SVG shapes and text, without external resources.', TRUE, TRUE, 10),
    ('logic_sequence_json', 'Three-digit lock', 'Logical deduction with a structured answer.', 'reasoning', 'json',
     'A three-digit lock has distinct digits. 682: exactly one digit is correct and well placed. 614: exactly one digit is correct but misplaced. 206: exactly two digits are correct but misplaced. 738: no digits are correct. 780: exactly one digit is correct but misplaced. Return a JSON object with keys "code" (a three-character string) and "explanation" (a string).', TRUE, FALSE, 20),
    ('instruction_exact_json', 'Instruction-following JSON', 'Nested formatting and ordering constraints.', 'instruction', 'json',
     'Return one JSON object with exactly two keys: "values", an array containing the first four positive square numbers in descending order; and "check", an object containing only the key "sum" with the sum of those four values. Do not include Markdown fences or commentary.', TRUE, FALSE, 30)
ON CONFLICT (slug) DO NOTHING;
