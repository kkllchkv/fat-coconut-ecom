-- +goose Up
ALTER TABLE letters DROP CONSTRAINT letters_kind_check;
ALTER TABLE letters ADD CONSTRAINT letters_kind_check CHECK (kind IN (
    'password_reset', 'payment_succeeded', 'payment_refunded', 'delivery_started', 'delivery_completed', 'delivery_failed'));

-- +goose Down
DELETE FROM letters WHERE kind LIKE 'delivery_%';
ALTER TABLE letters DROP CONSTRAINT letters_kind_check;
ALTER TABLE letters ADD CONSTRAINT letters_kind_check CHECK (kind IN ('password_reset', 'payment_succeeded', 'payment_refunded'));
