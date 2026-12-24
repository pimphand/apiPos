ALTER TABLE product_skus
    ALTER COLUMN cost_price TYPE NUMERIC(15,6)
    USING cost_price::numeric(15,6);

ALTER TABLE sale_items
    ADD COLUMN unit_cost NUMERIC(15,6);

CREATE UNIQUE INDEX uq_products_store_id_id ON products(store_id, id);

CREATE TABLE inventory_stocktakes (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id UUID NOT NULL REFERENCES stores(id) ON DELETE CASCADE,
    counted_by UUID NOT NULL,
    note TEXT NOT NULL DEFAULT '',
    counted_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(store_id, id),
    FOREIGN KEY(store_id, counted_by) REFERENCES users(store_id, id)
);
CREATE INDEX idx_inventory_stocktakes_store_date
    ON inventory_stocktakes(store_id, counted_at DESC);

CREATE TABLE inventory_stocktake_items (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id UUID NOT NULL REFERENCES stores(id) ON DELETE CASCADE,
    stocktake_id UUID NOT NULL,
    product_id UUID NOT NULL,
    product_sku_id UUID NOT NULL,
    expected_stock INTEGER NOT NULL CHECK (expected_stock >= 0),
    counted_stock INTEGER NOT NULL CHECK (counted_stock >= 0),
    variance INTEGER NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(store_id, id),
    UNIQUE(store_id, stocktake_id, product_sku_id),
    FOREIGN KEY(store_id, stocktake_id) REFERENCES inventory_stocktakes(store_id, id) ON DELETE CASCADE,
    FOREIGN KEY(store_id, product_id) REFERENCES products(store_id, id),
    FOREIGN KEY(store_id, product_sku_id) REFERENCES product_skus(store_id, id)
);
CREATE INDEX idx_inventory_stocktake_items_store_id ON inventory_stocktake_items(store_id);
CREATE INDEX idx_inventory_stocktake_items_session ON inventory_stocktake_items(store_id, stocktake_id);

