// Package live сообщает об изменениях платежа через Redis Pub/Sub. Канал слушает orders:
// он держит соединение с покупателем и подскажет странице перечитать платёж.
package live

import (
	"context"
	"log/slog"
	"time"

	"github.com/redis/go-redis/v9"
)

type Bus struct {
	redis *redis.Client
}

func NewBus(client *redis.Client) *Bus { return &Bus{redis: client} }

// PaymentChanged не возвращает ошибку: платёж уже сохранён, а покупатель увидит его при опросе.
func (b *Bus) PaymentChanged(ctx context.Context, orderID string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer cancel()
	if err := b.redis.Publish(ctx, "order:"+orderID, "payment").Err(); err != nil {
		slog.WarnContext(ctx, "redis: изменение платежа не разослано", "order_id", orderID, "error", err)
	}
}
