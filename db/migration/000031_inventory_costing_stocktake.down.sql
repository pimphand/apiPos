DROP TABLE inventory_stocktake_items;
DROP TABLE inventory_stocktakes;
DROP INDEX uq_products_store_id_id;
ALTER TABLE sale_items DROP COLUMN unit_cost;
ALTER TABLE product_skus
    ALTER COLUMN cost_price TYPE NUMERIC(15,2)
    USING cost_price::numeric(15,2);
