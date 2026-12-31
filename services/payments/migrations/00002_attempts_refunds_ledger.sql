-- +goose Up
ALTER TABLE payments DROP CONSTRAINT payments_status_check;
ALTER TABLE payments ADD CONSTRAINT payments_status_check
    CHECK (status IN ('CREATED', 'PENDING', 'PROCESSING', 'DECLINED', 'SUCCEEDED', 'FAILED', 'CANCELLED'));
ALTER TABLE payments
    ADD COLUMN refunded_amount bigint NOT NULL DEFAULT 0 CHECK (refunded_amount >= 0),
    ADD COLUMN paid_attempt_id uuid,        -- попытка, которой оплачен заказ
    ADD COLUMN review_reason   text,        -- почему платёж разбирает человек
    ADD COLUMN review_since    timestamptz;
ALTER TABLE payments ALTER COLUMN next_check_at DROP NOT NULL; -- NULL: фоновому процессу здесь делать нечего

-- Одна попытка это одна сессия в шлюзе.
CREATE TABLE payment_attempts (
    id              uuid PRIMARY KEY,
    payment_id      uuid        NOT NULL REFERENCES payments (id) ON DELETE CASCADE,
    number          integer     NOT NULL CHECK (number > 0),
    status          text        NOT NULL
                    CHECK (status IN ('CREATED', 'PENDING', 'PROCESSING', 'REVIEW', 'SUCCEEDED', 'FAILED', 'EXPIRED')),
    session_id      text,
    checkout_url    text,
    captured_amount bigint, -- сколько шлюз списал на самом деле
    failure_reason  text,
    created_at      timestamptz NOT NULL,
    updated_at      timestamptz NOT NULL,
    UNIQUE (payment_id, number)
);

-- Две открытые попытки сразу невозможны, даже если в коде ошибка.
CREATE UNIQUE INDEX payment_attempts_one_open_idx ON payment_attempts (payment_id)
    WHERE status IN ('CREATED', 'PENDING', 'PROCESSING');
CREATE INDEX payment_attempts_updated_idx ON payment_attempts (updated_at);

CREATE TABLE refunds (
    id                uuid PRIMARY KEY, -- он же ключ идемпотентности в шлюзе
    payment_id        uuid        NOT NULL REFERENCES payments (id) ON DELETE CASCADE,
    attempt_id        uuid        NOT NULL REFERENCES payment_attempts (id),
    amount            bigint      NOT NULL CHECK (amount > 0),
    kind              text        NOT NULL CHECK (kind IN ('requested', 'order_cancelled', 'extra_payment', 'amount_mismatch')),
    account           text        NOT NULL CHECK (account IN ('sales', 'suspense')), -- откуда возвращаем
    status            text        NOT NULL CHECK (status IN ('PENDING', 'SUCCEEDED', 'FAILED')),
    idempotency_key   uuid,       -- ключ администратора, у автоматических возвратов его нет
    gateway_refund_id text,
    review_reason     text,
    review_since      timestamptz,
    next_check_at     timestamptz,
    created_at        timestamptz NOT NULL,
    updated_at        timestamptz NOT NULL,
    UNIQUE (payment_id, idempotency_key)
);

CREATE INDEX refunds_due_idx ON refunds (next_check_at) WHERE next_check_at IS NOT NULL;
CREATE INDEX refunds_updated_idx ON refunds (updated_at);

-- Журнал проводок. У одной операции несколько строк, вместе они дают ноль.
CREATE TABLE ledger_entries (
    id           bigint PRIMARY KEY GENERATED ALWAYS AS IDENTITY,
    operation_id uuid        NOT NULL,
    payment_id   uuid        NOT NULL,
    kind         text        NOT NULL CHECK (kind IN ('capture', 'refund', 'accept')),
    account      text        NOT NULL CHECK (account IN ('gateway', 'sales', 'suspense')),
    amount       bigint      NOT NULL CHECK (amount <> 0),
    created_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (operation_id, kind, account) -- одну операцию нельзя провести дважды
);

CREATE INDEX ledger_entries_payment_idx ON ledger_entries (payment_id);

