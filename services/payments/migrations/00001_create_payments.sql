-- +goose Up
CREATE TABLE payments (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id       uuid        NOT NULL UNIQUE, -- один платёж на заказ
    user_id        uuid        NOT NULL,
    status         text        NOT NULL DEFAULT 'CREATED'
                   CHECK (status IN ('CREATED', 'PENDING', 'SUCCEEDED', 'FAILED')),
    amount         bigint      NOT NULL CHECK (amount >= 0), -- в копейках
    currency       text        NOT NULL,
    session_id     text,
    checkout_url   text,
    failure_reason text,
    expires_at     timestamptz NOT NULL,
    next_check_at  timestamptz NOT NULL DEFAULT now(), -- когда платежом снова займётся фоновый процесс
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX payments_due_idx ON payments (next_check_at) WHERE status IN ('CREATED', 'PENDING');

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

-- Уже обработанные события: по этой таблице отсекаются дубли.
CREATE TABLE processed_events (
    event_id     uuid PRIMARY KEY,
    processed_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE processed_events, outbox, payments;
