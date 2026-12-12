-- Existing quarantines and old writers always blocked the whole account.
ALTER TABLE iq_test_quarantines
    ADD COLUMN IF NOT EXISTS scope TEXT NOT NULL DEFAULT 'account'
    CHECK (scope IN ('account','group'));

ALTER TABLE accounts
    ADD COLUMN IF NOT EXISTS iq_quarantined_group_ids JSONB NOT NULL DEFAULT '[]'::jsonb;

-- A plan can move to another group while its previous quarantine is still recovering.
CREATE UNIQUE INDEX IF NOT EXISTS idx_iq_quarantines_active_scope
    ON iq_test_quarantines(account_id, schedule_id, (CASE WHEN scope='group' THEN group_id ELSE 0 END))
    WHERE status IN ('active','paused','manual');
DROP INDEX IF EXISTS idx_iq_quarantines_active;

ALTER TABLE iq_test_quarantine_actions ADD COLUMN IF NOT EXISTS group_id BIGINT;
CREATE INDEX IF NOT EXISTS idx_iq_group_release_time
    ON iq_test_quarantine_actions(account_id, created_at DESC, group_id)
    WHERE action='release' AND group_id IS NOT NULL;
