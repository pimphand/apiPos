DELETE FROM role_permissions
WHERE permission_id IN (SELECT id FROM permissions WHERE name IN ('kds.read', 'kds.update'));

DELETE FROM permissions WHERE name IN ('kds.read', 'kds.update');

DROP TABLE IF EXISTS kds_tickets;

ALTER TABLE sale_items
    DROP CONSTRAINT IF EXISTS chk_sale_items_kds_station,
    DROP COLUMN IF EXISTS kds_station;

ALTER TABLE products
    DROP CONSTRAINT IF EXISTS chk_products_kds_station,
    DROP COLUMN IF EXISTS kds_station;
