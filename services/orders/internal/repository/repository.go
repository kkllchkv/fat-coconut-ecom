// Package repository хранит каталог и заказы в PostgreSQL. Весь SQL заказов находится здесь.
package repository

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kkllchkv/fat-coconut-ecom/services/orders/internal/events"
	"github.com/kkllchkv/fat-coconut-ecom/services/orders/internal/service"
)

type Repository struct {
	db *pgxpool.Pool
}

func New(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

const productColumns = `id, name, description, volume_ml, price, currency, available, image_url`

func (r *Repository) Products(ctx context.Context, f service.ProductFilter) (service.ProductPage, error) {
	var page service.ProductPage
	if err := r.db.QueryRow(ctx, `SELECT count(*) FROM products`).Scan(&page.Total); err != nil {
		return page, err
	}
	rows, err := r.db.Query(ctx, `SELECT `+productColumns+` FROM products ORDER BY id LIMIT $1 OFFSET $2`, f.Limit, f.Offset)
	if err != nil {
		return page, err
	}
	page.Items, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (service.Product, error) { return scanProduct(row) })
	return page, err
}

func (r *Repository) Product(ctx context.Context, id int) (service.Product, error) {
	p, err := scanProduct(r.db.QueryRow(ctx, `SELECT `+productColumns+` FROM products WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return p, service.ErrProductNotFound
	}
	return p, err
}

func scanProduct(row pgx.Row) (service.Product, error) {
	var p service.Product
	err := row.Scan(&p.ID, &p.Name, &p.Description, &p.VolumeML, &p.Price, &p.Currency, &p.Available, &p.ImageURL)
	return p, err
}

// CreateOrder одной транзакцией резервирует товар, создаёт заказ и записывает событие в outbox.
// Либо сохраняется всё, либо ничего.
func (r *Repository) CreateOrder(ctx context.Context, in service.NewOrder) (service.Order, bool, error) {
	var order service.Order
	var created bool
	err := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		// Два одинаковых запроса выполняются по очереди: второй увидит заказ первого.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`,
			in.UserID+":"+in.IdempotencyKey); err != nil {
			return err
		}
		var existingID string
		var existingHash []byte
		err := tx.QueryRow(ctx, `
			SELECT id::text, request_hash FROM orders
			WHERE user_id = $1 AND idempotency_key = $2`, in.UserID, in.IdempotencyKey).Scan(&existingID, &existingHash)
		if err == nil {
			if !bytes.Equal(existingHash, in.RequestHash) {
				return service.ErrKeyReused
			}
			order, err = orderByID(ctx, tx, in.UserID, existingID)
			return err
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}

		items, amount, currency, err := reserve(ctx, tx, in.Items)
		if err != nil {
			return err
		}
		order = service.Order{UserID: in.UserID, Items: items, Amount: amount, Currency: currency}
		if err := tx.QueryRow(ctx, `
			INSERT INTO orders (user_id, amount, currency, idempotency_key, request_hash)
			VALUES ($1, $2, $3, $4, $5)
			RETURNING id::text, status, created_at, updated_at`,
			in.UserID, amount, currency, in.IdempotencyKey, in.RequestHash,
		).Scan(&order.ID, &order.Status, &order.CreatedAt, &order.UpdatedAt); err != nil {
			return err
		}
		for _, item := range items {
			if _, err := tx.Exec(ctx, `
				INSERT INTO order_items (order_id, product_id, name, quantity, price)
				VALUES ($1, $2, $3, $4, $5)`, order.ID, item.ProductID, item.Name, item.Quantity, item.Price); err != nil {
				return err
			}
		}
		created = true
		return saveOrderCreated(ctx, tx, order)
	})
	if err != nil {
		return service.Order{}, false, err
	}
	return order, created, nil
}

