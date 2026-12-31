-- +goose Up
ALTER TABLE users ADD COLUMN language text NOT NULL DEFAULT 'en' CHECK (language IN ('en', 'vi'));

-- События ждут здесь отправки в Kafka (transactional outbox).
CREATE TABLE outbox (
    id         bigint PRIMARY KEY GENERATED ALWAYS AS IDENTITY,
    topic      text        NOT NULL,
    key        text        NOT NULL,
    payload    jsonb       NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    sent_at    timestamptz
);
CREATE INDEX outbox_unsent_idx ON outbox (id) WHERE sent_at IS NULL;

-- Рассказываем о тех, кто зарегистрировался до появления событий.
INSERT INTO outbox (topic, key, payload)
SELECT 'users.events', id::text, jsonb_build_object(
    'event_id', gen_random_uuid(), 'event_type', 'user.changed', 'version', 1,
    'occurred_at', to_char(now() AT TIME ZONE 'utc', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
    'data', jsonb_build_object('user_id', id, 'email', email, 'language', language))
FROM users ORDER BY created_at;

-- +goose Down
DROP TABLE outbox;
ALTER TABLE users DROP COLUMN language;
