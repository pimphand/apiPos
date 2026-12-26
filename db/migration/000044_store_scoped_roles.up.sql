ALTER TABLE roles
    ADD COLUMN store_id UUID REFERENCES stores(id) ON DELETE CASCADE;

ALTER TABLE roles
    DROP CONSTRAINT IF EXISTS roles_name_key;

CREATE INDEX idx_roles_store_id ON roles(store_id);
CREATE UNIQUE INDEX idx_roles_global_name ON roles(name) WHERE store_id IS NULL;
CREATE UNIQUE INDEX idx_roles_store_name ON roles(store_id, name) WHERE store_id IS NOT NULL;
