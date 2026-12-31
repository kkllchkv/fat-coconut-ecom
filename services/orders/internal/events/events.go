// Package events описывает сообщения Kafka по схемам из contracts/events.
package events

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"
)

const (
	OrdersTopic      = "orders.events"
	PaymentsTopic    = "payments.events"
	PaymentsDLQTopic = "payments.events.dlq"

	OrderCreated     = "order.created"
	OrderCancelled   = "order.cancelled"
	PaymentSucceeded = "payment.succeeded"
	PaymentFailed    = "payment.failed"
	PaymentRefunded  = "payment.refunded"
)

// Envelope это общая обёртка всех событий.
type Envelope struct {
	EventID    string          `json:"event_id"`
	EventType  string          `json:"event_type"`
	Version    int             `json:"version"`
	OccurredAt time.Time       `json:"occurred_at"`
	Data       json.RawMessage `json:"data"`
}

type OrderCreatedData struct {
	OrderID  string      `json:"order_id"`
	UserID   string      `json:"user_id"`
	Amount   int64       `json:"amount"`
	Currency string      `json:"currency"`
	Language string      `json:"language"`
	Items    []OrderItem `json:"items"` // все бутылки, в том числе из наборов

	GiftBoxesAmount int64 `json:"gift_boxes_amount"`
	DiscountAmount  int64 `json:"discount_amount"`
}

type OrderItem struct {
	ProductID int   `json:"product_id"`
	Quantity  int   `json:"quantity"`
	Price     int64 `json:"price"`
}

type OrderCancelledData struct {
	OrderID string `json:"order_id"`
	UserID  string `json:"user_id"`
}

// Payment содержит поля, которые нужны orders. Остальные поля события пропускаются.
type Payment struct {
	EventID string
	Type    string
	OrderID string
	// Только у payment.refunded.
	RefundedTotal int64
	FullyRefunded bool
}

// ErrUnknownType значит, что событие нас не касается. Это не ошибка данных.
var ErrUnknownType = errors.New("неизвестный тип события")

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

// IsUUID проверяет запись UUID, чтобы неверная строка не дошла до базы.
func IsUUID(s string) bool { return uuidPattern.MatchString(s) }

func ParsePayment(value []byte) (Payment, error) {
	var e Envelope
	if err := json.Unmarshal(value, &e); err != nil {
		return Payment{}, fmt.Errorf("не JSON: %w", err)
	}
	if e.EventType == "" {
		return Payment{}, errors.New("нет event_type")
	}
	if e.EventType != PaymentSucceeded && e.EventType != PaymentFailed && e.EventType != PaymentRefunded {
		return Payment{}, ErrUnknownType
	}
	if e.Version != 1 {
		return Payment{}, fmt.Errorf("неподдерживаемая версия %d", e.Version)
	}
	var data struct {
		OrderID       string `json:"order_id"`
		RefundedTotal *int64 `json:"refunded_total"`
		FullyRefunded bool   `json:"fully_refunded"`
	}
	if err := json.Unmarshal(e.Data, &data); err != nil {
		return Payment{}, fmt.Errorf("поле data: %w", err)
	}
	if !IsUUID(e.EventID) || !IsUUID(data.OrderID) {
		return Payment{}, errors.New("event_id и order_id должны быть UUID")
	}
	payment := Payment{EventID: e.EventID, Type: e.EventType, OrderID: data.OrderID, FullyRefunded: data.FullyRefunded}
	if e.EventType == PaymentRefunded {
		if data.RefundedTotal == nil || *data.RefundedTotal < 0 {
			return Payment{}, errors.New("неверное refunded_total")
		}
		payment.RefundedTotal = *data.RefundedTotal
	}
	return payment, nil
}
