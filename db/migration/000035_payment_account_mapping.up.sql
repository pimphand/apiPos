ALTER TABLE store_payment_methods
    ADD COLUMN account_id UUID REFERENCES chart_of_accounts(id);

UPDATE store_payment_methods spm
SET account_id = coa.id
FROM chart_of_accounts coa
WHERE coa.store_id = spm.store_id
  AND coa.code = CASE WHEN spm.code = 'CASH' THEN '1100' ELSE '1110' END;
