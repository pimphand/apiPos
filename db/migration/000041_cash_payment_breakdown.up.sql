ALTER TABLE payments
    ADD COLUMN cash_received NUMERIC(15,2) NOT NULL DEFAULT 0,
    ADD COLUMN change_amount NUMERIC(15,2) NOT NULL DEFAULT 0;

WITH prior AS (
    SELECT p.id, p.amount AS received, s.grand_total,
        COALESCE(SUM(p.amount) OVER (
            PARTITION BY p.sale_id ORDER BY p.paid_at, p.id
            ROWS BETWEEN UNBOUNDED PRECEDING AND 1 PRECEDING
        ), 0) AS already_paid
    FROM payments p
    JOIN sales s ON s.id = p.sale_id AND s.store_id = p.store_id
)
UPDATE payments p
SET cash_received = prior.received,
    amount = LEAST(prior.received, GREATEST(prior.grand_total - prior.already_paid, 0)),
    change_amount = GREATEST(prior.received - GREATEST(prior.grand_total - prior.already_paid, 0), 0)
FROM prior
WHERE p.id = prior.id AND p.payment_method = 'CASH';
