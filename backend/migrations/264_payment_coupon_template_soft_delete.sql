ALTER TABLE payment_coupon_templates ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ;

CREATE INDEX IF NOT EXISTS idx_coupon_templates_active_created
    ON payment_coupon_templates(status, created_at DESC) WHERE deleted_at IS NULL;
