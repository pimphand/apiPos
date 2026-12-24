CREATE TABLE store_payment_methods (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id UUID NOT NULL REFERENCES stores(id) ON DELETE CASCADE,
    code VARCHAR(30) NOT NULL CHECK (code IN ('CASH', 'CARD', 'BANK_TRANSFER', 'QRIS', 'OTHER')),
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (store_id, code)
);

CREATE INDEX idx_store_payment_methods_store ON store_payment_methods(store_id);

INSERT INTO store_payment_methods (store_id, code, enabled)
SELECT stores.id, method.code, method.enabled
FROM stores
CROSS JOIN LATERAL (VALUES
    ('CASH', TRUE),
    ('CARD', TRUE),
    ('BANK_TRANSFER', TRUE),
    ('QRIS', EXISTS (
        SELECT 1 FROM payment_gateway_accounts
        WHERE payment_gateway_accounts.store_id = stores.id
          AND payment_gateway_accounts.active = TRUE
          AND payment_gateway_accounts.enabled = TRUE
          AND octet_length(payment_gateway_accounts.encrypted_credentials) > 0
    )),
    ('OTHER', TRUE)
) AS method(code, enabled);
