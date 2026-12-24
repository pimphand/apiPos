DROP TABLE IF EXISTS expenses;

UPDATE journal_entries SET entry_type = 'MANUAL' WHERE entry_type = 'EXPENSE';

ALTER TABLE journal_entries
    DROP CONSTRAINT IF EXISTS journal_entries_entry_type_check;

ALTER TABLE journal_entries
    ADD CONSTRAINT journal_entries_entry_type_check
    CHECK (entry_type IN ('OPENING','SALE','PAYMENT','PURCHASE','ADJUSTMENT','REVERSAL','MANUAL','CLOSING'));
