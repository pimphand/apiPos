CREATE TABLE payment_gateway_accounts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id UUID NOT NULL REFERENCES stores(id) ON DELETE CASCADE,
    provider VARCHAR(20) NOT NULL CHECK (provider IN ('MIDTRANS', 'XENDIT', 'DOKU')),
    environment VARCHAR(20) NOT NULL CHECK (environment IN ('SANDBOX', 'PRODUCTION')),
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    active BOOLEAN NOT NULL DEFAULT FALSE,
    encrypted_credentials BYTEA NOT NULL,
    server_key_hint VARCHAR(8) NOT NULL DEFAULT '',
    client_key_hint VARCHAR(8) NOT NULL DEFAULT '',
    signature_key_hint VARCHAR(8) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (store_id, provider, environment)
);

CREATE INDEX idx_payment_gateway_accounts_store_active
    ON payment_gateway_accounts (store_id, active);
CREATE UNIQUE INDEX idx_payment_gateway_accounts_one_active_per_store
    ON payment_gateway_accounts (store_id) WHERE active = TRUE;

CREATE TABLE payment_attempts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id UUID NOT NULL REFERENCES stores(id) ON DELETE RESTRICT,
    sale_id UUID NOT NULL REFERENCES sales(id) ON DELETE RESTRICT,
    provider VARCHAR(20) NOT NULL CHECK (provider IN ('MIDTRANS', 'XENDIT', 'DOKU')),
    environment VARCHAR(20) NOT NULL CHECK (environment IN ('SANDBOX', 'PRODUCTION')),
    internal_order_id VARCHAR(50) NOT NULL,
    provider_transaction_id VARCHAR(100),
    status VARCHAR(20) NOT NULL CHECK (status IN ('CREATING', 'PENDING', 'PAID', 'FAILED', 'EXPIRED', 'CANCELLED')),
    expected_amount NUMERIC(15,2) NOT NULL CHECK (expected_amount > 0),
    currency CHAR(3) NOT NULL DEFAULT 'IDR',
    expires_at TIMESTAMPTZ,
    checkout_token TEXT,
    checkout_url TEXT,
    provider_status VARCHAR(50),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (provider, internal_order_id)
);

CREATE INDEX idx_payment_attempts_store_status ON payment_attempts (store_id, status);
CREATE INDEX idx_payment_attempts_sale_created ON payment_attempts (sale_id, created_at DESC);
CREATE UNIQUE INDEX idx_payment_attempts_provider_transaction
    ON payment_attempts (store_id, provider, provider_transaction_id)
    WHERE provider_transaction_id IS NOT NULL;

INSERT INTO permissions (name, resource, action, description)
VALUES ('payments.gateway.manage', 'payments', 'gateway.manage', 'Configure payment gateway accounts')
ON CONFLICT (name) DO NOTHING;

INSERT INTO permissions (name, resource, action, description)
VALUES ('payments.gateway.read', 'payments', 'gateway.read', 'View payment gateway availability')
ON CONFLICT (name) DO NOTHING;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r CROSS JOIN permissions p
WHERE r.name IN ('admin', 'superadmin') AND p.name = 'payments.gateway.manage'
ON CONFLICT (role_id, permission_id) DO NOTHING;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r CROSS JOIN permissions p
WHERE r.name IN ('admin', 'manager', 'cashier') AND p.name = 'payments.gateway.read'
ON CONFLICT (role_id, permission_id) DO NOTHING;
