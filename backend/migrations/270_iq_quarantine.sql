-- IQ restrictions never rewrite the operator switch or any expiring cooldown.
ALTER TABLE accounts
    ADD COLUMN IF NOT EXISTS iq_quarantined BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS iq_manual_override BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS iq_override_at TIMESTAMPTZ;

-- Covers single-account, batch and external updates of the manual switch.
CREATE OR REPLACE FUNCTION iq_stamp_schedule_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.iq_override_at := clock_timestamp();
    RETURN NEW;
END;
$$;
DROP TRIGGER IF EXISTS iq_schedule_change ON accounts;
CREATE TRIGGER iq_schedule_change BEFORE UPDATE OF schedulable ON accounts
    FOR EACH ROW WHEN (OLD.schedulable IS DISTINCT FROM NEW.schedulable)
    EXECUTE FUNCTION iq_stamp_schedule_change();

ALTER TABLE iq_test_schedules
    ADD COLUMN IF NOT EXISTS quarantine_policy JSONB,
    ADD COLUMN IF NOT EXISTS policy_revision BIGINT NOT NULL DEFAULT 0;

ALTER TABLE iq_test_runs
    DROP CONSTRAINT IF EXISTS iq_test_runs_trigger_source_check,
    ADD CONSTRAINT iq_test_runs_trigger_source_check
        CHECK (trigger_source IN ('manual_account','manual_group','manual_batch','scheduled','iq_recovery')),
    ADD COLUMN IF NOT EXISTS iq_context JSONB,
    ADD COLUMN IF NOT EXISTS iq_due_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS quarantine_id BIGINT,
    ADD COLUMN IF NOT EXISTS iq_processed_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS iq_rejudged BOOLEAN NOT NULL DEFAULT FALSE;
CREATE UNIQUE INDEX IF NOT EXISTS idx_iq_scheduled_once ON iq_test_runs (schedule_id,iq_due_at)
    WHERE iq_due_at IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_iq_pending_decision ON iq_test_runs (id)
    WHERE iq_context IS NOT NULL AND iq_processed_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_iq_recovery_history ON iq_test_runs (quarantine_id,id)
    WHERE quarantine_id IS NOT NULL;

-- Snapshot survives history pruning, plan deletion and changes to question or judge.
CREATE TABLE IF NOT EXISTS iq_test_quarantines (
    id BIGSERIAL PRIMARY KEY,
    cycle_id BIGINT NOT NULL,
    account_id BIGINT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    group_id BIGINT NOT NULL,
    schedule_id BIGINT NOT NULL,
    source_run_id BIGINT NOT NULL UNIQUE,
    snapshot JSONB NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('active','paused','manual','observed','released')),
    reason TEXT NOT NULL,
    consecutive_passes INTEGER NOT NULL DEFAULT 0,
    next_run_at TIMESTAMPTZ,
    active_run_id BIGINT,
    lease_until TIMESTAMPTZ,
    last_run_id BIGINT,
    last_score DOUBLE PRECISION,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deadline TIMESTAMPTZ NOT NULL DEFAULT NOW() + INTERVAL '24 hours',
    released_at TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_iq_quarantines_due ON iq_test_quarantines(next_run_at) WHERE status='active';
CREATE INDEX IF NOT EXISTS idx_iq_quarantines_cycle ON iq_test_quarantines(cycle_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_iq_quarantines_active ON iq_test_quarantines(account_id,schedule_id)
    WHERE status IN ('active','paused','manual');
CREATE INDEX IF NOT EXISTS idx_iq_quarantines_schedule ON iq_test_quarantines(schedule_id)
    WHERE status IN ('active','paused','manual');

CREATE TABLE IF NOT EXISTS iq_test_quarantine_actions (
    id BIGSERIAL PRIMARY KEY,
    account_id BIGINT NOT NULL,
    quarantine_id BIGINT,
    admin_id BIGINT NOT NULL,
    action TEXT NOT NULL,
    previous_state TEXT NOT NULL,
    new_state TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
