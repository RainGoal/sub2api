ALTER TABLE iq_test_prompts ALTER COLUMN max_tokens SET DEFAULT 16384;

UPDATE iq_test_prompts
SET max_tokens = GREATEST(max_tokens, 16384),
    timeout_seconds = GREATEST(timeout_seconds, 240)
WHERE slug IN ('pelican_bicycle_svg', 'pelican_bicycle_html')
    AND is_builtin = TRUE
    AND updated_at = created_at;
