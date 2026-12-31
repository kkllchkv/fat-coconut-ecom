// Package repository хранит платежи в PostgreSQL. Весь SQL платежей находится здесь.
package repository

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kkllchkv/fat-coconut-ecom/services/payments/internal/events"
	"github.com/kkllchkv/fat-coconut-ecom/services/payments/internal/service"
)

type Repository struct {
	db *pgxpool.Pool
}

func New(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

const columns = `id::text, order_id::text, user_id::text, status, amount, currency,
	session_id, checkout_url, failure_reason, expires_at, created_at, updated_at`

func scan(row pgx.Row) (service.Payment, error) {
	var p service.Payment
	err := row.Scan(&p.ID, &p.OrderID, &p.UserID, &p.Status, &p.Amount, &p.Currency,
		&p.SessionID, &p.CheckoutURL, &p.FailureReason, &p.ExpiresAt, &p.CreatedAt, &p.UpdatedAt)
	return p, err
}

// Create сохраняет номер события и платёж вместе. Дубль события второй платёж не создаст.
func (r *Repository) Create(ctx context.Context, p service.NewPayment) (bool, error) {
	created := false
	err := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `INSERT INTO processed_events (event_id) VALUES ($1) ON CONFLICT DO NOTHING`, p.EventID)
		if err != nil || tag.RowsAffected() == 0 {
			return err // ошибка или дубль
		}
		tag, err = tx.Exec(ctx, `
			INSERT INTO payments (order_id, user_id, amount, currency, expires_at)
			VALUES ($1, $2, $3, $4, $5) ON CONFLICT (order_id) DO NOTHING`,
			p.OrderID, p.UserID, p.Amount, p.Currency, p.ExpiresAt)
		created = err == nil && tag.RowsAffected() == 1
		return err
	})
	return created && err == nil, err
}

// ByOrder ищет платёж сразу с проверкой владельца, поэтому чужой платёж выглядит как несуществующий.
func (r *Repository) ByOrder(ctx context.Context, userID, orderID string) (service.Payment, error) {
	p, err := scan(r.db.QueryRow(ctx, `SELECT `+columns+` FROM payments WHERE order_id = $1 AND user_id = $2`, orderID, userID))
	if errors.Is(err, pgx.ErrNoRows) {
		return p, service.ErrPaymentNotFound
	}
	return p, err
}

// ClaimDue сдвигает next_check_at вперёд. Если сервис упадёт посреди работы,
// платёж снова станет доступен, когда lease закончится.
func (r *Repository) ClaimDue(ctx context.Context, lease time.Duration) (service.Payment, bool, error) {
	p, err := scan(r.db.QueryRow(ctx, `
		UPDATE payments SET next_check_at = now() + $1::interval
		WHERE id = (
			SELECT id FROM payments
			WHERE status IN ('CREATED', 'PENDING') AND next_check_at <= now()
			ORDER BY next_check_at LIMIT 1 FOR UPDATE SKIP LOCKED
		)
		RETURNING `+columns, lease))
	if errors.Is(err, pgx.ErrNoRows) {
		return p, false, nil
	}
	return p, err == nil, err
}

func (r *Repository) Open(ctx context.Context, id string, s service.Session, nextCheck time.Time) error {
	_, err := r.db.Exec(ctx, `
		UPDATE payments SET status = 'PENDING', session_id = $2, checkout_url = $3, next_check_at = $4, updated_at = now()
		WHERE id = $1 AND status = 'CREATED'`, id, s.ID, s.CheckoutURL, nextCheck)
	return err
}

func (r *Repository) Postpone(ctx context.Context, id string, nextCheck time.Time) error {
	_, err := r.db.Exec(ctx, `UPDATE payments SET next_check_at = $2 WHERE id = $1`, id, nextCheck)
	return err
}

func (r *Repository) HasSession(ctx context.Context, id, sessionID string) (bool, error) {
	var known bool
	err := r.db.QueryRow(ctx, `SELECT EXISTS (SELECT FROM payments WHERE id = $1 AND session_id = $2)`, id, sessionID).Scan(&known)
	return known, err
}

// Finish меняет статус и пишет событие в outbox одной транзакцией. Вебхук и сверка могут
// прийти одновременно: условие на статус пропустит только одного из них.
func (r *Repository) Finish(ctx context.Context, id, reason string) (bool, error) {
	changed := false
	err := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		status := service.StatusSucceeded
		if reason != "" {
			status = service.StatusFailed
		}
		p, err := scan(tx.QueryRow(ctx, `
			UPDATE payments SET status = $2, failure_reason = nullif($3, ''), updated_at = now()
			WHERE id = $1 AND status IN ('CREATED', 'PENDING')
			RETURNING `+columns, id, status, reason))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		changed = true
		return saveResult(ctx, tx, p, reason)
	})
	return changed && err == nil, err
}

func saveResult(ctx context.Context, tx pgx.Tx, p service.Payment, reason string) error {
	eventType := events.PaymentSucceeded
	var data any = events.PaymentSucceededData{OrderID: p.OrderID, PaymentID: p.ID, Amount: p.Amount, Currency: p.Currency}
	if reason != "" {
		eventType = events.PaymentFailed
		data = events.PaymentFailedData{OrderID: p.OrderID, PaymentID: p.ID, Reason: reason}
	}
	rawData, err := json.Marshal(data)
	if err != nil {
		return err
	}
	var eventID string
	if err := tx.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&eventID); err != nil {
		return err
	}
	payload, err := json.Marshal(events.Envelope{
		EventID: eventID, EventType: eventType, Version: 1, OccurredAt: time.Now().UTC(), Data: rawData,
	})
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO outbox (topic, key, payload) VALUES ($1, $2, $3)`,
		events.PaymentsTopic, p.OrderID, payload)
	return err
}
