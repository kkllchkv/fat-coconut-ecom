// Package live сообщает об изменениях заказа через Redis Pub/Sub. Покупатель подключён
// к одной копии сервиса, а изменить заказ могла другая, поэтому памяти процесса мало.
package live

import (
	"context"
	"log/slog"
	"time"

	"github.com/redis/go-redis/v9"
)

// Что изменилось. Само состояние в канал не кладём: получатель прочитает свежее.
const (
	OrderChanged   = "order"
	PaymentChanged = "payment" // пишет сервис payments
)

type Bus struct {
	redis *redis.Client
}

func NewBus(client *redis.Client) *Bus { return &Bus{redis: client} }

func channel(orderID string) string { return "order:" + orderID }

// OrderChanged не возвращает ошибку: заказ уже сохранён, а покупатель увидит его при опросе.
func (b *Bus) OrderChanged(ctx context.Context, orderID string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer cancel()
	if err := b.redis.Publish(ctx, channel(orderID), OrderChanged).Err(); err != nil {
		slog.WarnContext(ctx, "redis: изменение заказа не разослано", "order_id", orderID, "error", err)
	}
}

// Subscribe подписывается на заказ. Канал закроется вместе с ctx или при потере Redis.
func (b *Bus) Subscribe(ctx context.Context, orderID string) (<-chan string, error) {
	sub := b.redis.Subscribe(ctx, channel(orderID))
	// Receive ждёт подтверждения: с этого момента сообщения не теряются.
	if _, err := sub.Receive(ctx); err != nil {
		sub.Close()
		return nil, err
	}
	out := make(chan string, 16)
	go func() {
		defer close(out)
		defer sub.Close()
		for {
			message, err := sub.ReceiveMessage(ctx)
			if err != nil {
				return
			}
			select {
			case out <- message.Payload:
			case <-ctx.Done():
				return
			}
		}
	}()
	return out, nil
}
