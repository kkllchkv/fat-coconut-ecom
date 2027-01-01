// Package repository хранит адресатов и письма в PostgreSQL. Весь SQL сервиса находится здесь.
package repository

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kkllchkv/fat-coconut-ecom/services/notifications/internal/service"
	"github.com/kkllchkv/fat-coconut-ecom/services/notifications/internal/tracing"
)

type Repository struct {
	db *pgxpool.Pool
}

func New(db *pgxpool.Pool) *Repository { return &Repository{db: db} }

func (r *Repository) SaveRecipient(ctx context.Context, eventID, userID string, to service.Recipient) (bool, error) {
	return r.once(ctx, eventID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO recipients (user_id, email, language) VALUES ($1, $2, $3)
			ON CONFLICT (user_id) DO UPDATE SET email = excluded.email, language = excluded.language`,
			userID, to.Email, to.Language)
		return err
	})
}

func (r *Repository) SaveLetter(ctx context.Context, e service.Event) (bool, error) {
	data, err := json.Marshal(e.Data)
	if err != nil {
		return false, err
	}
	return r.once(ctx, e.ID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO letters (event_id, user_id, kind, data, trace) VALUES ($1, $2, $3, $4, $5)`,
			e.ID, e.UserID, e.Kind, data, tracing.Carry(ctx))
		return err
	})
}

// once сохраняет номер события вместе с изменениями, поэтому повтор события ничего не сделает.
func (r *Repository) once(ctx context.Context, eventID string, change func(pgx.Tx) error) (bool, error) {
	applied := false
	err := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `INSERT INTO processed_events (event_id) VALUES ($1) ON CONFLICT DO NOTHING`, eventID)
		if err != nil || tag.RowsAffected() == 0 {
			return err // ошибка или дубль
		}
		applied = true
		return change(tx)
	})
	return applied && err == nil, err
}

const letterColumns = `id::text, event_id::text, user_id::text, kind, data, email, status, attempts, last_error, next_attempt_at, created_at, sent_at, trace`

func scanLetter(row pgx.Row) (service.Letter, error) {
	var l service.Letter
	var data []byte
	err := row.Scan(&l.ID, &l.EventID, &l.UserID, &l.Kind, &data, &l.Email, &l.Status, &l.Attempts,
		&l.LastError, &l.NextAt, &l.CreatedAt, &l.SentAt, &l.Trace)
	if errors.Is(err, pgx.ErrNoRows) {
		return l, service.ErrNotFound
	}
	if err != nil {
		return l, err
	}
	return l, json.Unmarshal(data, &l.Data)
}

// NextLetter держит письмо заблокированным, пока оно отправляется. SKIP LOCKED позволяет
// другой копии сервиса взять следующее письмо и не отправить это же второй раз.
func (r *Repository) NextLetter(ctx context.Context, deliver func(*service.Letter, *service.Recipient)) (bool, error) {
	found := false
	// Письмо могло уже уйти, поэтому итог записываем, даже если сервис останавливают.
	ctx = context.WithoutCancel(ctx)
	err := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		letter, err := scanLetter(tx.QueryRow(ctx, `
			SELECT `+letterColumns+` FROM letters
			WHERE status = 'PENDING' AND next_attempt_at <= now()
			ORDER BY next_attempt_at LIMIT 1 FOR UPDATE SKIP LOCKED`))
		if errors.Is(err, service.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		found = true
		to := &service.Recipient{}
		err = tx.QueryRow(ctx, `SELECT email, language FROM recipients WHERE user_id = $1`, letter.UserID).Scan(&to.Email, &to.Language)
		if errors.Is(err, pgx.ErrNoRows) {
			to = nil
		} else if err != nil {
			return err
		}
		deliver(&letter, to)
		data, err := json.Marshal(letter.Data)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			UPDATE letters SET data = $2, email = $3, status = $4, attempts = $5, last_error = $6, next_attempt_at = $7, sent_at = $8
			WHERE id = $1`, letter.ID, data, letter.Email, letter.Status, letter.Attempts, letter.LastError, letter.NextAt, letter.SentAt)
		return err
	})
	return found, err
}

func (r *Repository) Letters(ctx context.Context, f service.Filter) ([]service.Letter, int, error) {
	const where = ` WHERE ($1 = '' OR status = $1) AND ($2 = '' OR user_id::text = lower($2))`
	var total int
	if err := r.db.QueryRow(ctx, `SELECT count(*) FROM letters`+where, f.Status, f.UserID).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.db.Query(ctx, `
		SELECT `+letterColumns+` FROM letters`+where+` ORDER BY created_at DESC, id LIMIT $3 OFFSET $4`,
		f.Status, f.UserID, f.Limit, f.Offset)
	if err != nil {
		return nil, 0, err
	}
	letters, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (service.Letter, error) { return scanLetter(row) })
	return letters, total, err
}

func (r *Repository) Retry(ctx context.Context, id string) (service.Letter, error) {
	letter, err := scanLetter(r.db.QueryRow(ctx, `
		UPDATE letters SET status = 'PENDING', attempts = 0, next_attempt_at = now()
		WHERE id = $1 AND status = 'FAILED' RETURNING `+letterColumns, id))
	if !errors.Is(err, service.ErrNotFound) {
		return letter, err
	}
	var exists bool
	if err := r.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM letters WHERE id = $1)`, id).Scan(&exists); err != nil {
		return letter, err
	}
	if exists {
		return letter, service.ErrNotFailed
	}
	return letter, service.ErrNotFound
}
