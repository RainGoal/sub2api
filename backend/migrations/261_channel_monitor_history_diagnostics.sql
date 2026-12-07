ALTER TABLE channel_monitor_histories
    ADD COLUMN IF NOT EXISTS diagnostic JSONB;

CREATE INDEX IF NOT EXISTS idx_cmh_monitor_non_ok_checked_at
    ON channel_monitor_histories (monitor_id, checked_at DESC)
    WHERE status <> 'operational' AND diagnostic IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_cmh_non_ok_checked_at
    ON channel_monitor_histories (checked_at DESC)
    WHERE status <> 'operational' AND diagnostic IS NOT NULL;
