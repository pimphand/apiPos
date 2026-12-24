-- Supplier purchasing subledger. All tenant references use store-aware FKs.
CREATE UNIQUE INDEX uq_users_store_id_id ON users(store_id, id);
CREATE UNIQUE INDEX uq_product_skus_store_id_id ON product_skus(store_id, id);

CREATE TABLE suppliers (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id UUID NOT NULL REFERENCES stores(id) ON DELETE CASCADE,
    code VARCHAR(50) NOT NULL,
    name VARCHAR(150) NOT NULL,
    email VARCHAR(150),
    phone VARCHAR(50),
    address TEXT,
    tax_number VARCHAR(100),
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(store_id, id),
    UNIQUE(store_id, code)
);
CREATE INDEX idx_suppliers_store_id ON suppliers(store_id);
CREATE INDEX idx_suppliers_store_name ON suppliers(store_id, name);

CREATE TABLE supplier_prices (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id UUID NOT NULL REFERENCES stores(id) ON DELETE CASCADE,
    supplier_id UUID NOT NULL,
    product_sku_id UUID NOT NULL,
    supplier_item_code VARCHAR(100),
    purchase_unit VARCHAR(50) NOT NULL,
    stock_units_per_purchase_unit INTEGER NOT NULL CHECK (stock_units_per_purchase_unit > 0),
    unit_price NUMERIC(15,2) NOT NULL CHECK (unit_price >= 0),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(store_id, id),
    UNIQUE(store_id, supplier_id, product_sku_id),
    FOREIGN KEY(store_id, supplier_id) REFERENCES suppliers(store_id, id),
    FOREIGN KEY(store_id, product_sku_id) REFERENCES product_skus(store_id, id)
);
CREATE INDEX idx_supplier_prices_store_id ON supplier_prices(store_id);
CREATE UNIQUE INDEX uq_supplier_prices_item_code ON supplier_prices(store_id, supplier_id, supplier_item_code) WHERE supplier_item_code IS NOT NULL AND supplier_item_code <> '';

CREATE TABLE purchase_requests (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id UUID NOT NULL REFERENCES stores(id) ON DELETE CASCADE,
    request_number VARCHAR(40) NOT NULL,
    supplier_id UUID,
    requested_by UUID NOT NULL,
    status VARCHAR(20) NOT NULL DEFAULT 'DRAFT' CHECK (status IN ('DRAFT','SUBMITTED','APPROVED','REJECTED','ORDERED')),
    note TEXT NOT NULL DEFAULT '',
    submitted_at TIMESTAMPTZ,
    approved_by UUID,
    approved_at TIMESTAMPTZ,
    rejection_reason TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(store_id, id),
    UNIQUE(store_id, request_number),
    FOREIGN KEY(store_id, supplier_id) REFERENCES suppliers(store_id, id),
    FOREIGN KEY(store_id, requested_by) REFERENCES users(store_id, id),
    FOREIGN KEY(store_id, approved_by) REFERENCES users(store_id, id)
);
CREATE INDEX idx_purchase_requests_store_id ON purchase_requests(store_id);
CREATE INDEX idx_purchase_requests_store_status ON purchase_requests(store_id, status, created_at DESC);

CREATE TABLE purchase_request_items (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id UUID NOT NULL REFERENCES stores(id) ON DELETE CASCADE,
    purchase_request_id UUID NOT NULL,
    product_sku_id UUID NOT NULL,
    requested_stock_qty INTEGER NOT NULL CHECK (requested_stock_qty > 0),
    note TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(store_id, id),
    UNIQUE(store_id, purchase_request_id, product_sku_id),
    FOREIGN KEY(store_id, purchase_request_id) REFERENCES purchase_requests(store_id, id) ON DELETE CASCADE,
    FOREIGN KEY(store_id, product_sku_id) REFERENCES product_skus(store_id, id)
);
CREATE INDEX idx_purchase_request_items_store_id ON purchase_request_items(store_id);

CREATE TABLE purchase_orders (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id UUID NOT NULL REFERENCES stores(id) ON DELETE CASCADE,
    purchase_request_id UUID NOT NULL,
    supplier_id UUID NOT NULL,
    po_number VARCHAR(40) NOT NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'ORDERED' CHECK (status IN ('ORDERED','PARTIALLY_RECEIVED','RECEIVED','CANCELLED')),
    ordered_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    note TEXT NOT NULL DEFAULT '',
    created_by UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(store_id, id),
    UNIQUE(store_id, purchase_request_id),
    UNIQUE(store_id, po_number),
    FOREIGN KEY(store_id, purchase_request_id) REFERENCES purchase_requests(store_id, id),
    FOREIGN KEY(store_id, supplier_id) REFERENCES suppliers(store_id, id),
    FOREIGN KEY(store_id, created_by) REFERENCES users(store_id, id)
);
CREATE INDEX idx_purchase_orders_store_id ON purchase_orders(store_id);
CREATE INDEX idx_purchase_orders_store_status ON purchase_orders(store_id, status, ordered_at DESC);

