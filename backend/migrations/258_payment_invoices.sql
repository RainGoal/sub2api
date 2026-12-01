-- Custom invoicing for balance recharge and subscription orders.
-- All invoice data lives in isolated tables; payment_orders and its Ent schema
-- stay untouched so upstream merges do not conflict with generated code.

-- 1. Per-order invoice snapshot, written in the same transaction as the order.
CREATE TABLE IF NOT EXISTS payment_order_invoices (
    order_id            BIGINT PRIMARY KEY REFERENCES payment_orders(id) ON DELETE CASCADE,
    user_id             BIGINT NOT NULL,
    order_type          VARCHAR(20) NOT NULL,
    invoice_type        VARCHAR(20) NOT NULL,
    tax_rate            NUMERIC(10,4) NOT NULL DEFAULT 0,
    match_base_cny      NUMERIC(20,2) NOT NULL DEFAULT 0,
    tax_deduct_usd      NUMERIC(20,2) NOT NULL DEFAULT 0,
    tax_surcharge_cny   NUMERIC(20,2) NOT NULL DEFAULT 0,
    invoice_amount_cny  NUMERIC(20,2) NOT NULL DEFAULT 0,
    bonus_keep_percent  NUMERIC(10,4) NOT NULL DEFAULT 0,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_payment_order_invoices_user_created
    ON payment_order_invoices(user_id, created_at DESC);

-- 2. Saved invoice titles per user.
CREATE TABLE IF NOT EXISTS invoice_titles (
    id                  BIGSERIAL PRIMARY KEY,
    user_id             BIGINT NOT NULL,
    invoice_type        VARCHAR(20) NOT NULL,
    title_type          VARCHAR(20) NOT NULL,
    title_name          VARCHAR(200) NOT NULL,
    tax_id              VARCHAR(64) NOT NULL DEFAULT '',
    receiver_email      VARCHAR(255) NOT NULL,
    company_address     VARCHAR(300) NOT NULL DEFAULT '',
    company_phone       VARCHAR(64) NOT NULL DEFAULT '',
    bank_name           VARCHAR(200) NOT NULL DEFAULT '',
    bank_account        VARCHAR(64) NOT NULL DEFAULT '',
    is_default          BOOLEAN NOT NULL DEFAULT FALSE,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_invoice_titles_user
    ON invoice_titles(user_id, is_default DESC, updated_at DESC);

-- 3. Invoice applications: one application is one issued invoice.
CREATE TABLE IF NOT EXISTS invoice_applications (
    id                  BIGSERIAL PRIMARY KEY,
    application_no      VARCHAR(40) NOT NULL UNIQUE,
    user_id             BIGINT NOT NULL,
    user_email          VARCHAR(255) NOT NULL DEFAULT '',
    invoice_type        VARCHAR(20) NOT NULL,
    title_type          VARCHAR(20) NOT NULL,
    title_name          VARCHAR(200) NOT NULL,
    tax_id              VARCHAR(64) NOT NULL DEFAULT '',
    receiver_email      VARCHAR(255) NOT NULL,
    company_address     VARCHAR(300) NOT NULL DEFAULT '',
    company_phone       VARCHAR(64) NOT NULL DEFAULT '',
    bank_name           VARCHAR(200) NOT NULL DEFAULT '',
    bank_account        VARCHAR(64) NOT NULL DEFAULT '',
    total_amount_cny    NUMERIC(20,2) NOT NULL,
    order_count         INT NOT NULL DEFAULT 1,
    status              VARCHAR(30) NOT NULL DEFAULT 'pending',
    invoice_number      VARCHAR(100) NOT NULL DEFAULT '',
    file_object_key     VARCHAR(500) NOT NULL DEFAULT '',
    file_storage_source VARCHAR(30) NOT NULL DEFAULT '',
    file_storage_bucket TEXT NOT NULL DEFAULT '',
    file_storage_endpoint TEXT NOT NULL DEFAULT '',
    file_storage_region TEXT NOT NULL DEFAULT '',
    file_storage_force_path_style BOOLEAN NOT NULL DEFAULT FALSE,
    file_name           VARCHAR(255) NOT NULL DEFAULT '',
    file_content_type   VARCHAR(100) NOT NULL DEFAULT '',
    file_size           BIGINT NOT NULL DEFAULT 0,
    file_uploaded_at    TIMESTAMPTZ,
    file_expires_at     TIMESTAMPTZ,
    external_url        TEXT NOT NULL DEFAULT '',
    revision_reason     TEXT NOT NULL DEFAULT '',
    cancel_reason       TEXT NOT NULL DEFAULT '',
    admin_remark        TEXT NOT NULL DEFAULT '',
    processed_by        BIGINT,
    processed_at        TIMESTAMPTZ,
    issued_at           TIMESTAMPTZ,
    red_flushed_at      TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_invoice_applications_user_created
    ON invoice_applications(user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_invoice_applications_status_created
    ON invoice_applications(status, created_at DESC);

-- 4. Application-to-order links. The partial unique index lets an order belong
-- to at most one active application, which also guards concurrent submissions.
CREATE TABLE IF NOT EXISTS invoice_application_orders (
    id                  BIGSERIAL PRIMARY KEY,
    application_id      BIGINT NOT NULL REFERENCES invoice_applications(id) ON DELETE CASCADE,
    order_id            BIGINT NOT NULL REFERENCES payment_orders(id) ON DELETE CASCADE,
    invoice_amount_cny  NUMERIC(20,2) NOT NULL,
    is_active           BOOLEAN NOT NULL DEFAULT TRUE,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_invoice_app_orders_app
    ON invoice_application_orders(application_id);
CREATE UNIQUE INDEX IF NOT EXISTS uq_invoice_app_orders_active_order
    ON invoice_application_orders(order_id) WHERE is_active = TRUE;
