// Package repository хранит доставки и слоты в PostgreSQL. Весь SQL сервиса находится здесь.
package repository

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kkllchkv/fat-coconut-ecom/services/delivery/internal/events"
	"github.com/kkllchkv/fat-coconut-ecom/services/delivery/internal/service"
	"github.com/kkllchkv/fat-coconut-ecom/services/delivery/internal/tracing"
)

type Repository struct {
	db *pgxpool.Pool
}

func New(db *pgxpool.Pool) *Repository { return &Repository{db: db} }

const columns = `id::text, order_id::text, user_id::text, status, slot_starts_at, x, y, address, comment, courier_id::text,
	courier_x, courier_y, located_at, failed_attempts, failure_reason, delivered_at, created_at, updated_at`

func scan(row pgx.Row) (service.Delivery, error) {
	var d service.Delivery
	var x, y, courierX, courierY *int
	var located *time.Time
	err := row.Scan(&d.ID, &d.OrderID, &d.UserID, &d.Status, &d.Slot, &x, &y, &d.Address, &d.Comment, &d.CourierID,
		&courierX, &courierY, &located, &d.FailedAttempts, &d.FailureReason, &d.DeliveredAt, &d.CreatedAt, &d.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return d, service.ErrNotFound
	}
	if x != nil && y != nil {
		d.To = &service.Point{X: *x, Y: *y}
	}
	if courierX != nil && courierY != nil && located != nil {
		d.Location = &service.Location{Point: service.Point{X: *courierX, Y: *courierY}, At: *located}
	}
	return d, err
}

func (r *Repository) Create(ctx context.Context, eventID, orderID, userID string) (bool, error) {
	return r.once(ctx, eventID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO deliveries (order_id, user_id) VALUES ($1, $2) ON CONFLICT (order_id) DO NOTHING`, orderID, userID)
		return err
	})
}

func (r *Repository) Cancel(ctx context.Context, eventID, orderID string, rule func(*service.Delivery)) (string, bool, error) {
	id := ""
	applied, err := r.once(ctx, eventID, func(tx pgx.Tx) error {
		d, err := scan(tx.QueryRow(ctx, `SELECT `+columns+` FROM deliveries WHERE order_id = $1 FOR UPDATE`, orderID))
		if errors.Is(err, service.ErrNotFound) {
			return nil // заказ оплатили до появления доставки
		}
		if err != nil {
			return err
		}
		id = d.ID
		before := d
		rule(&d)
		return save(ctx, tx, &before, &d, 0)
	})
	return id, applied, err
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

func (r *Repository) Change(ctx context.Context, id string, capacity int, rule func(*service.Delivery) (service.Event, error)) (service.Delivery, error) {
	var d service.Delivery
	err := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		var err error
		if d, err = scan(tx.QueryRow(ctx, `SELECT `+columns+` FROM deliveries WHERE id = $1 FOR UPDATE`, id)); err != nil {
			return err
		}
		before := d
		event, err := rule(&d)
		if err != nil {
			return err
		}
		if err := save(ctx, tx, &before, &d, capacity); err != nil || event == "" {
			return err
		}
		payload, err := events.Encode(event, d)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO outbox (topic, key, payload, trace)
			VALUES ($1, $2, jsonb_build_object('event_id', gen_random_uuid()) || $3::jsonb, $4)`,
			events.DeliveryTopic, d.OrderID, string(payload), tracing.Carry(ctx))
		return err
	})
	return d, err
}

func save(ctx context.Context, tx pgx.Tx, before, d *service.Delivery, capacity int) error {
	if err := moveSlots(ctx, tx, before, d, capacity); err != nil {
		return err
	}
	var x, y, courierX, courierY *int
	var located *time.Time
	if d.To != nil {
		x, y = &d.To.X, &d.To.Y
	}
	if d.Location != nil {
		courierX, courierY, located = &d.Location.X, &d.Location.Y, &d.Location.At
	}
	_, err := tx.Exec(ctx, `
		UPDATE deliveries SET status = $2, slot_starts_at = $3, x = $4, y = $5, address = $6, comment = $7, courier_id = $8,
			courier_x = $9, courier_y = $10, located_at = $11, failed_attempts = $12, failure_reason = $13,
			delivered_at = $14, updated_at = $15
		WHERE id = $1`,
		d.ID, d.Status, d.Slot, x, y, d.Address, d.Comment, d.CourierID, courierX, courierY, located,
		d.FailedAttempts, d.FailureReason, d.DeliveredAt, d.UpdatedAt)
	return err
}

