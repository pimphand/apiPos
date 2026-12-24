DELETE FROM role_permissions WHERE permission_id IN (
    SELECT id FROM permissions WHERE resource IN ('employees', 'schedules', 'attendance', 'payroll', 'evaluations')
);
DELETE FROM permissions WHERE resource IN ('employees', 'schedules', 'attendance', 'payroll', 'evaluations');
