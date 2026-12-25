INSERT INTO roles (name, description)
VALUES ('employee', 'Employee self-service account')
ON CONFLICT (name) DO NOTHING;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id FROM roles r CROSS JOIN permissions p
WHERE r.name = 'employee'
  AND p.name IN ('schedules.read', 'schedules.request', 'attendance.read', 'evaluations.read', 'evaluations.acknowledge')
ON CONFLICT (role_id, permission_id) DO NOTHING;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id FROM roles r CROSS JOIN permissions p
WHERE r.name = 'cashier'
  AND p.name IN ('schedules.read', 'attendance.read', 'evaluations.read')
ON CONFLICT (role_id, permission_id) DO NOTHING;

ALTER TABLE employee_payroll_items
    ADD COLUMN deduction_category VARCHAR(30) NOT NULL DEFAULT '',
    ADD COLUMN legal_basis TEXT NOT NULL DEFAULT '',
    ADD COLUMN authorization_reference VARCHAR(200) NOT NULL DEFAULT '';
