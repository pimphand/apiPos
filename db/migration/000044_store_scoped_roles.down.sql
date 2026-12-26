DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM roles WHERE store_id IS NOT NULL) THEN
        RAISE EXCEPTION 'Cannot remove store-scoped roles while tenant roles exist';
    END IF;
END $$;

DROP INDEX IF EXISTS idx_roles_store_name;
DROP INDEX IF EXISTS idx_roles_global_name;
DROP INDEX IF EXISTS idx_roles_store_id;

ALTER TABLE roles DROP COLUMN IF EXISTS store_id;
ALTER TABLE roles ADD CONSTRAINT roles_name_key UNIQUE (name);
