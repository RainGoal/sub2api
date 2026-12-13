-- No seed data. Older servers ignore these tables. Pause campaigns before rollback.
CREATE TABLE IF NOT EXISTS marketing_assets (
    id bigserial PRIMARY KEY,
    mime_type text NOT NULL CHECK (mime_type IN ('image/png','image/webp','image/jpeg')),
    width integer NOT NULL CHECK (width BETWEEN 1 AND 4096),
    height integer NOT NULL CHECK (height BETWEEN 1 AND 4096),
    content bytea NOT NULL CHECK (octet_length(content) BETWEEN 1 AND 5242880),
    size_bytes integer GENERATED ALWAYS AS (octet_length(content)) STORED,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS marketing_campaigns (
    id bigserial PRIMARY KEY,
    version bigint NOT NULL DEFAULT 1,
    state text NOT NULL DEFAULT 'draft' CHECK (state IN ('draft','published','paused','ended')),
    name text NOT NULL,
    priority bigint NOT NULL,
    starts_at timestamptz,
    ends_at timestamptz,
    audience jsonb NOT NULL,
    trigger_config jsonb NOT NULL,
    frequency jsonb NOT NULL,
    creative jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (state = 'draft' OR starts_at IS NOT NULL),
    CHECK (ends_at > starts_at)
);
CREATE INDEX IF NOT EXISTS marketing_published_priority
    ON marketing_campaigns (priority DESC, id) WHERE state = 'published';

CREATE TABLE IF NOT EXISTS marketing_opt_outs (
    user_id bigint PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS marketing_deliveries (
    id uuid PRIMARY KEY,
    user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    session_id text NOT NULL,
    request_id uuid NOT NULL,
    campaign_id bigint NOT NULL REFERENCES marketing_campaigns(id),
    version bigint NOT NULL,
    element_ids text[] NOT NULL,
    expires_at timestamptz NOT NULL,
    impressed_at timestamptz,
    UNIQUE (user_id,session_id,request_id)
);
CREATE UNIQUE INDEX IF NOT EXISTS marketing_session_exposure
    ON marketing_deliveries (user_id,session_id) WHERE impressed_at IS NOT NULL;
CREATE INDEX IF NOT EXISTS marketing_reservations
    ON marketing_deliveries (user_id,expires_at) WHERE impressed_at IS NULL;
CREATE INDEX IF NOT EXISTS marketing_history
    ON marketing_deliveries (user_id,campaign_id,impressed_at) WHERE impressed_at IS NOT NULL;
CREATE INDEX IF NOT EXISTS marketing_stats
    ON marketing_deliveries (campaign_id,impressed_at) WHERE impressed_at IS NOT NULL;

CREATE TABLE IF NOT EXISTS marketing_events (
    delivery_id uuid NOT NULL REFERENCES marketing_deliveries(id) ON DELETE CASCADE,
    kind text NOT NULL CHECK (kind IN ('impression','click','close')),
    element_id text,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (delivery_id,kind)
);
