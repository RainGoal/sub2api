-- Existing published results do not opt into any additional disclosure.
ALTER TABLE iq_test_prompts
    ADD COLUMN IF NOT EXISTS public_show_prompt BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS public_show_response BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS public_show_artifact BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS public_show_explanation BOOLEAN NOT NULL DEFAULT FALSE;
