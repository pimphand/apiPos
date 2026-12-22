DELETE FROM role_permissions
WHERE role_id = (SELECT id FROM roles WHERE name = 'kitchen')
  AND permission_id IN (SELECT id FROM permissions WHERE name IN ('kds.read', 'kds.update'));

DELETE FROM roles
WHERE name = 'kitchen'
  AND NOT EXISTS (SELECT 1 FROM users WHERE users.role_id = roles.id);

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r
CROSS JOIN permissions p
WHERE r.name IN ('admin', 'manager', 'cashier')
  AND p.name IN ('kds.read', 'kds.update')
ON CONFLICT (role_id, permission_id) DO NOTHING;