// reserve уменьшает остатки. Условие available >= $2 не даёт продать больше, чем есть,
// даже если два покупателя заказывают последний товар одновременно.
func reserve(ctx context.Context, tx pgx.Tx, requested []service.RequestedItem) ([]service.OrderItem, int64, string, error) {
	var items []service.OrderItem
	var amount int64
	var currency string
	for _, want := range requested {
		item := service.OrderItem{ProductID: want.ProductID, Quantity: want.Quantity}
		err := tx.QueryRow(ctx, `
			UPDATE products SET available = available - $2
			WHERE id = $1 AND available >= $2
			RETURNING name, price, currency`, want.ProductID, want.Quantity).Scan(&item.Name, &item.Price, &currency)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, 0, "", missingOrOutOfStock(ctx, tx, want.ProductID)
		}
		if err != nil {
			return nil, 0, "", err
		}
		items = append(items, item)
		amount += item.Price * int64(item.Quantity)
	}
	return items, amount, currency, nil
}

func missingOrOutOfStock(ctx context.Context, tx pgx.Tx, productID int) error {
	var available int
	err := tx.QueryRow(ctx, `SELECT available FROM products WHERE id = $1`, productID).Scan(&available)
	if errors.Is(err, pgx.ErrNoRows) {
		return service.ErrProductNotFound
	}
	if err != nil {
		return err
	}
	return service.OutOfStockError{ProductID: productID, Available: available}
}

func saveOrderCreated(ctx context.Context, tx pgx.Tx, order service.Order) error {
	data := events.OrderCreatedData{
		OrderID: order.ID, UserID: order.UserID, Amount: order.Amount, Currency: order.Currency,
	}
	for _, i := range order.Items {
		data.Items = append(data.Items, events.OrderItem{ProductID: i.ProductID, Quantity: i.Quantity, Price: i.Price})
	}
	return saveEvent(ctx, tx, events.OrderCreated, order.ID, data)
}

func saveEvent(ctx context.Context, tx pgx.Tx, eventType, orderID string, data any) error {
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
		events.OrdersTopic, orderID, payload)
	return err
}

const orderColumns = `id::text, user_id::text, status, amount, refunded_amount, currency, created_at, updated_at`

func (r *Repository) Orders(ctx context.Context, userID string, limit, offset int) ([]service.Order, int, error) {
	var total int
	if err := r.db.QueryRow(ctx, `SELECT count(*) FROM orders WHERE user_id = $1`, userID).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.db.Query(ctx, `
		SELECT `+orderColumns+` FROM orders WHERE user_id = $1
		ORDER BY created_at DESC, id LIMIT $2 OFFSET $3`, userID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	orders, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (service.Order, error) { return scanOrder(row) })
	if err != nil {
		return nil, 0, err
	}
	return orders, total, loadItems(ctx, r.db, orders)
}

func (r *Repository) Order(ctx context.Context, userID, orderID string) (service.Order, error) {
	return orderByID(ctx, r.db, userID, orderID)
}

// querier есть и у пула соединений, и у транзакции: одна функция работает с обоими.
type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// orderByID ищет заказ сразу с проверкой владельца, поэтому чужой заказ выглядит как несуществующий.
func orderByID(ctx context.Context, db querier, userID, orderID string) (service.Order, error) {
	order, err := scanOrder(db.QueryRow(ctx, `
		SELECT `+orderColumns+` FROM orders WHERE id = $1 AND user_id = $2`, orderID, userID))
	if errors.Is(err, pgx.ErrNoRows) {
		return order, service.ErrOrderNotFound
	}
	if err != nil {
		return order, err
	}
	one := []service.Order{order}
	err = loadItems(ctx, db, one)
	return one[0], err
}

func scanOrder(row pgx.Row) (service.Order, error) {
	var o service.Order
	err := row.Scan(&o.ID, &o.UserID, &o.Status, &o.Amount, &o.Refunded, &o.Currency, &o.CreatedAt, &o.UpdatedAt)
	return o, err
}

// loadItems дочитывает товары одним запросом на все заказы.
func loadItems(ctx context.Context, db querier, orders []service.Order) error {
	index := map[string]int{}
	ids := make([]string, len(orders))
	for i, o := range orders {
		index[o.ID], ids[i] = i, o.ID
	}
	rows, err := db.Query(ctx, `
		SELECT order_id::text, product_id, name, quantity, price
		FROM order_items WHERE order_id = ANY($1::uuid[]) ORDER BY product_id`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var orderID string
		var item service.OrderItem
		if err := rows.Scan(&orderID, &item.ProductID, &item.Name, &item.Quantity, &item.Price); err != nil {
			return err
		}
		i := index[orderID]
		orders[i].Items = append(orders[i].Items, item)
	}
	return rows.Err()
}