// moveSlots держит число занятых мест верным при любых одновременных запросах.
func moveSlots(ctx context.Context, tx pgx.Tx, before, after *service.Delivery, capacity int) error {
	free, take := service.SlotMoves(before, after)
	release := func() error {
		if free == nil {
			return nil
		}
		_, err := tx.Exec(ctx, `UPDATE slots SET booked = booked - 1 WHERE starts_at = $1`, *free)
		return err
	}
	occupy := func() error {
		if take == nil {
			return nil
		}
		// Условие проверяется под блокировкой строки, поэтому последнее место получит один.
		tag, err := tx.Exec(ctx, `
			INSERT INTO slots (starts_at, booked) VALUES ($1, 1)
			ON CONFLICT (starts_at) DO UPDATE SET booked = slots.booked + 1 WHERE slots.booked < $2`, *take, capacity)
		if err == nil && tag.RowsAffected() == 0 {
			return service.ErrSlotFull
		}
		return err
	}
	// Слоты блокируем по порядку времени, иначе два встречных переноса заблокируют друг друга.
	steps := []func() error{release, occupy}
	if free != nil && take != nil && take.Before(*free) {
		steps = []func() error{occupy, release}
	}
	if err := steps[0](); err != nil {
		return err
	}
	return steps[1]()
}

func (r *Repository) ByOrder(ctx context.Context, userID, orderID string) (service.Delivery, error) {
	return scan(r.db.QueryRow(ctx, `SELECT `+columns+` FROM deliveries WHERE order_id = $1 AND user_id = $2`, orderID, userID))
}

func (r *Repository) ByID(ctx context.Context, userID, id string) (service.Delivery, error) {
	return scan(r.db.QueryRow(ctx, `SELECT `+columns+` FROM deliveries WHERE id = $1 AND user_id = $2`, id, userID))
}

func (r *Repository) Available(ctx context.Context) ([]service.Delivery, error) {
	return r.list(ctx, `WHERE status = 'SCHEDULED' ORDER BY slot_starts_at, created_at LIMIT 100`)
}

func (r *Repository) Active(ctx context.Context, courierID string) ([]service.Delivery, error) {
	return r.list(ctx, `WHERE courier_id = $1 AND status IN ('ASSIGNED', 'ON_THE_WAY') ORDER BY slot_starts_at, created_at LIMIT 100`, courierID)
}

func (r *Repository) list(ctx context.Context, tail string, args ...any) ([]service.Delivery, error) {
	rows, err := r.db.Query(ctx, `SELECT `+columns+` FROM deliveries `+tail, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (service.Delivery, error) { return scan(row) })
}

func (r *Repository) All(ctx context.Context, f service.Filter, lateBefore time.Time) ([]service.Delivery, int, error) {
	const where = `WHERE ($1 = '' OR status = $1)
		AND (NOT $2 OR (status IN ('SCHEDULED', 'ASSIGNED', 'ON_THE_WAY') AND slot_starts_at <= $3))`
	var total int
	if err := r.db.QueryRow(ctx, `SELECT count(*) FROM deliveries `+where, f.Status, f.LateOnly, lateBefore).Scan(&total); err != nil {
		return nil, 0, err
	}
	items, err := r.list(ctx, where+` ORDER BY created_at DESC, id LIMIT $4 OFFSET $5`, f.Status, f.LateOnly, lateBefore, f.Limit, f.Offset)
	return items, total, err
}

// Booked возвращает занятые места: ключ это начало слота в секундах Unix.
func (r *Repository) Booked(ctx context.Context, from time.Time) (map[int64]int, error) {
	rows, err := r.db.Query(ctx, `SELECT starts_at, booked FROM slots WHERE starts_at > $1`, from)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	booked := map[int64]int{}
	for rows.Next() {
		var start time.Time
		var n int
		if err := rows.Scan(&start, &n); err != nil {
			return nil, err
		}
		booked[start.Unix()] = n
	}
	return booked, rows.Err()
}
