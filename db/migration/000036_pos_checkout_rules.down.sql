DROP TABLE IF EXISTS sale_refunds;
DROP TABLE IF EXISTS cash_movements;

DELETE FROM role_permissions
WHERE permission_id IN (SELECT id FROM permissions WHERE name IN ('cashier.cash_movement', 'cashier.review_shift'));
DELETE FROM permissions WHERE name IN ('cashier.cash_movement', 'cashier.review_shift');

ALTER TABLE cashier_shifts
    DROP COLUMN IF EXISTS review_note,
    DROP COLUMN IF EXISTS reviewed_at,
    DROP COLUMN IF EXISTS reviewed_by,
    DROP COLUMN IF EXISTS review_status,
    DROP COLUMN IF EXISTS cash_out,
    DROP COLUMN IF EXISTS cash_in;

DROP INDEX IF EXISTS idx_sales_order_group_id;
DROP INDEX IF EXISTS idx_sales_order_channel;
ALTER TABLE sales
    DROP COLUMN IF EXISTS refund_reason,
    DROP COLUMN IF EXISTS cancel_reason,
    DROP COLUMN IF EXISTS parent_sale_id,
    DROP COLUMN IF EXISTS order_group_id,
    DROP COLUMN IF EXISTS service_charge,
    DROP COLUMN IF EXISTS service_charge_taxable,
    DROP COLUMN IF EXISTS service_charge_rate,
    DROP COLUMN IF EXISTS tax_rate,
    DROP COLUMN IF EXISTS discount_type,
    DROP COLUMN IF EXISTS order_channel;

ALTER TABLE store_settings
    DROP COLUMN IF EXISTS max_discount_rate,
    DROP COLUMN IF EXISTS service_charge_taxable,
    DROP COLUMN IF EXISTS service_charge_rate;
