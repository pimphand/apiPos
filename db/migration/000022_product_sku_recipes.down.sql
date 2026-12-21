ALTER TABLE inventory_transactions DROP COLUMN product_sku_id;
DROP TABLE product_sku_recipe_items;
ALTER TABLE product_skus DROP CONSTRAINT chk_product_skus_stock_tracking_mode;
ALTER TABLE product_skus DROP COLUMN stock_tracking_mode;
