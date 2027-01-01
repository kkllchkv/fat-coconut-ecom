// Package live рассылает изменения доставки через Redis Pub/Sub. Покупатель подключён к одной
// копии сервиса, а курьер мог сообщить координаты другой, поэтому памяти процесса мало.
package live

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/kkllchkv/fat-coconut-ecom/services/delivery/internal/service"
)

// Message это либо новые координаты, либо просьба перечитать доставку, если Location пустой.
type Message struct {
	Location *service.Location `json:"location,omitempty"`
}

type Bus struct {
	redis *redis.Client
}

func NewBus(client *redis.Client) *Bus { return &Bus{redis: client} }

func channel(deliveryID string) string { return "delivery:" + deliveryID }

func (b *Bus) Changed(ctx context.Context, deliveryID string) { b.publish(ctx, deliveryID, Message{}) }

func (b *Bus) Moved(ctx context.Context, deliveryID string, l service.Location) {
	b.publish(ctx, deliveryID, Message{Location: &l})
}

// publish не возвращает ошибку: всё уже сохранено, а покупатель увидит изменения при опросе.
func (b *Bus) publish(ctx context.Context, deliveryID string, m Message) {
	raw, err := json.Marshal(m)
	if err != nil {
		panic(err) // структура выше всегда превращается в JSON
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer cancel()
	if err := b.redis.Publish(ctx, channel(deliveryID), raw).Err(); err != nil {
		slog.WarnContext(ctx, "redis: изменение доставки не разослано", "delivery_id", deliveryID, "error", err)
	}
}

// Subscribe подписывается на доставку. Канал закроется вместе с ctx или при потере Redis.
func (b *Bus) Subscribe(ctx context.Context, deliveryID string) (<-chan Message, error) {
	sub := b.redis.Subscribe(ctx, channel(deliveryID))
	// Receive ждёт подтверждения: с этого момента сообщения не теряются.
	if _, err := sub.Receive(ctx); err != nil {
		sub.Close()
		return nil, err
	}
	out := make(chan Message, 16)
	go func() {
		defer close(out)
		defer sub.Close()
		for {
			raw, err := sub.ReceiveMessage(ctx)
			if err != nil {
				return
			}
			var m Message
			if json.Unmarshal([]byte(raw.Payload), &m) != nil {
				continue
			}
			select {
			case out <- m:
			case <-ctx.Done():
				return
			}
		}
	}()
	return out, nil
}
