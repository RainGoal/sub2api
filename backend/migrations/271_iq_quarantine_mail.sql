CREATE TABLE IF NOT EXISTS iq_quarantine_mail (
    id BIGSERIAL PRIMARY KEY,
    cycle_id BIGINT NOT NULL,
    event TEXT NOT NULL CHECK (event IN ('quarantined', 'released')),
    recipient TEXT NOT NULL,
    payload JSONB NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','sending','sent','retry','failed','cancelled','unknown')),
    attempts INTEGER NOT NULL DEFAULT 0,
    due_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    superseded BOOLEAN NOT NULL DEFAULT FALSE,
    UNIQUE (cycle_id, event, recipient)
);

CREATE INDEX IF NOT EXISTS iq_quarantine_mail_due_idx
    ON iq_quarantine_mail (due_at, id) WHERE status IN ('pending','retry','sending');
