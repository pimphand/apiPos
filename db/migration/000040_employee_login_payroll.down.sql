DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM users WHERE role_id = (SELECT id FROM roles WHERE name = 'employee')) THEN
        RAISE EXCEPTION 'Cannot remove employee role while login accounts still use it';
    END IF;
END $$;

ALTER TABLE employee_payroll_items
    DROP COLUMN authorization_reference,
    DROP COLUMN legal_basis,
    DROP COLUMN deduction_category;

DELETE FROM role_permissions WHERE role_id = (SELECT id FROM roles WHERE name = 'employee');
DELETE FROM roles WHERE name = 'employee';
DELETE FROM role_permissions
WHERE role_id = (SELECT id FROM roles WHERE name = 'cashier')
  AND permission_id IN (SELECT id FROM permissions WHERE name IN ('schedules.read', 'attendance.read', 'evaluations.read'));
