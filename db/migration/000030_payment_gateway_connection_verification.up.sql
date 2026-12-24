ALTER TABLE payment_gateway_accounts
    ADD COLUMN connection_verified_at TIMESTAMPTZ;

-- Existing credentials have not passed the new provider connection check.
-- Keep in-flight attempts readable, but require an admin to verify the gateway again.
UPDATE payment_gateway_accounts
SET active = FALSE;
