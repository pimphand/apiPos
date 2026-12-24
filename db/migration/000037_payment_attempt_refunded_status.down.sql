UPDATE payment_attempts SET status = 'FAILED' WHERE status = 'REFUNDED';

ALTER TABLE payment_attempts
    DROP CONSTRAINT payment_attempts_status_check;

ALTER TABLE payment_attempts
    ADD CONSTRAINT payment_attempts_status_check
    CHECK (status IN ('CREATING', 'PENDING', 'PAID', 'FAILED', 'EXPIRED', 'CANCELLED'));
