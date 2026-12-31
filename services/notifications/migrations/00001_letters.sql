-- +goose Up
-- Кому писать. Собирается из событий user.changed.
CREATE TABLE recipients (
    user_id  uuid PRIMARY KEY,
    email    text NOT NULL,
    language text NOT NULL
);

CREATE TABLE letters (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    event_id        uuid        NOT NULL UNIQUE, -- одно событие, одно письмо
    user_id         uuid        NOT NULL,
    kind            text        NOT NULL CHECK (kind IN ('password_reset', 'payment_succeeded', 'payment_refunded')),
    data            jsonb       NOT NULL,
    email           text, -- адрес, на который письмо ушло
    status          text        NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING', 'SENT', 'FAILED', 'EXPIRED')),
    attempts        integer     NOT NULL DEFAULT 0,
    last_error      text,
    next_attempt_at timestamptz DEFAULT now(),
    created_at      timestamptz NOT NULL DEFAULT now(),
    sent_at         timestamptz
);
CREATE INDEX letters_due_idx ON letters (next_attempt_at) WHERE status = 'PENDING';
CREATE INDEX letters_user_idx ON letters (user_id, created_at DESC);

-- Уже обработанные события: по этой таблице отсекаются дубли.
CREATE TABLE processed_events (
    event_id     uuid PRIMARY KEY,
    processed_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE processed_events, letters, recipients;
