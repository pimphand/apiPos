ALTER TABLE store_settings
    ADD COLUMN service_charge_rate NUMERIC(5,2) NOT NULL DEFAULT 0
        CHECK (service_charge_rate >= 0 AND service_charge_rate <= 100),
    ADD COLUMN service_charge_taxable BOOLEAN NOT NULL DEFAULT TRUE,
    ADD COLUMN max_discount_rate NUMERIC(5,2) NOT NULL DEFAULT 100
        CHECK (max_discount_rate >= 0 AND max_discount_rate <= 100);

ALTER TABLE sales
    ADD COLUMN order_channel VARCHAR(20) NOT NULL DEFAULT 'DINE_IN'
        CHECK (order_channel IN ('DINE_IN', 'TAKEAWAY', 'DELIVERY', 'OTHER')),
    ADD COLUMN discount_type VARCHAR(10) NOT NULL DEFAULT 'AMOUNT'
        CHECK (discount_type IN ('AMOUNT', 'PERCENT')),
    ADD COLUMN tax_rate NUMERIC(5,2) NOT NULL DEFAULT 11,
    ADD COLUMN service_charge_rate NUMERIC(5,2) NOT NULL DEFAULT 0,
    ADD COLUMN service_charge NUMERIC(15,2) NOT NULL DEFAULT 0,
    ADD COLUMN service_charge_taxable BOOLEAN NOT NULL DEFAULT TRUE,
    ADD COLUMN order_group_id UUID,
    ADD COLUMN parent_sale_id UUID REFERENCES sales(id),
    ADD COLUMN cancel_reason TEXT,
    ADD COLUMN refund_reason TEXT;

CREATE INDEX idx_sales_order_channel ON sales(store_id, order_channel);
CREATE INDEX idx_sales_order_group_id ON sales(order_group_id);

CREATE TABLE cash_movements (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id UUID NOT NULL REFERENCES stores(id),
    shift_id UUID NOT NULL REFERENCES cashier_shifts(id),
    type VARCHAR(3) NOT NULL CHECK (type IN ('IN', 'OUT')),
    amount NUMERIC(15,2) NOT NULL CHECK (amount > 0),
    reason TEXT NOT NULL,
    reference VARCHAR(100) NOT NULL DEFAULT '',
    created_by UUID NOT NULL REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_cash_movements_shift ON cash_movements(store_id, shift_id, created_at);

ALTER TABLE cashier_shifts
    ADD COLUMN cash_in NUMERIC(15,2) NOT NULL DEFAULT 0,
    ADD COLUMN cash_out NUMERIC(15,2) NOT NULL DEFAULT 0,
    ADD COLUMN review_status VARCHAR(12) NOT NULL DEFAULT 'NOT_REQUIRED'
        CHECK (review_status IN ('NOT_REQUIRED', 'PENDING', 'APPROVED', 'REJECTED')),
    ADD COLUMN reviewed_by UUID REFERENCES users(id),
    ADD COLUMN reviewed_at TIMESTAMPTZ,
    ADD COLUMN review_note TEXT NOT NULL DEFAULT '';

CREATE TABLE sale_refunds (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id UUID NOT NULL REFERENCES stores(id),
    sale_id UUID NOT NULL REFERENCES sales(id),
    shift_id UUID REFERENCES cashier_shifts(id),
    amount NUMERIC(15,2) NOT NULL CHECK (amount > 0),
    payment_method VARCHAR(20) NOT NULL,
    reference VARCHAR(100) NOT NULL DEFAULT '',
    provider VARCHAR(30) NOT NULL DEFAULT '',
    provider_refund_id VARCHAR(100) NOT NULL DEFAULT '',
    status VARCHAR(12) NOT NULL CHECK (status IN ('PENDING', 'COMPLETED', 'FAILED')),
    reason TEXT NOT NULL,
    created_by UUID NOT NULL REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_sale_refunds_sale ON sale_refunds(store_id, sale_id, created_at);

INSERT INTO permissions (name, resource, action, description)
VALUES
    ('cashier.cash_movement', 'cashier', 'cash_movement', 'Record cash in or out'),
    ('cashier.review_shift', 'cashier', 'review_shift', 'Review cashier shift variances')
ON CONFLICT (name) DO NOTHING;

INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id FROM roles r CROSS JOIN permissions p
WHERE (r.name IN ('admin', 'superadmin') AND p.name IN ('cashier.cash_movement', 'cashier.review_shift'))
   OR (r.name = 'manager' AND p.name = 'cashier.review_shift')
   OR (r.name = 'cashier' AND p.name = 'cashier.cash_movement')
ON CONFLICT DO NOTHING;
