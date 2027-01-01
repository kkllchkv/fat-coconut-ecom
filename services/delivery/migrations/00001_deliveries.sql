-- +goose Up
CREATE TABLE deliveries (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id        uuid        NOT NULL UNIQUE, -- одна доставка на заказ
    user_id         uuid        NOT NULL,
    status          text        NOT NULL DEFAULT 'AWAITING_SLOT'
                    CHECK (status IN ('AWAITING_SLOT', 'SCHEDULED', 'ASSIGNED', 'ON_THE_WAY', 'DELIVERED', 'CANCELLED')),
    slot_starts_at  timestamptz,
    x               integer CHECK (x BETWEEN 0 AND 1000),
    y               integer CHECK (y BETWEEN 0 AND 1000),
    address         text        NOT NULL DEFAULT '',
    comment         text        NOT NULL DEFAULT '',
    courier_id      uuid,
    courier_x       integer,
    courier_y       integer,
    located_at      timestamptz, -- когда курьер был в этой точке
    failed_attempts integer     NOT NULL DEFAULT 0,
    failure_reason  text, -- почему не получилось в последний раз
    delivered_at    timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    -- У запланированной доставки всегда есть время и место, а у взятой есть курьер.
    CHECK (status IN ('AWAITING_SLOT', 'CANCELLED') OR (slot_starts_at IS NOT NULL AND x IS NOT NULL AND y IS NOT NULL)),
    CHECK (status NOT IN ('ASSIGNED', 'ON_THE_WAY', 'DELIVERED') OR courier_id IS NOT NULL)
);
CREATE INDEX deliveries_available_idx ON deliveries (slot_starts_at) WHERE status = 'SCHEDULED';
CREATE INDEX deliveries_courier_idx ON deliveries (courier_id) WHERE status IN ('ASSIGNED', 'ON_THE_WAY');
CREATE INDEX deliveries_created_idx ON deliveries (created_at DESC);

-- Сколько мест занято в слоте. Строка появляется с первым занятым местом.
CREATE TABLE slots (
    starts_at timestamptz PRIMARY KEY,
    booked    integer NOT NULL CHECK (booked >= 0)
);

-- События ждут здесь отправки в Kafka (transactional outbox).
CREATE TABLE outbox (
    id         bigint PRIMARY KEY GENERATED ALWAYS AS IDENTITY,
    topic      text        NOT NULL,
    key        text        NOT NULL,
    payload    jsonb       NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    sent_at    timestamptz,
    trace      text        NOT NULL DEFAULT '' -- путь запроса, из-за которого появилось событие (заголовок traceparent)
);
CREATE INDEX outbox_unsent_idx ON outbox (id) WHERE sent_at IS NULL;

-- Уже обработанные события: по этой таблице отсекаются дубли.
CREATE TABLE processed_events (
    event_id     uuid PRIMARY KEY,
    processed_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE processed_events, outbox, slots, deliveries;
