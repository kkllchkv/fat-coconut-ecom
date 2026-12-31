package repository

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/kkllchkv/fat-coconut-ecom/services/orders/internal/service"
)

const orderFilter = `
	(cardinality($1::text[]) = 0 OR status = ANY($1))
	AND ($2 = '' OR id::text LIKE $2 || '%' OR user_id::text LIKE $2 || '%')
	AND ($3::timestamptz IS NULL OR created_at >= $3)
	AND ($4::timestamptz IS NULL OR created_at < $4)`

var orderSort = map[string]string{
	"newest":      `created_at DESC, id`,
	"oldest":      `created_at, id`,
	"amount_desc": `amount DESC, created_at DESC, id`,
	"amount_asc":  `amount, created_at DESC, id`,
}

func filterArgs(f service.OrderFilter) []any {
	return []any{append([]string{}, f.Statuses...), f.Prefix, f.From, f.To}
}

func (r *Repository) AllOrders(ctx context.Context, f service.OrderFilter) ([]service.Order, int, error) {
	args := filterArgs(f)
	var total int
	if err := r.db.QueryRow(ctx, `SELECT count(*) FROM orders WHERE `+orderFilter, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.db.Query(ctx, `
		SELECT `+orderColumns+` FROM orders WHERE `+orderFilter+`
		ORDER BY `+orderSort[f.Sort]+` LIMIT $5 OFFSET $6`, append(args, f.Limit, f.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	orders, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (service.Order, error) { return scanOrder(row) })
	if err != nil {
		return nil, 0, err
	}
	return orders, total, loadItems(ctx, r.db, orders)
}

func (r *Repository) AnyOrder(ctx context.Context, orderID string) (service.Order, error) {
	var userID string
	err := r.db.QueryRow(ctx, `SELECT user_id::text FROM orders WHERE id = $1`, orderID).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return service.Order{}, service.ErrOrderNotFound
	}
	if err != nil {
		return service.Order{}, err
	}
	return orderByID(ctx, r.db, userID, orderID)
}

func (r *Repository) ExportOrders(ctx context.Context, f service.OrderFilter, write func(service.ExportRow) error) error {
	rows, err := r.db.Query(ctx, `
		SELECT `+orderColumns+`,
			(SELECT coalesce(sum(quantity), 0) FROM order_items WHERE order_id = orders.id)
			+ (SELECT coalesce(sum(size), 0) FROM gift_boxes WHERE order_id = orders.id)
		FROM orders WHERE `+orderFilter+` ORDER BY `+orderSort[f.Sort], filterArgs(f)...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var row service.ExportRow
		if err := rows.Scan(append(orderFields(&row.Order), &row.Bottles)...); err != nil {
			return err
		}
		if err := write(row); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (r *Repository) AdminProducts(ctx context.Context) ([]service.AdminProduct, error) {
	rows, err := r.db.Query(ctx, `SELECT `+productColumns+`, version FROM products ORDER BY id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (service.AdminProduct, error) { return scanAdminProduct(row) })
}

func scanAdminProduct(row pgx.Row) (service.AdminProduct, error) {
	var p service.AdminProduct
	err := row.Scan(append(productFields(&p.Product), &p.Version)...)
	return p, err
}

// UpdateProduct блокирует товар, поэтому проверка версии и правка не разорвутся чужим запросом.
func (r *Repository) UpdateProduct(ctx context.Context, change service.ProductChange) (service.AdminProduct, error) {
	var updated service.AdminProduct
	err := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		current, err := scanAdminProduct(tx.QueryRow(ctx, `
			SELECT `+productColumns+`, version FROM products WHERE id = $1 FOR UPDATE`, change.ID))
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return service.ErrProductNotFound
		case err != nil:
			return err
		case current.Version != change.Version:
			return service.ProductChangedError{Current: current}
		case current.Available+change.StockChange < 0:
			return service.OutOfStockError{ProductID: change.ID, Available: current.Available}
		}
		updated, err = scanAdminProduct(tx.QueryRow(ctx, `
			UPDATE products SET price = coalesce($2, price), available = available + $3, version = version + 1
			WHERE id = $1 RETURNING `+productColumns+`, version`, change.ID, change.Price, change.StockChange))
		return err
	})
	return updated, err
}

func (r *Repository) PromoCodes(ctx context.Context) ([]service.PromoCode, error) {
	rows, err := r.db.Query(ctx, `SELECT `+promoColumns+` FROM promo_codes ORDER BY created_at DESC, code`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (service.PromoCode, error) { return scanPromo(row) })
}

func (r *Repository) CreatePromoCode(ctx context.Context, p service.PromoCode) (service.PromoCode, error) {
	created, err := scanPromo(r.db.QueryRow(ctx, `
		INSERT INTO promo_codes (code, percent, fixed_amount, min_amount, max_uses, once_per_customer, starts_at, ends_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING `+promoColumns,
		p.Code, p.Percent, p.FixedAmount, p.MinAmount, p.MaxUses, p.OncePerCustomer, p.StartsAt, p.EndsAt))
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == "23505" { // такой ключ уже есть
		return created, service.ErrPromoExists
	}
	return created, err
}

// StopPromoCode не продлевает код, который уже закончился.
func (r *Repository) StopPromoCode(ctx context.Context, code string) (service.PromoCode, error) {
	stopped, err := scanPromo(r.db.QueryRow(ctx, `
		UPDATE promo_codes SET ends_at = least(ends_at, now()) WHERE code = $1 RETURNING `+promoColumns, code))
	if _, unknown := errors.AsType[service.PromoError](err); unknown {
		return stopped, service.ErrPromoNotFound
	}
	return stopped, err
}
