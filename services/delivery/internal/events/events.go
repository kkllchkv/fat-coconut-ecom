// Package events читает и пишет сообщения Kafka по схемам из contracts/events.
package events

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/kkllchkv/fat-coconut-ecom/services/delivery/internal/service"
)

const (
	PaymentsTopic = "payments.events"
	DeliveryTopic = "delivery.events"
	DLQTopic      = "delivery.dlq"
)

// ErrSkip значит, что доставку это событие не касается. Это не ошибка данных.
var ErrSkip = errors.New("событие нам не нужно")

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

// IsUUID проверяет запись UUID, чтобы неверная строка не дошла до базы.
func IsUUID(s string) bool { return uuidPattern.MatchString(s) }

// Payment это событие об оплате или, если Refunded, о полном возврате.
type Payment struct {
	EventID  string
	OrderID  string
	UserID   string
	Refunded bool
}

func Parse(value []byte) (Payment, error) {
	var e struct {
		EventID   string          `json:"event_id"`
		EventType string          `json:"event_type"`
		Version   int             `json:"version"`
		Data      json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(value, &e); err != nil {
		return Payment{}, fmt.Errorf("не JSON: %w", err)
	}
	switch e.EventType {
	case "":
		return Payment{}, errors.New("нет event_type")
	case "payment.succeeded", "payment.refunded":
	default:
		return Payment{}, ErrSkip
	}
	if e.Version != 1 {
		return Payment{}, fmt.Errorf("неподдерживаемая версия %d", e.Version)
	}
	var data struct {
		OrderID string `json:"order_id"`
		UserID  string `json:"user_id"`
		Full    bool   `json:"fully_refunded"`
	}
	if err := json.Unmarshal(e.Data, &data); err != nil {
		return Payment{}, fmt.Errorf("поле data: %w", err)
	}
	if !IsUUID(e.EventID) || !IsUUID(data.OrderID) {
		return Payment{}, errors.New("event_id и order_id должны быть UUID")
	}
	p := Payment{EventID: e.EventID, OrderID: data.OrderID, UserID: data.UserID, Refunded: e.EventType == "payment.refunded"}
	switch {
	case p.Refunded && !data.Full:
		return p, ErrSkip // часть денег вернули, заказ всё равно везём
	case !p.Refunded && p.UserID == "":
		return p, ErrSkip // старое событие: тогда user_id ещё не было, и доставки тоже
	case !p.Refunded && !IsUUID(p.UserID):
		return p, errors.New("user_id должен быть UUID")
	}
	return p, nil
}

// Encode собирает событие без event_id: его добавит база при записи в outbox.
func Encode(event service.Event, d service.Delivery) ([]byte, error) {
	data := map[string]any{"delivery_id": d.ID, "order_id": d.OrderID, "user_id": d.UserID}
	switch event {
	case service.Completed:
		data["delivered_at"] = d.DeliveredAt.UTC()
	case service.Failed:
		data["reason"] = *d.FailureReason
	}
	return json.Marshal(map[string]any{"event_type": event, "version": 1, "occurred_at": time.Now().UTC(), "data": data})
}
