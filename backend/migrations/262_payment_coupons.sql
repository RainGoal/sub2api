CREATE TABLE IF NOT EXISTS payment_coupon_templates (
    id BIGSERIAL PRIMARY KEY,
    code VARCHAR(64) NOT NULL UNIQUE,
    name VARCHAR(120) NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    scope VARCHAR(20) NOT NULL CHECK (scope IN ('subscription', 'balance', 'all')),
    plan_ids JSONB NOT NULL DEFAULT '[]'::jsonb,
    discount_type VARCHAR(20) NOT NULL CHECK (discount_type IN ('percent', 'fixed_amount')),
    discount_value NUMERIC(20,2) NOT NULL,
    max_discount_amount NUMERIC(20,2),
    min_order_amount NUMERIC(20,2) NOT NULL DEFAULT 0,
    currency VARCHAR(10) NOT NULL DEFAULT 'CNY' CHECK (currency IN ('CNY', 'USD', 'ANY')),
    stack_with_recharge_bonus BOOLEAN NOT NULL DEFAULT FALSE,
    stack_with_invoice BOOLEAN NOT NULL DEFAULT TRUE,
    validity_type VARCHAR(20) NOT NULL DEFAULT 'fixed_range' CHECK (validity_type IN ('fixed_range', 'relative_days')),
    valid_from TIMESTAMPTZ,
    valid_until TIMESTAMPTZ,
    valid_days INT,
    max_per_user INT NOT NULL DEFAULT 1,
    status VARCHAR(20) NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'disabled')),
    created_by BIGINT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_coupon_templates_status_created ON payment_coupon_templates(status, created_at DESC);

CREATE TABLE IF NOT EXISTS payment_coupon_issue_batches (
    id BIGSERIAL PRIMARY KEY,
    template_id BIGINT NOT NULL REFERENCES payment_coupon_templates(id) ON DELETE RESTRICT,
    target_type VARCHAR(30) NOT NULL CHECK (target_type IN ('specific_users', 'all_active_users')),
    requested_count INT NOT NULL DEFAULT 0,
    issued_count INT NOT NULL DEFAULT 0,
    skipped_count INT NOT NULL DEFAULT 0,
    grant_note VARCHAR(200) NOT NULL DEFAULT '',
    remark TEXT NOT NULL DEFAULT '',
    issued_by BIGINT NOT NULL,
    revoked_count INT NOT NULL DEFAULT 0,
    revoked_by BIGINT,
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_coupon_issue_batches_template_created ON payment_coupon_issue_batches(template_id, created_at DESC);

CREATE TABLE IF NOT EXISTS user_coupons (
    id BIGSERIAL PRIMARY KEY,
    template_id BIGINT NOT NULL REFERENCES payment_coupon_templates(id) ON DELETE RESTRICT,
    issue_batch_id BIGINT REFERENCES payment_coupon_issue_batches(id) ON DELETE SET NULL,
    user_id BIGINT NOT NULL,
    status VARCHAR(20) NOT NULL DEFAULT 'available' CHECK (status IN ('available', 'locked', 'used', 'expired', 'revoked')),
    grant_note VARCHAR(200) NOT NULL DEFAULT '',
    starts_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ,
    notified_at TIMESTAMPTZ,
    locked_order_id BIGINT,
    locked_at TIMESTAMPTZ,
    used_order_id BIGINT,
    used_at TIMESTAMPTZ,
    revoked_by BIGINT,
    revoked_at TIMESTAMPTZ,
    revoke_reason TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_user_coupons_user_status_exp ON user_coupons(user_id, status, expires_at);
CREATE INDEX IF NOT EXISTS idx_user_coupons_user_unnotified ON user_coupons(user_id, created_at DESC) WHERE status = 'available' AND notified_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_user_coupons_template_user ON user_coupons(template_id, user_id);
CREATE INDEX IF NOT EXISTS idx_user_coupons_batch_status ON user_coupons(issue_batch_id, status) WHERE issue_batch_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_user_coupons_locked_order ON user_coupons(locked_order_id) WHERE locked_order_id IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS uq_user_coupons_batch_user ON user_coupons(issue_batch_id, user_id) WHERE issue_batch_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS payment_order_coupons (
    order_id BIGINT PRIMARY KEY REFERENCES payment_orders(id) ON DELETE CASCADE,
    user_id BIGINT NOT NULL,
    user_coupon_id BIGINT NOT NULL REFERENCES user_coupons(id) ON DELETE RESTRICT,
    template_id BIGINT NOT NULL,
    coupon_code VARCHAR(64) NOT NULL,
    coupon_name VARCHAR(120) NOT NULL,
    order_type VARCHAR(20) NOT NULL,
    discount_type VARCHAR(20) NOT NULL,
    discount_value NUMERIC(20,2) NOT NULL,
    currency VARCHAR(10) NOT NULL,
    original_order_amount NUMERIC(20,2) NOT NULL DEFAULT 0,
    original_pay_base NUMERIC(20,2) NOT NULL DEFAULT 0,
    discount_amount NUMERIC(20,2) NOT NULL DEFAULT 0,
    discounted_pay_base NUMERIC(20,2) NOT NULL DEFAULT 0,
    credit_bonus_usd NUMERIC(20,2) NOT NULL DEFAULT 0,
    status VARCHAR(30) NOT NULL DEFAULT 'locked' CHECK (status IN ('locked', 'consumed', 'released', 'refunded_kept', 'refunded_returned')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_payment_order_coupons_user_created ON payment_order_coupons(user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_payment_order_coupons_template ON payment_order_coupons(template_id);
