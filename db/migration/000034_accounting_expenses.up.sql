ALTER TABLE journal_entries
    DROP CONSTRAINT IF EXISTS journal_entries_entry_type_check;

ALTER TABLE journal_entries
    ADD CONSTRAINT journal_entries_entry_type_check
    CHECK (entry_type IN ('OPENING','SALE','PAYMENT','PURCHASE','ADJUSTMENT','REVERSAL','MANUAL','CLOSING','EXPENSE'));

CREATE TABLE expenses (
    id UUID PRIMARY KEY,
    store_id UUID NOT NULL REFERENCES stores(id) ON DELETE CASCADE,
    expense_account_id UUID NOT NULL REFERENCES chart_of_accounts(id),
    payment_account_id UUID NOT NULL REFERENCES chart_of_accounts(id),
    amount NUMERIC(15,2) NOT NULL CHECK (amount > 0),
    description TEXT NOT NULL,
    vendor VARCHAR(150) NOT NULL DEFAULT '',
    reference VARCHAR(100) NOT NULL DEFAULT '',
    proof_url TEXT NOT NULL DEFAULT '',
    status VARCHAR(10) NOT NULL DEFAULT 'PAID' CHECK (status IN ('PAID','VOID')),
    paid_at TIMESTAMPTZ NOT NULL,
    journal_entry_id UUID NOT NULL UNIQUE REFERENCES journal_entries(id),
    created_by UUID REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_expenses_store_paid ON expenses(store_id, paid_at DESC);
