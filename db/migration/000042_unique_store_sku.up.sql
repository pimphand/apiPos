DO $$
DECLARE
    duplicates text;
BEGIN
    SELECT string_agg(format('%s (%s rows)', sku, row_count), ', ' ORDER BY sku)
      INTO duplicates
      FROM (
        SELECT min(sku) AS sku, count(*) AS row_count
          FROM product_skus
         WHERE btrim(sku) <> ''
         GROUP BY store_id, lower(btrim(sku))
        HAVING count(*) > 1
      ) conflicts;

    IF duplicates IS NOT NULL THEN
        RAISE EXCEPTION 'Cannot enforce store-wide SKU uniqueness; resolve existing duplicate SKUs first: %', duplicates;
    END IF;
END $$;

CREATE UNIQUE INDEX uq_product_skus_store_sku_normalized
    ON product_skus (store_id, lower(btrim(sku)))
    WHERE btrim(sku) <> '';
