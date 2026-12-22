DELETE FROM role_permissions
WHERE permission_id IN (SELECT id FROM permissions WHERE name IN ('payments.gateway.manage', 'payments.gateway.read'));
DELETE FROM permissions WHERE name IN ('payments.gateway.manage', 'payments.gateway.read');
DROP TABLE IF EXISTS payment_attempts;
DROP TABLE IF EXISTS payment_gateway_accounts;
