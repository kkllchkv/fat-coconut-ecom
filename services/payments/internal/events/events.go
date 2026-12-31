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
	OrdersTopic    = "orders.events"
	OrdersDLQTopic = "orders.events.dlq"
	PaymentsTopic  = "payments.events"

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

type PaymentSucceededData struct {
	OrderID   string `json:"order_id"`
	UserID    string `json:"user_id"`
	PaymentID string `json:"payment_id"`
	Amount    int64  `json:"amount"`
	Currency  string `json:"currency"`
}

type PaymentFailedData struct {
	OrderID   string `json:"order_id"`
	PaymentID string `json:"payment_id"`
	Reason    string `json:"reason"`
}

type PaymentRefundedData struct {
	OrderID       string `json:"order_id"`
	UserID        string `json:"user_id"`
	PaymentID     string `json:"payment_id"`
	RefundID      string `json:"refund_id"`
	Kind          string `json:"kind"`
	Amount        int64  `json:"amount"`
	RefundedTotal int64  `json:"refunded_total"`
	FullyRefunded bool   `json:"fully_refunded"`
	Currency      string `json:"currency"`
}

// Order содержит поля событий о заказе, которые нужны для платежа. Остальные пропускаются.
// У order.cancelled нет суммы и валюты.
type Order struct {
	Type     string `json:"-"`
	EventID  string `json:"-"`
	OrderID  string `json:"order_id"`
	UserID   string `json:"user_id"`
	Amount   *int64 `json:"amount"`
	Currency string `json:"currency"`
	Language string `json:"language"` // в старых событиях пусто
}

// ErrUnknownType значит, что событие нас не касается. Это не ошибка данных.
var ErrUnknownType = errors.New("неизвестный тип события")

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

// IsUUID проверяет запись UUID, чтобы неверная строка не дошла до базы.
func IsUUID(s string) bool { return uuidPattern.MatchString(s) }

func ParseOrder(value []byte) (Order, error) {
	var e Envelope
	if err := json.Unmarshal(value, &e); err != nil {
		return Order{}, fmt.Errorf("не JSON: %w", err)
	}
	if e.EventType == "" {
		return Order{}, errors.New("нет event_type")
	}
	if e.EventType != OrderCreated && e.EventType != OrderCancelled {
		return Order{}, ErrUnknownType
	}
	if e.Version != 1 {
		return Order{}, fmt.Errorf("неподдерживаемая версия %d", e.Version)
	}
	var order Order
	if err := json.Unmarshal(e.Data, &order); err != nil {
		return Order{}, fmt.Errorf("поле data: %w", err)
	}
	if !IsUUID(e.EventID) || !IsUUID(order.OrderID) || !IsUUID(order.UserID) {
		return Order{}, errors.New("event_id, order_id и user_id должны быть UUID")
	}
	if e.EventType == OrderCreated && (order.Amount == nil || *order.Amount < 0 || order.Currency != "RUB") {
		return Order{}, errors.New("неверные amount или currency")
	}
	if order.Language != "vi" {
		order.Language = "en"
	}
	order.EventID, order.Type = e.EventID, e.EventType
	return order, nil
}
