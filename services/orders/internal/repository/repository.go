// Package repository хранит каталог и заказы в PostgreSQL. Весь SQL заказов находится здесь.
package repository

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/text/unicode/norm"

	"github.com/kkllchkv/fat-coconut-ecom/services/orders/internal/events"
	"github.com/kkllchkv/fat-coconut-ecom/services/orders/internal/service"
	"github.com/kkllchkv/fat-coconut-ecom/services/orders/internal/tracing"
)

type Repository struct {
	db *pgxpool.Pool
}

func New(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

const productColumns = `id, name, description, kind, volume_ml, price, currency, available, image_url,
	round(rating_sum::numeric / nullif(reviews_count, 0), 1)::float8, reviews_count`

// inLanguage подставляет вместо products товары с переводом. Чего нет в переводе, остаётся английским.
// parameter это номер параметра запроса с языком, например $2.
func inLanguage(parameter string) string {
	return `(
		SELECT p.id, coalesce(t.name, p.name) AS name, coalesce(t.description, p.description) AS description, p.name AS english_name,
			kind, volume_ml, price, currency, available, image_url, rating_sum, reviews_count
		FROM products p LEFT JOIN product_translations t ON t.product_id = p.id AND t.language = ` + parameter + `
	) AS products`
}

// matches отбирает товары по всем фильтрам, кроме цены. Пустой список слов подходит всем.
// Слова сравниваются без регистра и диакритики.
const matches = `
	(SELECT coalesce(bool_and(unaccent(lower(concat_ws(' ', name, description, english_name))) LIKE '%' || unaccent(word) || '%'), true)
	 FROM unnest($1::text[]) AS word)
	AND (cardinality($2::text[]) = 0 OR kind = ANY($2))
	AND (NOT $3 OR available > 0)`

const inPriceRange = ` price >= coalesce($4::bigint, 0) AND ($5::bigint IS NULL OR price <= $5) `

var productOrder = map[string]string{
	"":           `(SELECT coalesce(bool_and(unaccent(lower(name || ' ' || english_name)) LIKE '%' || unaccent(word) || '%'), true) FROM unnest($1::text[]) AS word) DESC, id`,
	"price_asc":  `price, id`,
	"price_desc": `price DESC, id`,
	"name":       `name, id`,
}

func (r *Repository) Products(ctx context.Context, f service.ProductFilter) (service.ProductPage, error) {
	var page service.ProductPage
	words := make([]string, len(f.Words))
	for i, word := range f.Words {
		words[i] = likeEscaper.Replace(strings.ToLower(norm.NFC.String(word))) // буква с диакритикой может прийти двумя символами
	}
	filters := []any{words, append([]string{}, f.Kinds...), f.InStock, f.MinPrice, f.MaxPrice, f.Language}
	var low, high *int64
	if err := r.db.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE `+inPriceRange+`), min(price), max(price)
		FROM `+inLanguage("$6")+` WHERE `+matches, filters...).Scan(&page.Total, &low, &high); err != nil {
		return page, err
	}
	if low != nil {
		page.Prices = &service.PriceRange{Min: *low, Max: *high}
	}
	rows, err := r.db.Query(ctx, `
		SELECT `+productColumns+` FROM `+inLanguage("$6")+` WHERE `+matches+` AND `+inPriceRange+`
		ORDER BY `+productOrder[f.Sort]+` LIMIT $7 OFFSET $8`, append(filters, f.Limit, f.Offset)...)
	if err != nil {
		return page, err
	}
	page.Items, err = pgx.CollectRows(rows, collectProduct)
	return page, err
}

// likeEscaper: % и _ в запросе покупателя это обычные символы, а не шаблон.
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

func (r *Repository) ProductsByID(ctx context.Context, ids []int, language string) (map[int]service.Product, error) {
	rows, err := r.db.Query(ctx, `SELECT `+productColumns+` FROM `+inLanguage("$2")+` WHERE id = ANY($1)`, ids, language)
	if err != nil {
		return nil, err
	}
	products, err := pgx.CollectRows(rows, collectProduct)
	byID := make(map[int]service.Product, len(products))
	for _, p := range products {
		byID[p.ID] = p
	}
	return byID, err
}

func collectProduct(row pgx.CollectableRow) (service.Product, error) { return scanProduct(row) }

func (r *Repository) Product(ctx context.Context, id int, language string) (service.Product, error) {
	p, err := scanProduct(r.db.QueryRow(ctx, `SELECT `+productColumns+` FROM `+inLanguage("$2")+` WHERE id = $1`, id, language))
	if errors.Is(err, pgx.ErrNoRows) {
		return p, service.ErrProductNotFound
	}
	return p, err
}

func scanProduct(row pgx.Row) (service.Product, error) {
	var p service.Product
	err := row.Scan(productFields(&p)...)
	return p, err
}

// productFields идёт в том же порядке, что и productColumns.
func productFields(p *service.Product) []any {
	return []any{&p.ID, &p.Name, &p.Description, &p.Kind, &p.VolumeML, &p.Price, &p.Currency, &p.Available, &p.ImageURL,
		&p.Rating, &p.ReviewsCount}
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

		bottles, currency, err := reserve(ctx, tx, in.Cart.Bottles(), in.Language)
		if err != nil {
			return err
		}
		order = priceOrder(in, bottles)
		order.Currency = currency
		if in.Cart.PromoCode != "" {
			order.PromoCode = &in.Cart.PromoCode
			if order.Discount, err = takePromo(ctx, tx, in.Cart.PromoCode, in.UserID, order.Subtotal); err != nil {
				return err
			}
		}
		order.Amount = order.Subtotal - order.Discount
		if want := in.Cart.ExpectedAmount; want != nil && *want != order.Amount {
			return service.PriceChangedError{Amount: order.Amount} // резерв отменится вместе с транзакцией
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO orders (user_id, subtotal, discount_amount, promo_code, amount, currency, idempotency_key, request_hash, language)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			RETURNING id::text, status, created_at, updated_at`,
			in.UserID, order.Subtotal, order.Discount, order.PromoCode, order.Amount, currency, in.IdempotencyKey, in.RequestHash, in.Language,
		).Scan(&order.ID, &order.Status, &order.CreatedAt, &order.UpdatedAt); err != nil {
			return err
		}
		for _, item := range order.Items {
			if _, err := tx.Exec(ctx, `
				INSERT INTO order_items (order_id, product_id, name, quantity, price)
				VALUES ($1, $2, $3, $4, $5)`, order.ID, item.ProductID, item.Name, item.Quantity, item.Price); err != nil {
				return err
			}
		}
		if err := saveGiftBoxes(ctx, tx, order.ID, order.GiftBoxes); err != nil {
			return err
		}
		created = true
		return saveOrderCreated(ctx, tx, order, bottles, in.Language)
	})
	if err != nil {
		return service.Order{}, false, err
	}
	return order, created, nil
}

