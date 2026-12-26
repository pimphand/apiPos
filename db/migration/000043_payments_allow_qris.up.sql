ALTER TABLE payments
    DROP CONSTRAINT payments_payment_method_check,
    ADD CONSTRAINT payments_payment_method_check
        CHECK (payment_method IN ('CASH', 'CARD', 'BANK_TRANSFER', 'EWALLET', 'QRIS', 'OTHER'));
