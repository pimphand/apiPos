ALTER TABLE product_skus
    ADD COLUMN stock_tracking_mode VARCHAR(20) NOT NULL DEFAULT 'DIRECT';

ALTER TABLE product_skus
    ADD CONSTRAINT chk_product_skus_stock_tracking_mode
    CHECK (stock_tracking_mode IN ('DIRECT', 'RECIPE'));

CREATE TABLE product_sku_recipe_items (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id UUID NOT NULL REFERENCES stores(id) ON DELETE CASCADE,
    output_sku_id UUID NOT NULL REFERENCES product_skus(id) ON DELETE CASCADE,
    ingredient_sku_id UUID NOT NULL REFERENCES product_skus(id) ON DELETE RESTRICT,
    quantity INTEGER NOT NULL CHECK (quantity > 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_recipe_output_ingredient UNIQUE (output_sku_id, ingredient_sku_id),
    CONSTRAINT chk_recipe_not_self CHECK (output_sku_id <> ingredient_sku_id)
);

CREATE INDEX idx_product_sku_recipe_items_store_id ON product_sku_recipe_items(store_id);
CREATE INDEX idx_product_sku_recipe_items_ingredient ON product_sku_recipe_items(ingredient_sku_id);


ALTER TABLE inventory_transactions
    ADD COLUMN product_sku_id UUID REFERENCES product_skus(id) ON DELETE SET NULL;

CREATE INDEX idx_inventory_transactions_product_sku_id ON inventory_transactions(product_sku_id);