// priceOrder раскладывает зарезервированные бутылки по товарам и наборам и считает сумму до скидки.
func priceOrder(in service.NewOrder, bottles []service.OrderItem) service.Order {
	byID := map[int]service.OrderItem{}
	for _, b := range bottles {
		byID[b.ProductID] = b
	}
	order := service.Order{UserID: in.UserID}
	for _, want := range in.Cart.Items {
		item := byID[want.ProductID]
		item.Quantity = want.Quantity
		order.Items = append(order.Items, item)
		order.Subtotal += item.Price * int64(item.Quantity)
	}
	for _, want := range in.Cart.GiftBoxes {
		box := service.GiftBox{Size: want.Size, Price: service.BoxPrice(want.Size), Message: want.Message}
		order.Subtotal += box.Price
		for _, id := range want.ProductIDs {
			bottle := byID[id]
			box.Items = append(box.Items, service.GiftBoxItem{ProductID: id, Name: bottle.Name, Price: bottle.Price})
			order.Subtotal += bottle.Price
		}
		order.GiftBoxes = append(order.GiftBoxes, box)
	}
	return order
}

// reserve уменьшает остатки. Условие available >= $2 не даёт продать больше, чем есть,
// даже если два покупателя заказывают последний товар одновременно.
func reserve(ctx context.Context, tx pgx.Tx, requested []service.RequestedItem, language string) ([]service.OrderItem, string, error) {
	var items []service.OrderItem
	var currency string
	for _, want := range requested {
		item := service.OrderItem{ProductID: want.ProductID, Quantity: want.Quantity}
		err := tx.QueryRow(ctx, `
			UPDATE products SET available = available - $2
			WHERE id = $1 AND available >= $2
			RETURNING coalesce((SELECT name FROM product_translations WHERE product_id = products.id AND language = $3), name), price, currency`,
			want.ProductID, want.Quantity, language).Scan(&item.Name, &item.Price, &currency)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, "", missingOrOutOfStock(ctx, tx, want.ProductID)
		}
		if err != nil {
			return nil, "", err
		}
		items = append(items, item)
	}
	return items, currency, nil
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

