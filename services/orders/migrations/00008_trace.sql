-- +goose Up
-- Путь запроса, из-за которого появилась строка (заголовок traceparent). Фоновая работа его продолжает.
ALTER TABLE outbox ADD COLUMN trace text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE outbox DROP COLUMN trace;