CREATE TABLE reconciliations (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    period_from   timestamptz NOT NULL,
    period_to     timestamptz NOT NULL,
    checked       integer     NOT NULL,
    discrepancies jsonb       NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now()
);

-- Прежние платежи получают по одной попытке. Её id равен id платежа: под этим номером платёж знает шлюз.
INSERT INTO payment_attempts (id, payment_id, number, status, session_id, checkout_url, captured_amount, failure_reason, created_at, updated_at)
SELECT id, id, 1,
       CASE WHEN status = 'FAILED' AND failure_reason IN ('expired', 'gateway_unavailable') THEN 'EXPIRED' ELSE status END,
       session_id, checkout_url,
       CASE WHEN status = 'SUCCEEDED' THEN amount END,
       CASE WHEN failure_reason NOT IN ('expired', 'gateway_unavailable') THEN failure_reason END,
       created_at, updated_at
FROM payments;

UPDATE payments SET paid_attempt_id = id WHERE status = 'SUCCEEDED';
UPDATE payments SET next_check_at = NULL WHERE status IN ('SUCCEEDED', 'FAILED');

INSERT INTO ledger_entries (operation_id, payment_id, kind, account, amount, created_at)
SELECT p.id, p.id, 'capture', side.account, side.sign * p.amount, p.updated_at
FROM payments p CROSS JOIN (VALUES ('gateway', 1), ('sales', -1)) AS side (account, sign)
WHERE p.status = 'SUCCEEDED' AND p.amount > 0;

DROP INDEX payments_due_idx;
CREATE INDEX payments_due_idx ON payments (next_check_at) WHERE next_check_at IS NOT NULL;
ALTER TABLE payments DROP COLUMN session_id, DROP COLUMN checkout_url; -- переехали в попытки

-- +goose StatementBegin
CREATE FUNCTION ledger_is_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'проводки нельзя менять и удалять';
END $$;
-- +goose StatementEnd
CREATE TRIGGER ledger_append_only BEFORE UPDATE OR DELETE OR TRUNCATE ON ledger_entries
    FOR EACH STATEMENT EXECUTE FUNCTION ledger_is_append_only();

-- +goose StatementBegin
CREATE FUNCTION ledger_is_balanced() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF (SELECT sum(amount) FROM ledger_entries WHERE operation_id = NEW.operation_id AND kind = NEW.kind) <> 0 THEN
        RAISE EXCEPTION 'сумма проводок операции % не равна нулю', NEW.operation_id;
    END IF;
    RETURN NULL;
END $$;
-- +goose StatementEnd
-- Проверка отложена до конца транзакции: строки операции добавляются по одной.
CREATE CONSTRAINT TRIGGER ledger_balanced AFTER INSERT ON ledger_entries
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION ledger_is_balanced();

-- +goose Down
DROP TABLE reconciliations, ledger_entries, refunds;
DROP FUNCTION ledger_is_append_only, ledger_is_balanced;
ALTER TABLE payments ADD COLUMN session_id text, ADD COLUMN checkout_url text;
UPDATE payments p SET session_id = a.session_id, checkout_url = a.checkout_url
FROM payment_attempts a WHERE a.payment_id = p.id AND a.id = COALESCE(p.paid_attempt_id, p.id);
UPDATE payments SET status = 'FAILED', failure_reason = 'expired' WHERE status IN ('DECLINED', 'CANCELLED');
UPDATE payments SET status = 'PENDING' WHERE status = 'PROCESSING';
UPDATE payments SET next_check_at = now() WHERE next_check_at IS NULL;
DROP TABLE payment_attempts;
ALTER TABLE payments DROP CONSTRAINT payments_status_check;
ALTER TABLE payments ADD CONSTRAINT payments_status_check CHECK (status IN ('CREATED', 'PENDING', 'SUCCEEDED', 'FAILED'));
ALTER TABLE payments ALTER COLUMN next_check_at SET NOT NULL;
ALTER TABLE payments DROP COLUMN refunded_amount, DROP COLUMN paid_attempt_id, DROP COLUMN review_reason, DROP COLUMN review_since;
DROP INDEX payments_due_idx;
CREATE INDEX payments_due_idx ON payments (next_check_at) WHERE status IN ('CREATED', 'PENDING');
