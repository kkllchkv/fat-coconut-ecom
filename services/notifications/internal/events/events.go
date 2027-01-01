// Package events разбирает сообщения Kafka по схемам из contracts/events.
package events

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/kkllchkv/fat-coconut-ecom/services/notifications/internal/service"
)

const (
	UsersTopic    = "users.events"
	PaymentsTopic = "payments.events"
	DeliveryTopic = "delivery.events"
	DLQTopic      = "notifications.dlq"
)

// ErrSkip значит, что письма по этому событию не будет. Это не ошибка данных.
var ErrSkip = errors.New("событие нам не нужно")

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

// IsUUID проверяет запись UUID, чтобы неверная строка не дошла до базы.
func IsUUID(s string) bool { return uuidPattern.MatchString(s) }

// Parse превращает сообщение в изменение адресата или в новое письмо.
func Parse(value []byte) (service.Event, error) {
	var e struct {
		EventID   string          `json:"event_id"`
		EventType string          `json:"event_type"`
		Version   int             `json:"version"`
		Data      json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(value, &e); err != nil {
		return service.Event{}, fmt.Errorf("не JSON: %w", err)
	}
	if e.EventType == "" {
		return service.Event{}, errors.New("нет event_type")
	}
	kind, known := map[string]service.Kind{
		"user.changed":             "",
		"password_reset.requested": service.PasswordReset,
		"payment.succeeded":        service.PaymentSucceeded,
		"payment.refunded":         service.PaymentRefunded,
		"delivery.started":         service.DeliveryStarted,
		"delivery.completed":       service.DeliveryCompleted,
		"delivery.failed":          service.DeliveryFailed,
	}[e.EventType]
	if !known {
		return service.Event{}, ErrSkip
	}
	if e.Version != 1 {
		return service.Event{}, fmt.Errorf("неподдерживаемая версия %d", e.Version)
	}
	var data struct {
		UserID    string    `json:"user_id"`
		Email     string    `json:"email"`
		Language  string    `json:"language"`
		Token     string    `json:"token"`
		ExpiresAt time.Time `json:"expires_at"`
		OrderID   string    `json:"order_id"`
		Amount    int64     `json:"amount"`
	}
	if err := json.Unmarshal(e.Data, &data); err != nil {
		return service.Event{}, fmt.Errorf("поле data: %w", err)
	}
	isPayment := kind == service.PaymentSucceeded || kind == service.PaymentRefunded
	if isPayment && data.UserID == "" {
		return service.Event{}, ErrSkip // старое событие: тогда user_id ещё не было, и писем тоже
	}
	if !IsUUID(e.EventID) || !IsUUID(data.UserID) {
		return service.Event{}, errors.New("event_id и user_id должны быть UUID")
	}
	event := service.Event{ID: e.EventID, UserID: data.UserID, Kind: kind}
	switch {
	case kind == "":
		if data.Email == "" || !service.KnownLanguage(data.Language) {
			return event, errors.New("нет email или незнакомый язык")
		}
		event.Recipient = &service.Recipient{Email: data.Email, Language: data.Language}
	case kind == service.PasswordReset:
		if data.Token == "" || data.ExpiresAt.IsZero() {
			return event, errors.New("нет token или expires_at")
		}
		event.Data = service.Data{Token: data.Token, ExpiresAt: &data.ExpiresAt}
	case !isPayment:
		if !IsUUID(data.OrderID) {
			return event, errors.New("нужен order_id")
		}
		event.Data = service.Data{OrderID: data.OrderID}
	default:
		if !IsUUID(data.OrderID) || data.Amount <= 0 {
			return event, errors.New("нужны order_id и сумма больше нуля")
		}
		event.Data = service.Data{OrderID: data.OrderID, Amount: data.Amount}
	}
	return event, nil
}
