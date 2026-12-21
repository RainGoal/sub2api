-- A skipped isolation has no case. Keep the decision on its own event.
ALTER TABLE group_timeout_events ADD COLUMN IF NOT EXISTS decision JSONB;
CREATE UNIQUE INDEX IF NOT EXISTS group_timeout_skip_once
    ON group_timeout_events(group_id,account_id,request_id)
    WHERE kind='isolation_skipped';
CREATE INDEX IF NOT EXISTS group_timeout_skip_history
    ON group_timeout_events(group_id,at DESC,id DESC)
    WHERE kind='isolation_skipped';