CREATE TABLE purchase_order_items (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id UUID NOT NULL REFERENCES stores(id) ON DELETE CASCADE,
    purchase_order_id UUID NOT NULL,
    product_sku_id UUID NOT NULL,
    order_qty INTEGER NOT NULL CHECK (order_qty > 0),
    purchase_unit VARCHAR(50) NOT NULL,
    stock_units_per_purchase_unit INTEGER NOT NULL CHECK (stock_units_per_purchase_unit > 0),
    unit_price NUMERIC(15,2) NOT NULL CHECK (unit_price >= 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(store_id, id),
    UNIQUE(store_id, purchase_order_id, product_sku_id),
    FOREIGN KEY(store_id, purchase_order_id) REFERENCES purchase_orders(store_id, id) ON DELETE CASCADE,
    FOREIGN KEY(store_id, product_sku_id) REFERENCES product_skus(store_id, id)
);
CREATE INDEX idx_purchase_order_items_store_id ON purchase_order_items(store_id);

CREATE TABLE goods_receipts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id UUID NOT NULL REFERENCES stores(id) ON DELETE CASCADE,
    purchase_order_id UUID NOT NULL,
    receipt_number VARCHAR(40) NOT NULL,
    status VARCHAR(12) NOT NULL DEFAULT 'DRAFT' CHECK (status IN ('DRAFT','POSTED','CANCELLED')),
    received_by UUID NOT NULL,
    received_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    note TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(store_id, id),
    UNIQUE(store_id, receipt_number),
    FOREIGN KEY(store_id, purchase_order_id) REFERENCES purchase_orders(store_id, id),
    FOREIGN KEY(store_id, received_by) REFERENCES users(store_id, id)
);
CREATE INDEX idx_goods_receipts_store_id ON goods_receipts(store_id);
CREATE INDEX idx_goods_receipts_store_po ON goods_receipts(store_id, purchase_order_id, received_at DESC);

CREATE TABLE goods_receipt_items (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id UUID NOT NULL REFERENCES stores(id) ON DELETE CASCADE,
    goods_receipt_id UUID NOT NULL,
    purchase_order_item_id UUID NOT NULL,
    received_qty INTEGER NOT NULL CHECK (received_qty > 0),
    accepted_qty INTEGER NOT NULL CHECK (accepted_qty >= 0),
    damaged_qty INTEGER NOT NULL CHECK (damaged_qty >= 0),
    batch_number VARCHAR(100) NOT NULL DEFAULT '',
    expiry_date DATE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(store_id, id),
    UNIQUE(store_id, goods_receipt_id, purchase_order_item_id),
    CHECK (accepted_qty + damaged_qty <= received_qty),
    FOREIGN KEY(store_id, goods_receipt_id) REFERENCES goods_receipts(store_id, id) ON DELETE CASCADE,
    FOREIGN KEY(store_id, purchase_order_item_id) REFERENCES purchase_order_items(store_id, id)
);
CREATE INDEX idx_goods_receipt_items_store_id ON goods_receipt_items(store_id);

CREATE TABLE supplier_invoices (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id UUID NOT NULL REFERENCES stores(id) ON DELETE CASCADE,
    supplier_id UUID NOT NULL,
    invoice_number VARCHAR(100) NOT NULL,
    invoice_date DATE NOT NULL,
    due_date DATE,
    subtotal NUMERIC(15,2) NOT NULL CHECK (subtotal >= 0),
    tax_amount NUMERIC(15,2) NOT NULL DEFAULT 0 CHECK (tax_amount >= 0),
    total_amount NUMERIC(15,2) NOT NULL CHECK (total_amount >= 0),
    status VARCHAR(10) NOT NULL DEFAULT 'DRAFT' CHECK (status IN ('DRAFT','POSTED','VOID')),
    posted_by UUID,
    posted_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(store_id, id),
    UNIQUE(store_id, supplier_id, invoice_number),
    FOREIGN KEY(store_id, supplier_id) REFERENCES suppliers(store_id, id),
    FOREIGN KEY(store_id, posted_by) REFERENCES users(store_id, id),
    CHECK (total_amount = subtotal + tax_amount)
);
CREATE INDEX idx_supplier_invoices_store_id ON supplier_invoices(store_id);
CREATE INDEX idx_supplier_invoices_store_due ON supplier_invoices(store_id, due_date) WHERE status = 'POSTED';

