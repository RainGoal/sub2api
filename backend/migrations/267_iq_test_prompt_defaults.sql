ALTER TABLE iq_test_prompts ALTER COLUMN max_tokens SET DEFAULT 8192;

UPDATE iq_test_prompts
SET max_tokens = 8192
WHERE slug IN ('pelican_bicycle_svg', 'pelican_bicycle_html')
    AND is_builtin = TRUE
    AND max_tokens = 4096
    AND reasoning_effort IS NULL
    AND updated_at = created_at;
