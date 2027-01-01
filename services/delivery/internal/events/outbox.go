package events

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/kkllchkv/fat-coconut-ecom/services/delivery/internal/tracing"
)

// outboxLock это произвольный номер блокировки: события отправляет только одна копия сервиса.
const outboxLock = 7204

const outboxBatch = 100

// Outbox переносит события из таблицы outbox в Kafka.
type Outbox struct {
	db       *pgxpool.Pool
	kafka    *kgo.Client
	interval time.Duration
}

func NewOutbox(db *pgxpool.Pool, kafka *kgo.Client, interval time.Duration) *Outbox {
	return &Outbox{db: db, kafka: kafka, interval: interval}
}

// Run работает, пока сервис не остановят. Если Kafka недоступна, события ждут в таблице.
func (o *Outbox) Run(ctx context.Context) {
	ticker := time.NewTicker(o.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		sent, err := o.sendBatch(ctx)
		if err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "outbox: события не отправлены, попробуем снова", "error", err)
		} else if sent > 0 {
			slog.InfoContext(ctx, "outbox: события отправлены", "count", sent)
		}
	}
}

// sendBatch сначала отправляет, потом помечает отправленным. Если упасть между этими шагами,
// событие уйдёт второй раз: отсюда «минимум один раз» и защита от дублей у получателя.
func (o *Outbox) sendBatch(ctx context.Context) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	sent := 0
	err := pgx.BeginFunc(ctx, o.db, func(tx pgx.Tx) error {
		var locked bool
		if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock($1)`, outboxLock).Scan(&locked); err != nil || !locked {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT id, topic, key, payload::text, trace FROM outbox
			WHERE sent_at IS NULL ORDER BY id LIMIT $1`, outboxBatch)
		if err != nil {
			return err
		}
		var ids []int64
		var records []*kgo.Record
		for rows.Next() {
			var id int64
			var topic, key, payload, trace string
			if err := rows.Scan(&id, &topic, &key, &payload, &trace); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
			records = append(records, &kgo.Record{
				Topic: topic, Key: []byte(key), Value: []byte(payload),
				Headers: []kgo.RecordHeader{{Key: tracing.Header, Value: []byte(trace)}},
			})
		}
		if err := rows.Err(); err != nil || len(ids) == 0 {
			return err
		}
		if err := o.kafka.ProduceSync(ctx, records...).FirstErr(); err != nil {
			return err
		}
		sent = len(ids)
		_, err = tx.Exec(ctx, `UPDATE outbox SET sent_at = now() WHERE id = ANY($1)`, ids)
		return err
	})
	return sent, err
}
