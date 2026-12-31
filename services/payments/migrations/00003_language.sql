-- +goose Up
-- На этом языке шлюз покажет страницу оплаты.
ALTER TABLE payments ADD COLUMN language text NOT NULL DEFAULT 'en' CHECK (language IN ('en', 'vi'));

-- +goose Down
ALTER TABLE payments DROP COLUMN language;
