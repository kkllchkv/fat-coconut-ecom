// Package repository хранит платежи в PostgreSQL. Весь SQL платежей находится здесь.
package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kkllchkv/fat-coconut-ecom/services/payments/internal/events"
	"github.com/kkllchkv/fat-coconut-ecom/services/payments/internal/service"
	"github.com/kkllchkv/fat-coconut-ecom/services/payments/internal/tracing"
)

type Repository struct {
	db *pgxpool.Pool
}

func New(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

// querier есть и у пула соединений, и у транзакции: одна функция работает с обоими.
type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Create сохраняет номер события, платёж и первую попытку вместе. Дубль события второй платёж не создаст.
func (r *Repository) Create(ctx context.Context, p service.NewPayment) (bool, error) {
	created := false
	err := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		fresh, err := remember(ctx, tx, p.EventID)
		if err != nil || !fresh {
			return err
		}
		tag, err := tx.Exec(ctx, `
			WITH payment AS (
				INSERT INTO payments (order_id, user_id, amount, currency, expires_at, language, trace)
				VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT (order_id) DO NOTHING
				RETURNING id, created_at
			)
			INSERT INTO payment_attempts (id, payment_id, number, status, created_at, updated_at)
			SELECT gen_random_uuid(), id, 1, 'CREATED', created_at, created_at FROM payment`,
			p.OrderID, p.UserID, p.Amount, p.Currency, p.ExpiresAt, p.Language, tracing.Carry(ctx))
		created = err == nil && tag.RowsAffected() == 1
		return err
	})
	return created && err == nil, err
}

// remember возвращает false, если событие уже обработано.
func remember(ctx context.Context, tx pgx.Tx, eventID string) (bool, error) {
	tag, err := tx.Exec(ctx, `INSERT INTO processed_events (event_id) VALUES ($1) ON CONFLICT DO NOTHING`, eventID)
	return err == nil && tag.RowsAffected() == 1, err
}

// Как найти платёж по номеру из service.Key.
var lookup = map[string]string{
	"id":         `id = $1`,
	"order_id":   `order_id = $1`,
	"attempt_id": `id = (SELECT payment_id FROM payment_attempts WHERE id = $1)`,
	"refund_id":  `id = (SELECT payment_id FROM refunds WHERE id = $1)`,
}

// Load читает платёж одной транзакцией, чтобы его части не разошлись между собой.
func (r *Repository) Load(ctx context.Context, key service.Key) (c *service.Case, err error) {
	err = pgx.BeginTxFunc(ctx, r.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		c, err = load(ctx, tx, key, "")
		return err
	})
	return c, err
}

func (r *Repository) Change(ctx context.Context, key service.Key, rules func(*service.Case) error) (c *service.Case, err error) {
	err = pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		c, err = change(ctx, tx, key, rules)
		return err
	})
	return c, err
}

func (r *Repository) ChangeOnce(ctx context.Context, eventID string, key service.Key, rules func(*service.Case) error) (bool, error) {
	applied := false
	err := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		fresh, err := remember(ctx, tx, eventID)
		if err != nil || !fresh {
			return err
		}
		_, err = change(ctx, tx, key, rules)
		if errors.Is(err, service.ErrPaymentNotFound) {
			return nil
		}
		applied = err == nil
		return err
	})
	return applied && err == nil, err
}

// change берёт платёж под блокировку. Вебхук, фоновый процесс и администратор
// меняют один платёж по очереди, поэтому правила всегда видят его последнее состояние.
func change(ctx context.Context, tx pgx.Tx, key service.Key, rules func(*service.Case) error) (*service.Case, error) {
	c, err := load(ctx, tx, key, " FOR UPDATE")
	if err != nil {
		return nil, err
	}
	if err := rules(c); err != nil {
		return nil, err
	}
	return c, save(ctx, tx, c)
}

