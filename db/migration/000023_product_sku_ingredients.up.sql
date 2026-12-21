ALTER TABLE product_skus
    ADD COLUMN is_ingredient BOOLEAN NOT NULL DEFAULT FALSE;

UPDATE product_skus
SET is_ingredient = TRUE
WHERE id IN (SELECT ingredient_sku_id FROM product_sku_recipe_items);

CREATE INDEX idx_product_skus_store_ingredient
    ON product_skus(store_id, is_ingredient)
    WHERE is_ingredient = TRUE;