// ApplyPayment записывает итог оплаты. Номер события и новый статус сохраняются вместе,
// поэтому повтор события резерв второй раз не вернёт.
func (r *Repository) ApplyPayment(ctx context.Context, p service.PaymentResult) (bool, error) {
	applied := false
	err := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `INSERT INTO processed_events (event_id) VALUES ($1) ON CONFLICT DO NOTHING`, p.EventID)
		if err != nil || tag.RowsAffected() == 0 {
			return err // ошибка или дубль
		}
		status := service.StatusPaymentFailed
		if p.Paid {
			status = service.StatusPaid
		}
		tag, err = tx.Exec(ctx, `
			UPDATE orders SET status = $2, updated_at = now()
			WHERE id = $1 AND status = 'PENDING_PAYMENT'`, p.OrderID, status)
		if err != nil || tag.RowsAffected() == 0 {
			return err // ошибка, нет такого заказа или статус уже конечный
		}
		applied = true
		if p.Paid {
			return nil
		}
		return returnStock(ctx, tx, p.OrderID)
	})
	return applied && err == nil, err
}

// returnStock возвращает резерв заказа. Товары блокируются по возрастанию id,
// в том же порядке, что и в reserve.
func returnStock(ctx context.Context, tx pgx.Tx, orderID string) error {
	_, err := tx.Exec(ctx, `
		WITH locked AS (
			SELECT p.id, i.quantity FROM products p
			JOIN order_items i ON i.product_id = p.id
			WHERE i.order_id = $1 ORDER BY p.id FOR UPDATE OF p
		)
		UPDATE products SET available = available + locked.quantity
		FROM locked WHERE products.id = locked.id`, orderID)
	return err
}

// CancelOrder спорит за заказ с ApplyPayment: кто первым сменит PENDING_PAYMENT, тот и прав.
func (r *Repository) CancelOrder(ctx context.Context, userID, orderID string) (service.Order, error) {
	var order service.Order
	err := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE orders SET status = 'CANCELLED', updated_at = now()
			WHERE id = $1 AND user_id = $2 AND status = 'PENDING_PAYMENT'`, orderID, userID)
		if err != nil {
			return err
		}
		if order, err = orderByID(ctx, tx, userID, orderID); err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			if order.Status == service.StatusCancelled {
				return nil
			}
			return service.ErrNotCancellable
		}
		if err := returnStock(ctx, tx, orderID); err != nil {
			return err
		}
		return saveEvent(ctx, tx, events.OrderCancelled, orderID, events.OrderCancelledData{OrderID: orderID, UserID: userID})
	})
	return order, err
}

// ApplyRefund записывает, сколько денег вернули. Отменённый заказ остаётся отменённым.
// Товар на склад не возвращается: деньги возвращают и за бутылки, которые уже уехали.
func (r *Repository) ApplyRefund(ctx context.Context, in service.RefundResult) (bool, error) {
	applied := false
	err := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `INSERT INTO processed_events (event_id) VALUES ($1) ON CONFLICT DO NOTHING`, in.EventID)
		if err != nil || tag.RowsAffected() == 0 {
			return err // ошибка или дубль
		}
		status := service.StatusPartiallyRefunded
		if in.Full {
			status = service.StatusRefunded
		}
		// Сумма только растёт, поэтому запоздалое событие ничего не испортит.
		tag, err = tx.Exec(ctx, `
			UPDATE orders SET refunded_amount = least($2, amount), updated_at = now(),
				status = CASE WHEN status IN ('PAID', 'PARTIALLY_REFUNDED') THEN $3 ELSE status END
			WHERE id = $1 AND refunded_amount < $2`, in.OrderID, in.Total, status)
		applied = err == nil && tag.RowsAffected() == 1
		return err
	})
	return applied && err == nil, err
}
