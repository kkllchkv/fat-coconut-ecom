-- +goose Up
-- Путь запроса, из-за которого появилась строка (заголовок traceparent). Фоновая работа его продолжает.
ALTER TABLE outbox ADD COLUMN trace text NOT NULL DEFAULT '';
ALTER TABLE payments ADD COLUMN trace text NOT NULL DEFAULT '';
ALTER TABLE refunds ADD COLUMN trace text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE outbox DROP COLUMN trace;
ALTER TABLE payments DROP COLUMN trace;
ALTER TABLE refunds DROP COLUMN trace;
