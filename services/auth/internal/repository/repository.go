// Package repository хранит пользователей и refresh-токены в PostgreSQL.
// Весь SQL сервиса находится здесь.
package repository

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kkllchkv/fat-coconut-ecom/services/auth/internal/service"
)

const uniqueViolation = "23505" // код ошибки PostgreSQL для нарушения UNIQUE

type Repository struct {
	db *pgxpool.Pool
}

func New(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

func (r *Repository) CreateUser(ctx context.Context, email, passwordHash string) (service.User, error) {
	row := r.db.QueryRow(ctx, `
		INSERT INTO users (email, password_hash)
		VALUES ($1, $2)
		RETURNING id::text, email, password_hash, role, created_at`, email, passwordHash)

	user, err := scanUser(row)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation {
		return service.User{}, service.ErrEmailTaken
	}
	return user, err
}

func (r *Repository) UserByEmail(ctx context.Context, email string) (service.User, error) {
	return scanUser(r.db.QueryRow(ctx, `
		SELECT id::text, email, password_hash, role, created_at
		FROM users WHERE email = $1`, email))
}

func (r *Repository) UserByID(ctx context.Context, id string) (service.User, error) {
	return scanUser(r.db.QueryRow(ctx, `
		SELECT id::text, email, password_hash, role, created_at
		FROM users WHERE id = $1`, id))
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

func (r *Repository) Ping(ctx context.Context) error {
	return r.db.Ping(ctx)
}

func scanUser(row pgx.Row) (service.User, error) {
	var u service.User
	err := row.Scan(&u.ID, &u.Email, &u.PasswordHash, &u.Role, &u.CreatedAt)
	return u, notFound(err)
}

// notFound переводит ошибку драйвера в ошибку, понятную слою service.
func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return service.ErrNotFound
	}
	return err
}
