package repository

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/kkllchkv/fat-coconut-ecom/services/payments/internal/service"
)

// Статусы здесь названы так же, как в реестре шлюза.
const operations = `
	SELECT 'payment' AS kind, id::text, payment_id::text,
		CASE status WHEN 'REVIEW' THEN 'SUCCEEDED' ELSE status END AS status,
		COALESCE(captured_amount, (SELECT amount FROM payments WHERE id = payment_id)) AS amount, updated_at,
		status IN ('PROCESSING', 'REVIEW', 'SUCCEEDED', 'FAILED') AS sent
	FROM payment_attempts
	UNION ALL
	SELECT 'refund', id::text, payment_id::text,
		CASE status WHEN 'PENDING' THEN 'PROCESSING' ELSE status END, amount, updated_at,
		gateway_refund_id IS NOT NULL
	FROM refunds`

// FinishedOperations возвращает операции за период, о которых шлюз обязан знать.
func (r *Repository) FinishedOperations(ctx context.Context, from, to time.Time) ([]service.Operation, error) {
	return r.operations(ctx, `sent AND updated_at >= $1 AND updated_at < $2`, from, to)
}

func (r *Repository) Operations(ctx context.Context, ids []string) ([]service.Operation, error) {
	return r.operations(ctx, `id = ANY($1)`, ids)
}

func (r *Repository) operations(ctx context.Context, where string, args ...any) ([]service.Operation, error) {
	rows, err := r.db.Query(ctx, `
		SELECT kind, id, payment_id, status, amount, updated_at FROM (`+operations+`) o WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[service.Operation])
}

func (r *Repository) SaveReconciliation(ctx context.Context, in service.Reconciliation) (service.Reconciliation, error) {
	raw, err := json.Marshal(in.Discrepancies)
	if err != nil {
		return in, err
	}
	err = r.db.QueryRow(ctx, `
		INSERT INTO reconciliations (period_from, period_to, checked, discrepancies)
		VALUES ($1, $2, $3, $4) RETURNING id::text, created_at`,
		in.From, in.To, in.Checked, string(raw)).Scan(&in.ID, &in.CreatedAt)
	return in, err
}

func (r *Repository) Reconciliations(ctx context.Context, limit int) ([]service.Reconciliation, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id::text, period_from, period_to, checked, discrepancies, created_at
		FROM reconciliations ORDER BY created_at DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (service.Reconciliation, error) {
		var out service.Reconciliation
		var raw []byte
		if err := row.Scan(&out.ID, &out.From, &out.To, &out.Checked, &raw, &out.CreatedAt); err != nil {
			return out, err
		}
		return out, json.Unmarshal(raw, &out.Discrepancies)
	})
}
