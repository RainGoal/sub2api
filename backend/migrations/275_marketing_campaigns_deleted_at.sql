-- Retain deliveries and event history, including the per-session impression limit.
ALTER TABLE marketing_campaigns ADD COLUMN IF NOT EXISTS deleted_at timestamptz;
