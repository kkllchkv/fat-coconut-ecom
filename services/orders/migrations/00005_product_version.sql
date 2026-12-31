-- +goose Up
-- Растёт при каждой правке администратором, по ней видно, что товар уже изменил кто-то другой.
ALTER TABLE products ADD COLUMN version integer NOT NULL DEFAULT 1;

-- +goose Down
ALTER TABLE products DROP COLUMN version;
