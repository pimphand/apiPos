DROP INDEX IF EXISTS idx_product_skus_store_ingredient;

ALTER TABLE product_skus
    DROP COLUMN IF EXISTS is_ingredient;