CREATE TABLE supplier_invoice_items (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id UUID NOT NULL REFERENCES stores(id) ON DELETE CASCADE,
    supplier_invoice_id UUID NOT NULL,
    goods_receipt_item_id UUID NOT NULL,
    invoice_qty INTEGER NOT NULL CHECK (invoice_qty > 0),
    unit_price NUMERIC(15,2) NOT NULL CHECK (unit_price >= 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(store_id, id),
    UNIQUE(store_id, supplier_invoice_id, goods_receipt_item_id),
    FOREIGN KEY(store_id, supplier_invoice_id) REFERENCES supplier_invoices(store_id, id) ON DELETE CASCADE,
    FOREIGN KEY(store_id, goods_receipt_item_id) REFERENCES goods_receipt_items(store_id, id)
);
CREATE INDEX idx_supplier_invoice_items_store_id ON supplier_invoice_items(store_id);

CREATE TABLE supplier_payments (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id UUID NOT NULL REFERENCES stores(id) ON DELETE CASCADE,
    supplier_id UUID NOT NULL,
    payment_method VARCHAR(30) NOT NULL CHECK (payment_method IN ('CASH','BANK_TRANSFER','CARD','EWALLET','OTHER')),
    amount NUMERIC(15,2) NOT NULL CHECK (amount > 0),
    reference VARCHAR(150) NOT NULL DEFAULT '',
    paid_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID NOT NULL,
    note TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(store_id, id),
    FOREIGN KEY(store_id, supplier_id) REFERENCES suppliers(store_id, id),
    FOREIGN KEY(store_id, created_by) REFERENCES users(store_id, id)
);
CREATE INDEX idx_supplier_payments_store_id ON supplier_payments(store_id);
CREATE INDEX idx_supplier_payments_store_supplier_date ON supplier_payments(store_id, supplier_id, paid_at DESC);

CREATE TABLE supplier_payment_allocations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id UUID NOT NULL REFERENCES stores(id) ON DELETE CASCADE,
    supplier_payment_id UUID NOT NULL,
    supplier_invoice_id UUID NOT NULL,
    amount NUMERIC(15,2) NOT NULL CHECK (amount > 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(store_id, id),
    UNIQUE(store_id, supplier_payment_id, supplier_invoice_id),
    FOREIGN KEY(store_id, supplier_payment_id) REFERENCES supplier_payments(store_id, id) ON DELETE CASCADE,
    FOREIGN KEY(store_id, supplier_invoice_id) REFERENCES supplier_invoices(store_id, id)
);
CREATE INDEX idx_supplier_payment_allocations_store_id ON supplier_payment_allocations(store_id);
CREATE INDEX idx_supplier_payment_allocations_invoice ON supplier_payment_allocations(store_id, supplier_invoice_id);

-- Default purchasing permissions are available to store admins and managers.
INSERT INTO permissions(name, resource, action, description) VALUES
    ('suppliers.read', 'suppliers', 'read', 'View suppliers and supplier prices'),
    ('suppliers.create', 'suppliers', 'create', 'Create suppliers and supplier prices'),
    ('suppliers.update', 'suppliers', 'update', 'Update suppliers and supplier prices'),
    ('purchasing.read', 'purchasing', 'read', 'View purchasing records and reports'),
    ('purchasing.request', 'purchasing', 'request', 'Create and submit purchase requests'),
    ('purchasing.approve', 'purchasing', 'approve', 'Approve or reject purchase requests'),
    ('purchasing.order', 'purchasing', 'order', 'Create and cancel purchase orders'),
    ('purchasing.receive', 'purchasing', 'receive', 'Receive purchase orders'),
    ('purchasing.invoice', 'purchasing', 'invoice', 'Record and post supplier invoices'),
    ('purchasing.pay', 'purchasing', 'pay', 'Record and allocate supplier payments')
ON CONFLICT (name) DO NOTHING;

INSERT INTO role_permissions(role_id, permission_id)
SELECT r.id, p.id FROM roles r CROSS JOIN permissions p
WHERE r.name IN ('superadmin','admin','manager')
  AND p.name IN ('suppliers.read','suppliers.create','suppliers.update','purchasing.read','purchasing.request','purchasing.approve','purchasing.order','purchasing.receive','purchasing.invoice','purchasing.pay')
ON CONFLICT (role_id, permission_id) DO NOTHING;

-- GRNI and supplier advances keep receipt, invoice, and payment journals separate.
INSERT INTO chart_of_accounts(store_id, code, name, account_type, normal_balance, is_cash_equiv, is_active)
SELECT s.id, '2115', 'Goods Received Not Invoiced', 'LIABILITY', 'CREDIT', false, true FROM stores s
ON CONFLICT (store_id, code) DO NOTHING;
INSERT INTO chart_of_accounts(store_id, code, name, account_type, normal_balance, is_cash_equiv, is_active)
SELECT s.id, '1140', 'Supplier Advances', 'ASSET', 'DEBIT', false, true FROM stores s
ON CONFLICT (store_id, code) DO NOTHING;
