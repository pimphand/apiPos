ALTER TABLE products
    ADD COLUMN kds_station VARCHAR(16) NOT NULL DEFAULT 'KITCHEN',
    ADD CONSTRAINT chk_products_kds_station CHECK (kds_station IN ('BAR', 'KITCHEN'));

ALTER TABLE sale_items
    ADD COLUMN kds_station VARCHAR(16) NOT NULL DEFAULT 'KITCHEN',
    ADD CONSTRAINT chk_sale_items_kds_station CHECK (kds_station IN ('BAR', 'KITCHEN'));

CREATE TABLE kds_tickets (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id UUID NOT NULL REFERENCES stores(id) ON DELETE CASCADE,
    sale_id UUID NOT NULL REFERENCES sales(id) ON DELETE CASCADE,
    station VARCHAR(16) NOT NULL CHECK (station IN ('BAR', 'KITCHEN')),
    status VARCHAR(16) NOT NULL DEFAULT 'QUEUED'
        CHECK (status IN ('QUEUED', 'PREPARING', 'READY', 'CANCELLED')),
    is_priority BOOLEAN NOT NULL DEFAULT FALSE,
    started_at TIMESTAMPTZ,
    ready_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (store_id, sale_id, station)
);

CREATE INDEX idx_kds_tickets_store_queue
    ON kds_tickets (store_id, station, status, is_priority DESC, created_at);

INSERT INTO permissions (name, resource, action, description) VALUES
    ('kds.read', 'kds', 'read', 'View kitchen display tickets'),
    ('kds.update', 'kds', 'update', 'Update kitchen display tickets')
ON CONFLICT (name) DO NOTHING;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r
CROSS JOIN permissions p
WHERE r.name IN ('admin', 'manager', 'cashier')
  AND p.name IN ('kds.read', 'kds.update')
ON CONFLICT (role_id, permission_id) DO NOTHING;
