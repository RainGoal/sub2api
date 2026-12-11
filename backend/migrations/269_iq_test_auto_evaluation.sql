ALTER TABLE iq_test_prompts
    ADD COLUMN IF NOT EXISTS judge_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS judge_rubric TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS pass_score DOUBLE PRECISION NOT NULL DEFAULT 60 CHECK (pass_score BETWEEN 0 AND 100),
    ADD COLUMN IF NOT EXISTS excellent_score DOUBLE PRECISION NOT NULL DEFAULT 85 CHECK (excellent_score BETWEEN 0 AND 100);

ALTER TABLE iq_test_runs
    ADD COLUMN IF NOT EXISTS rule_score DOUBLE PRECISION CHECK (rule_score BETWEEN 0 AND 100),
    ADD COLUMN IF NOT EXISTS rule_details JSONB NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(rule_details) = 'array'),
    ADD COLUMN IF NOT EXISTS auto_score DOUBLE PRECISION CHECK (auto_score BETWEEN 0 AND 100),
    ADD COLUMN IF NOT EXISTS auto_verdict VARCHAR(16) CHECK (auto_verdict IN ('excellent', 'normal', 'degraded', 'abnormal')),
    ADD COLUMN IF NOT EXISTS judge_status VARCHAR(16) NOT NULL DEFAULT 'skipped' CHECK (judge_status IN ('skipped', 'pending', 'running', 'completed', 'failed')),
    ADD COLUMN IF NOT EXISTS judge_dimensions JSONB NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(judge_dimensions) = 'object'),
    ADD COLUMN IF NOT EXISTS judge_error TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS baseline_score DOUBLE PRECISION CHECK (baseline_score BETWEEN 0 AND 100),
    ADD COLUMN IF NOT EXISTS baseline_delta DOUBLE PRECISION,
    ADD COLUMN IF NOT EXISTS degradation_reason TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_iq_test_runs_baseline ON iq_test_runs (group_id, requested_model, prompt_id, finished_at DESC)
    WHERE target_type = 'group' AND status = 'success' AND auto_score IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_iq_test_runs_auto_verdict ON iq_test_runs (auto_verdict, created_at DESC)
    WHERE auto_verdict IS NOT NULL;

WITH defaults(slug, validation_rules, rubric) AS (
    VALUES
        ('logic_sequence_json', '{"expected_json_fields":{"code":"042"}}'::jsonb, ''),
        ('instruction_exact_json', '{"expected_json_fields":{"check.sum":30}}'::jsonb, ''),
        ('pelican_bicycle_svg', '{"min_svg_primitives":15,"require_viewbox":true}'::jsonb,
         'Score four dimensions from 0 to 100 and average them evenly. Subject accuracy: recognizable pelican with a long bill and pouch, both wheels, and a credible riding pose. Composition: clear silhouette, balanced framing, and readable detail at small sizes. SVG craftsmanship: intentional paths, coherent shapes and colors, and a scalable viewBox. Prompt compliance: one self-contained SVG with no external resources or scripts.'),
        ('pelican_bicycle_html', '{"min_svg_primitives":15,"require_viewbox":true,"require_animation":true}'::jsonb,
         'Score four dimensions from 0 to 100 and average them evenly. Subject accuracy: recognizable pelican, complete bicycle, and convincing riding pose. Composition: clear silhouette, readable details, and responsive framing. Animation: coherent wheel rotation and leg pedaling driven by SVG SMIL or CSS keyframes. Prompt compliance: one self-contained HTML document with inline SVG, no external resources or scripts.')
)
UPDATE iq_test_prompts AS p
SET validation_rules = d.validation_rules || p.validation_rules,
    judge_rubric = COALESCE(NULLIF(p.judge_rubric, ''), d.rubric)
FROM defaults AS d
WHERE p.slug = d.slug AND p.is_builtin = TRUE AND p.updated_at = p.created_at
    AND (p.validation_rules <> (d.validation_rules || p.validation_rules)
         OR (p.judge_rubric = '' AND d.rubric <> ''));
