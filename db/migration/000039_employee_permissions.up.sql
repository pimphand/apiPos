INSERT INTO permissions (name, resource, action, description) VALUES
    ('employees.create', 'employees', 'create', 'Create employee profiles'),
    ('employees.read', 'employees', 'read', 'View employee profiles and documents'),
    ('employees.update', 'employees', 'update', 'Update employee profiles and documents'),
    ('employees.delete', 'employees', 'delete', 'Delete employee documents'),
    ('schedules.create', 'schedules', 'create', 'Create employee schedules'),
    ('schedules.read', 'schedules', 'read', 'View employee schedules'),
    ('schedules.update', 'schedules', 'update', 'Update schedules and requests'),
    ('schedules.request', 'schedules', 'request', 'Request time off or shift swaps'),
    ('schedules.approve', 'schedules', 'approve', 'Approve schedule requests'),
    ('attendance.read', 'attendance', 'read', 'View attendance records'),
    ('attendance.manage', 'attendance', 'manage', 'Set employee attendance credentials'),
    ('attendance.correct', 'attendance', 'correct', 'Correct attendance records'),
    ('payroll.read', 'payroll', 'read', 'View payroll and payslips'),
    ('payroll.manage', 'payroll', 'manage', 'Set compensation and create payroll runs'),
    ('payroll.approve', 'payroll', 'approve', 'Approve payroll runs'),
    ('payroll.pay', 'payroll', 'pay', 'Mark payroll runs paid'),
    ('evaluations.read', 'evaluations', 'read', 'View performance reviews'),
    ('evaluations.create', 'evaluations', 'create', 'Create performance reviews'),
    ('evaluations.acknowledge', 'evaluations', 'acknowledge', 'Acknowledge own performance reviews')
ON CONFLICT (name) DO NOTHING;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id FROM roles r CROSS JOIN permissions p
WHERE r.name = 'admin' AND p.resource IN ('employees', 'schedules', 'attendance', 'payroll', 'evaluations')
ON CONFLICT (role_id, permission_id) DO NOTHING;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id FROM roles r JOIN permissions p ON p.name IN (
    'employees.read', 'schedules.create', 'schedules.read', 'schedules.update',
    'schedules.request', 'schedules.approve', 'attendance.read', 'attendance.correct',
    'evaluations.read', 'evaluations.create'
)
WHERE r.name = 'manager'
ON CONFLICT (role_id, permission_id) DO NOTHING;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id FROM roles r JOIN permissions p ON p.name = 'schedules.request'
WHERE r.name = 'cashier'
ON CONFLICT (role_id, permission_id) DO NOTHING;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id FROM roles r JOIN permissions p ON p.name = 'evaluations.acknowledge'
WHERE r.name IN ('admin', 'manager', 'cashier')
ON CONFLICT (role_id, permission_id) DO NOTHING;
