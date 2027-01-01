-- +goose Up
-- Путь запроса, из-за которого появилась строка (заголовок traceparent). Фоновая работа его продолжает.
ALTER TABLE letters ADD COLUMN trace text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE letters DROP COLUMN trace;
