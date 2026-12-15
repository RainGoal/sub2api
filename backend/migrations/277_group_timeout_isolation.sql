-- Store the policy separately from the account's global scheduling restrictions.
CREATE TABLE IF NOT EXISTS group_timeout_policies (
    group_id BIGINT PRIMARY KEY REFERENCES groups(id) ON DELETE CASCADE,
    revision BIGINT NOT NULL,
    settings JSONB NOT NULL,
    updated_by BIGINT NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

CREATE TABLE IF NOT EXISTS group_timeout_cases (
    id BIGSERIAL PRIMARY KEY,
    group_id BIGINT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    account_id BIGINT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    model TEXT NOT NULL,
    effort TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('active','paused','manual','released')),
    reason TEXT NOT NULL,
    failures INTEGER NOT NULL,
    passes INTEGER NOT NULL DEFAULT 0,
    required_passes INTEGER NOT NULL,
    probes INTEGER NOT NULL DEFAULT 0,
    started_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    next_at TIMESTAMPTZ,
    deadline TIMESTAMPTZ,
    lease_until TIMESTAMPTZ,
    released_at TIMESTAMPTZ,
    last_ms BIGINT NOT NULL DEFAULT 0,
    version BIGINT NOT NULL DEFAULT 1,
    followup_event_id BIGINT,
    relapse BOOLEAN NOT NULL DEFAULT FALSE,
    CHECK ((status='released') = (released_at IS NOT NULL))
);
CREATE UNIQUE INDEX IF NOT EXISTS group_timeout_live
    ON group_timeout_cases(group_id, account_id) WHERE released_at IS NULL;
CREATE INDEX IF NOT EXISTS group_timeout_history
    ON group_timeout_cases(group_id, account_id, id DESC);
CREATE INDEX IF NOT EXISTS group_timeout_due
    ON group_timeout_cases(LEAST(next_at, deadline), id) WHERE status='active';

CREATE TABLE IF NOT EXISTS group_timeout_events (
    id BIGSERIAL PRIMARY KEY,
    group_id BIGINT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    account_id BIGINT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    case_id BIGINT REFERENCES group_timeout_cases(id) ON DELETE CASCADE,
    revision BIGINT NOT NULL,
    kind TEXT NOT NULL,
    request_id TEXT NOT NULL DEFAULT '',
    attempt_id BIGINT NOT NULL DEFAULT 0,
    next_account_id BIGINT NOT NULL DEFAULT 0,
    model TEXT NOT NULL DEFAULT '',
    effort TEXT NOT NULL DEFAULT '',
    phase TEXT NOT NULL DEFAULT '',
    reason TEXT NOT NULL DEFAULT '',
    elapsed_ms BIGINT NOT NULL DEFAULT 0,
    cost NUMERIC(24,12),
    at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    actor BIGINT NOT NULL DEFAULT 0,
    counted BOOLEAN NOT NULL DEFAULT FALSE
);
-- Different upstream attempts on the same binding count once per user request.
CREATE UNIQUE INDEX IF NOT EXISTS group_timeout_request
    ON group_timeout_events(group_id, account_id, request_id, kind)
    WHERE request_id<>'' AND kind IN ('timeout','switch','saved','success');
CREATE INDEX IF NOT EXISTS group_timeout_window
    ON group_timeout_events(group_id, account_id, at)
    WHERE counted AND case_id IS NULL;
CREATE INDEX IF NOT EXISTS group_timeout_timeline
    ON group_timeout_events(case_id, at, id) WHERE case_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS group_timeout_stats
    ON group_timeout_events(group_id, account_id, kind);

-- BindGroups and BindGroupsWithPriority replace rows even for unchanged
-- memberships. Only a removal still visible at commit ends the binding.
CREATE OR REPLACE FUNCTION group_timeout_unbind() RETURNS TRIGGER LANGUAGE plpgsql AS $$
DECLARE
    rev BIGINT;
BEGIN
    IF EXISTS (SELECT 1 FROM account_groups WHERE group_id=OLD.group_id AND account_id=OLD.account_id) THEN
        RETURN NULL;
    END IF;
    UPDATE group_timeout_policies SET revision=revision+1,
        settings=settings #- ARRAY['overrides',OLD.account_id::text], updated_at=clock_timestamp()
        WHERE group_id=OLD.group_id RETURNING revision INTO rev;
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    UPDATE group_timeout_events SET counted=FALSE
        WHERE group_id=OLD.group_id AND account_id=OLD.account_id AND counted AND case_id IS NULL;
    WITH closed AS (
        UPDATE group_timeout_cases SET status='released', reason='unbound', released_at=clock_timestamp(),
            lease_until=NULL, next_at=NULL, version=version+1
        WHERE group_id=OLD.group_id AND account_id=OLD.account_id AND released_at IS NULL
        RETURNING id, group_id, account_id, released_at
    )
    INSERT INTO group_timeout_events(group_id,account_id,case_id,revision,kind,reason,at)
        SELECT group_id,account_id,id,rev,'released','unbound',released_at FROM closed;
    RETURN NULL;
END;
$$;
DROP TRIGGER IF EXISTS group_timeout_unbind_trigger ON account_groups;
CREATE CONSTRAINT TRIGGER group_timeout_unbind_trigger
    AFTER DELETE ON account_groups DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION group_timeout_unbind();
