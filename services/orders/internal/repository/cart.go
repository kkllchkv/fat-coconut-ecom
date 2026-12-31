package repository

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/kkllchkv/fat-coconut-ecom/services/orders/internal/service"
)

// Подарочные наборы и промокоды.

const promoColumns = `code, percent, fixed_amount, min_amount, max_uses, used, once_per_customer, starts_at, ends_at, created_at`

func (r *Repository) PromoCode(ctx context.Context, code string) (service.PromoCode, error) {
	return scanPromo(r.db.QueryRow(ctx, `SELECT `+promoColumns+` FROM promo_codes WHERE code = $1`, code))
}

func scanPromo(row pgx.Row) (service.PromoCode, error) {
	var p service.PromoCode
	err := row.Scan(&p.Code, &p.Percent, &p.FixedAmount, &p.MinAmount, &p.MaxUses, &p.Used,
		&p.OncePerCustomer, &p.StartsAt, &p.EndsAt, &p.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, service.PromoError{Reason: service.PromoUnknown}
	}
	return p, err
}

// takePromo занимает одно применение и возвращает скидку. Строка промокода блокируется,
// поэтому одновременные заказы проверяют её по очереди и лишний увидит, что код кончился.
func takePromo(ctx context.Context, tx pgx.Tx, code, userID string, subtotal int64) (int64, error) {
	promo, err := scanPromo(tx.QueryRow(ctx, `SELECT `+promoColumns+` FROM promo_codes WHERE code = $1 FOR UPDATE`, code))
	if err != nil {
		return 0, err
	}
	discount, err := promo.Discount(subtotal, time.Now())
	if err != nil {
		return 0, err
	}
	if promo.OncePerCustomer {
		var used bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM orders WHERE promo_code = $1 AND user_id = $2 AND NOT promo_released)`,
			code, userID).Scan(&used); err != nil {
			return 0, err
		}
		if used {
			return 0, service.PromoError{Reason: service.PromoAlreadyUsed}
		}
	}
	_, err = tx.Exec(ctx, `UPDATE promo_codes SET used = used + 1 WHERE code = $1`, code)
	return discount, err
}

// releasePromo освобождает применение, если заказ не состоялся. Второй вызов ничего не делает.
func releasePromo(ctx context.Context, tx pgx.Tx, orderID string) error {
	_, err := tx.Exec(ctx, `
		WITH released AS (
			UPDATE orders SET promo_released = true
			WHERE id = $1 AND promo_code IS NOT NULL AND NOT promo_released RETURNING promo_code
		)
		UPDATE promo_codes SET used = used - 1 FROM released WHERE code = released.promo_code`, orderID)
	return err
}

func saveGiftBoxes(ctx context.Context, tx pgx.Tx, orderID string, boxes []service.GiftBox) error {
	for _, box := range boxes {
		var id int64
		if err := tx.QueryRow(ctx, `
			INSERT INTO gift_boxes (order_id, size, price, message) VALUES ($1, $2, $3, $4) RETURNING id`,
			orderID, box.Size, box.Price, box.Message).Scan(&id); err != nil {
			return err
		}
		for slot, item := range box.Items {
			if _, err := tx.Exec(ctx, `
				INSERT INTO gift_box_items (box_id, slot, product_id, name, price) VALUES ($1, $2, $3, $4, $5)`,
				id, slot, item.ProductID, item.Name, item.Price); err != nil {
				return err
			}
		}
	}
	return nil
}

// loadGiftBoxes дочитывает наборы одним запросом на все заказы.
func loadGiftBoxes(ctx context.Context, db querier, orders []service.Order, index map[string]int, ids []string) error {
	rows, err := db.Query(ctx, `
		SELECT b.order_id::text, b.size, b.price, b.message, i.slot, i.product_id, i.name, i.price
		FROM gift_boxes b JOIN gift_box_items i ON i.box_id = b.id
		WHERE b.order_id = ANY($1::uuid[]) ORDER BY b.id, i.slot`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var orderID string
		var slot int
		var box service.GiftBox
		var item service.GiftBoxItem
		if err := rows.Scan(&orderID, &box.Size, &box.Price, &box.Message, &slot, &item.ProductID, &item.Name, &item.Price); err != nil {
			return err
		}
		order := &orders[index[orderID]]
		if slot == 0 { // началась следующая коробка
			order.GiftBoxes = append(order.GiftBoxes, box)
		}
		last := &order.GiftBoxes[len(order.GiftBoxes)-1]
		last.Items = append(last.Items, item)
	}
	return rows.Err()
}