func saveOrderCreated(ctx context.Context, tx pgx.Tx, order service.Order, bottles []service.OrderItem, language string) error {
	data := events.OrderCreatedData{
		OrderID: order.ID, UserID: order.UserID, Amount: order.Amount, Currency: order.Currency, DiscountAmount: order.Discount, Language: language,
	}
	for _, box := range order.GiftBoxes {
		data.GiftBoxesAmount += box.Price
	}
	for _, i := range bottles {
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
	_, err = tx.Exec(ctx, `INSERT INTO outbox (topic, key, payload, trace) VALUES ($1, $2, $3, $4)`,
		events.OrdersTopic, orderID, payload, tracing.Carry(ctx))
	return err
}

const orderColumns = `id::text, user_id::text, status, subtotal, discount_amount, promo_code, amount, refunded_amount, currency, created_at, updated_at`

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
	err := row.Scan(orderFields(&o)...)
	return o, err
}

// orderFields идёт в том же порядке, что и orderColumns.
func orderFields(o *service.Order) []any {
	return []any{&o.ID, &o.UserID, &o.Status, &o.Subtotal, &o.Discount, &o.PromoCode, &o.Amount, &o.Refunded, &o.Currency, &o.CreatedAt, &o.UpdatedAt}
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
	if err := rows.Err(); err != nil {
		return err
	}
	return loadGiftBoxes(ctx, db, orders, index, ids)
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
		return release(ctx, tx, p.OrderID)
	})
	return applied && err == nil, err
}

// release возвращает на склад бутылки заказа, в том числе из наборов, и освобождает промокод.
// Товары блокируются по возрастанию id, в том же порядке, что и в reserve.
func release(ctx context.Context, tx pgx.Tx, orderID string) error {
	if _, err := tx.Exec(ctx, `
		WITH bottles AS (
			SELECT product_id, sum(quantity) AS quantity FROM (
				SELECT product_id, quantity FROM order_items WHERE order_id = $1
				UNION ALL
				SELECT i.product_id, 1 FROM gift_box_items i JOIN gift_boxes b ON b.id = i.box_id WHERE b.order_id = $1
			) AS every_bottle GROUP BY product_id
		), locked AS (
			SELECT p.id, bottles.quantity FROM products p
			JOIN bottles ON bottles.product_id = p.id ORDER BY p.id FOR UPDATE OF p
		)
		UPDATE products SET available = available + locked.quantity
		FROM locked WHERE products.id = locked.id`, orderID); err != nil {
		return err
	}
	return releasePromo(ctx, tx, orderID)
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
		if err := release(ctx, tx, orderID); err != nil {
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
