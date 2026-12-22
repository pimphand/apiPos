INSERT INTO roles (name, description)
VALUES ('kitchen', 'Access to the Kitchen Display System')
ON CONFLICT (name) DO NOTHING;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r
CROSS JOIN permissions p
WHERE r.name = 'kitchen'
  AND p.name IN ('kds.read', 'kds.update')
ON CONFLICT (role_id, permission_id) DO NOTHING;

DELETE FROM role_permissions
WHERE role_id IN (SELECT id FROM roles WHERE name IN ('admin', 'manager', 'cashier'))
  AND permission_id IN (SELECT id FROM permissions WHERE name IN ('kds.read', 'kds.update'));
