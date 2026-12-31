-- +goose Up
ALTER TABLE orders DROP CONSTRAINT orders_status_check;
ALTER TABLE orders ADD CONSTRAINT orders_status_check
    CHECK (status IN ('PENDING_PAYMENT', 'PAID', 'PAYMENT_FAILED', 'CANCELLED', 'PARTIALLY_REFUNDED', 'REFUNDED'));
ALTER TABLE orders ADD COLUMN refunded_amount bigint NOT NULL DEFAULT 0
    CHECK (refunded_amount BETWEEN 0 AND amount); -- вернуть больше, чем стоил заказ, нельзя

-- +goose Down
ALTER TABLE orders DROP COLUMN refunded_amount;
UPDATE orders SET status = 'PAYMENT_FAILED' WHERE status = 'CANCELLED';
UPDATE orders SET status = 'PAID' WHERE status IN ('PARTIALLY_REFUNDED', 'REFUNDED');
ALTER TABLE orders DROP CONSTRAINT orders_status_check;
ALTER TABLE orders ADD CONSTRAINT orders_status_check CHECK (status IN ('PENDING_PAYMENT', 'PAID', 'PAYMENT_FAILED'));
