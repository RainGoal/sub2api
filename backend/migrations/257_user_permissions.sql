ALTER TABLE users ADD COLUMN IF NOT EXISTS permissions JSONB NOT NULL DEFAULT '[]'::jsonb;

CREATE INDEX IF NOT EXISTS idx_users_permissions_gin ON users USING GIN (permissions) WHERE deleted_at IS NULL;
