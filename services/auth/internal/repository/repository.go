// Package repository хранит пользователей и refresh-токены в PostgreSQL.
// Весь SQL сервиса находится здесь.
package repository

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kkllchkv/fat-coconut-ecom/services/auth/internal/events"
	"github.com/kkllchkv/fat-coconut-ecom/services/auth/internal/service"
	"github.com/kkllchkv/fat-coconut-ecom/services/auth/internal/tracing"
)

const uniqueViolation = "23505" // код ошибки PostgreSQL для нарушения UNIQUE

type Repository struct {
	db *pgxpool.Pool
}

func New(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

func (r *Repository) CreateUser(ctx context.Context, email, passwordHash, language string) (service.User, error) {
	var user service.User
	err := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		var err error
		user, err = scanUser(tx.QueryRow(ctx, `
			INSERT INTO users (email, password_hash, language)
			VALUES ($1, $2, $3)
			RETURNING `+userColumns, email, passwordHash, language))
		if err != nil {
			return err
		}
		return saveUserChanged(ctx, tx, user)
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation {
		return service.User{}, service.ErrEmailTaken
	}
	return user, err
}

func (r *Repository) SetLanguage(ctx context.Context, userID, language string) (service.User, error) {
	var user service.User
	err := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		var err error
		user, err = scanUser(tx.QueryRow(ctx, `
			UPDATE users SET language = $2 WHERE id = $1 RETURNING `+userColumns, userID, language))
		if err != nil {
			return err
		}
		return saveUserChanged(ctx, tx, user)
	})
	return user, err
}

func saveUserChanged(ctx context.Context, tx pgx.Tx, user service.User) error {
	return saveEvent(ctx, tx, events.UserChanged, user.ID,
		events.UserChangedData{UserID: user.ID, Email: user.Email, Language: user.Language})
}

func (r *Repository) SendReset(ctx context.Context, userID, token string, expiresAt time.Time) error {
	return pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		return saveEvent(ctx, tx, events.PasswordResetRequested, userID,
			events.PasswordResetData{UserID: userID, Token: token, ExpiresAt: expiresAt.UTC()})
	})
}

func saveEvent(ctx context.Context, tx pgx.Tx, eventType, userID string, data any) error {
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
	_, err = tx.Exec(ctx, `INSERT INTO outbox (topic, key, payload, trace) VALUES ($1, $2, $3, $4)`, events.UsersTopic, userID, payload, tracing.Carry(ctx))
	return err
}

const userColumns = `id::text, email, password_hash, role, language, created_at`

func (r *Repository) UserByEmail(ctx context.Context, email string) (service.User, error) {
	return scanUser(r.db.QueryRow(ctx, `SELECT `+userColumns+` FROM users WHERE email = $1`, email))
}

func (r *Repository) UserByID(ctx context.Context, id string) (service.User, error) {
	return scanUser(r.db.QueryRow(ctx, `SELECT `+userColumns+` FROM users WHERE id = $1`, id))
}

func (r *Repository) SetPassword(ctx context.Context, userID, passwordHash string) error {
	return pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE users SET password_hash = $2 WHERE id = $1`, userID, passwordHash); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM refresh_tokens WHERE user_id = $1`, userID)
		return err
	})
}

func (r *Repository) SetRole(ctx context.Context, email, role string) error {
	tag, err := r.db.Exec(ctx, `UPDATE users SET role = $2 WHERE email = $1`, email, role)
	if err == nil && tag.RowsAffected() == 0 {
		return service.ErrNotFound
	}
	return err
}

func (r *Repository) SaveRefreshToken(ctx context.Context, tokenHash []byte, userID string, expiresAt time.Time) error {
	_, err := r.db.Exec(ctx, `
		INSERT INTO refresh_tokens (token_hash, user_id, expires_at)
		VALUES ($1, $2, $3)`, tokenHash, userID, expiresAt)
	return err
}

// ReplaceRefreshToken выдаёт сессии новый токен. Старый живёт ещё grace: если страницу
// перезагрузили дважды подряд, ответ с новым токеном мог не дойти до браузера.
func (r *Repository) ReplaceRefreshToken(ctx context.Context, oldHash, newHash []byte, expiresAt time.Time, grace time.Duration) (string, error) {
	var userID string
	err := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		var sessionID string
		// LEAST не даёт повторами продлить уже заменённый токен.
		err := tx.QueryRow(ctx, `
			UPDATE refresh_tokens
			SET expires_at = LEAST(expires_at, now() + $2)
			WHERE token_hash = $1 AND expires_at > now()
			RETURNING user_id::text, session_id::text`, oldHash, grace).Scan(&userID, &sessionID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM refresh_tokens WHERE session_id = $1 AND expires_at <= now()`, sessionID); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO refresh_tokens (token_hash, user_id, expires_at, session_id)
			VALUES ($1, $2, $3, $4)`, newHash, userID, expiresAt, sessionID)
		return err
	})
	return userID, notFound(err)
}

// DeleteRefreshToken закрывает всю сессию, вместе с недавно заменённым токеном.
func (r *Repository) DeleteRefreshToken(ctx context.Context, tokenHash []byte) error {
	_, err := r.db.Exec(ctx, `
		DELETE FROM refresh_tokens
		WHERE session_id = (SELECT session_id FROM refresh_tokens WHERE token_hash = $1)`, tokenHash)
	return err
}

func scanUser(row pgx.Row) (service.User, error) {
	var u service.User
	err := row.Scan(&u.ID, &u.Email, &u.PasswordHash, &u.Role, &u.Language, &u.CreatedAt)
	return u, notFound(err)
}

// notFound переводит ошибку драйвера в ошибку, понятную слою service.
func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return service.ErrNotFound
	}
	return err
}