func load(ctx context.Context, tx querier, key service.Key, lock string) (*service.Case, error) {
	c := &service.Case{}
	p := &c.Payment
	err := tx.QueryRow(ctx, `
		SELECT id::text, order_id::text, user_id::text, status, amount, refunded_amount, currency, language, paid_attempt_id::text,
			failure_reason, review_reason, review_since, next_check_at, expires_at, created_at, updated_at
		FROM payments WHERE `+lookup[key.Column]+lock, key.Value).Scan(
		&p.ID, &p.OrderID, &p.UserID, &p.Status, &p.Amount, &p.RefundedAmount, &p.Currency, &p.Language, &p.PaidAttemptID,
		&p.FailureReason, &p.ReviewReason, &p.ReviewSince, &p.NextCheckAt, &p.ExpiresAt, &p.CreatedAt, &p.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, service.ErrPaymentNotFound
	}
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT id::text, number, status, session_id, checkout_url, captured_amount, failure_reason, created_at, updated_at
		FROM payment_attempts WHERE payment_id = $1 ORDER BY number`, p.ID)
	if err != nil {
		return nil, err
	}
	if c.Attempts, err = pgx.CollectRows(rows, pgx.RowToAddrOfStructByPos[service.Attempt]); err != nil {
		return nil, err
	}
	rows, err = tx.Query(ctx, `
		SELECT id::text, attempt_id::text, amount, kind, account, status, idempotency_key::text, gateway_refund_id,
			review_reason, review_since, next_check_at, created_at, updated_at
		FROM refunds WHERE payment_id = $1 ORDER BY created_at, id`, p.ID)
	if err != nil {
		return nil, err
	}
	c.Refunds, err = pgx.CollectRows(rows, pgx.RowToAddrOfStructByPos[service.Refund])
	return c, err
}

func save(ctx context.Context, tx pgx.Tx, c *service.Case) error {
	p := c.Payment
	batch := &pgx.Batch{}
	batch.Queue(`
		UPDATE payments SET status = $2, refunded_amount = $3, paid_attempt_id = $4, failure_reason = $5,
			review_reason = $6, review_since = $7, next_check_at = $8, updated_at = $9
		WHERE id = $1`,
		p.ID, p.Status, p.RefundedAmount, p.PaidAttemptID, p.FailureReason, p.ReviewReason, p.ReviewSince, p.NextCheckAt, p.UpdatedAt)
	for _, a := range c.Attempts {
		batch.Queue(`
			INSERT INTO payment_attempts (id, payment_id, number, status, session_id, checkout_url,
				captured_amount, failure_reason, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
			ON CONFLICT (id) DO UPDATE SET status = excluded.status, session_id = excluded.session_id,
				checkout_url = excluded.checkout_url, captured_amount = excluded.captured_amount,
				failure_reason = excluded.failure_reason, updated_at = excluded.updated_at`,
			a.ID, p.ID, a.Number, a.Status, a.SessionID, a.CheckoutURL, a.Captured, a.FailureReason, a.CreatedAt, a.UpdatedAt)
	}
	for _, r := range c.Refunds {
		batch.Queue(`
			INSERT INTO refunds (id, payment_id, attempt_id, amount, kind, account, status, idempotency_key,
				gateway_refund_id, review_reason, review_since, next_check_at, created_at, updated_at, trace)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
			ON CONFLICT (id) DO UPDATE SET status = excluded.status, gateway_refund_id = excluded.gateway_refund_id,
				review_reason = excluded.review_reason, review_since = excluded.review_since,
				next_check_at = excluded.next_check_at, updated_at = excluded.updated_at`,
			r.ID, p.ID, r.AttemptID, r.Amount, r.Kind, r.Account, r.Status, r.Key,
			r.GatewayID, r.ReviewReason, r.ReviewSince, r.NextCheckAt, r.CreatedAt, r.UpdatedAt, tracing.Carry(ctx))
	}
	for _, e := range c.Ledger {
		batch.Queue(`
			INSERT INTO ledger_entries (operation_id, payment_id, kind, account, amount, created_at)
			VALUES ($1, $2, $3, $4, $5, $6)`, e.OperationID, p.ID, e.Kind, e.Account, e.Amount, e.CreatedAt)
	}
	for _, e := range c.Events {
		payload, err := message(p, e)
		if err != nil {
			return err
		}
		// event_id добавляет база, чтобы он был уникальным и у повторно созданных событий.
		batch.Queue(`
			INSERT INTO outbox (topic, key, payload, trace)
			VALUES ($1, $2, jsonb_build_object('event_id', gen_random_uuid()) || $3::jsonb, $4)`,
			events.PaymentsTopic, p.OrderID, string(payload), tracing.Carry(ctx))
	}
	return tx.SendBatch(ctx, batch).Close()
}

func message(p service.Payment, e service.Event) ([]byte, error) {
	var eventType string
	var data any
	switch {
	case e.Refund != nil:
		eventType = events.PaymentRefunded
		data = events.PaymentRefundedData{
			OrderID: p.OrderID, UserID: p.UserID, PaymentID: p.ID, RefundID: e.Refund.ID, Kind: string(e.Refund.Kind),
			Amount: e.Amount, RefundedTotal: e.Total, FullyRefunded: e.Full, Currency: p.Currency,
		}
	case e.Paid:
		eventType = events.PaymentSucceeded
		data = events.PaymentSucceededData{OrderID: p.OrderID, UserID: p.UserID, PaymentID: p.ID, Amount: e.Amount, Currency: p.Currency}
	default:
		eventType = events.PaymentFailed
		data = events.PaymentFailedData{OrderID: p.OrderID, PaymentID: p.ID, Reason: e.Reason}
	}
	return json.Marshal(map[string]any{
		"event_type": eventType, "version": 1, "occurred_at": time.Now().UTC(), "data": data,
	})
}

func (r *Repository) Ledger(ctx context.Context, paymentID string) ([]service.LedgerEntry, error) {
	rows, err := r.db.Query(ctx, `
		SELECT operation_id::text, kind, account, amount, created_at
		FROM ledger_entries WHERE payment_id = $1 ORDER BY id`, paymentID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[service.LedgerEntry])
}

func (r *Repository) Stuck(ctx context.Context) ([]service.StuckItem, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id::text, order_id::text, NULL::text, review_reason, amount, review_since
		FROM payments WHERE review_reason IS NOT NULL
		UNION ALL
		SELECT p.id::text, p.order_id::text, r.id::text, r.review_reason, r.amount, r.review_since
		FROM refunds r JOIN payments p ON p.id = r.payment_id WHERE r.review_reason IS NOT NULL
		ORDER BY 6, 1`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[service.StuckItem])
}

func (r *Repository) ClaimPayment(ctx context.Context, lease time.Time) (id, trace string, err error) {
	return r.claim(ctx, "payments", lease)
}

func (r *Repository) ClaimRefund(ctx context.Context, lease time.Time) (id, trace string, err error) {
	return r.claim(ctx, "refunds", lease)
}

// claim сдвигает next_check_at вперёд, поэтому второй раз операцию никто не возьмёт.
func (r *Repository) claim(ctx context.Context, table string, lease time.Time) (id, trace string, err error) {
	err = r.db.QueryRow(ctx, fmt.Sprintf(`
		UPDATE %[1]s SET next_check_at = $1
		WHERE id = (
			SELECT id FROM %[1]s WHERE next_check_at <= now()
			ORDER BY next_check_at LIMIT 1 FOR UPDATE SKIP LOCKED
		)
		RETURNING id::text, trace`, table), lease).Scan(&id, &trace)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", nil
	}
	return id, trace, err
}
