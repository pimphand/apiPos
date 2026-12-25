UPDATE payments
SET amount = cash_received
WHERE payment_method = 'CASH';

ALTER TABLE payments
    DROP COLUMN change_amount,
    DROP COLUMN cash_received;
