// Package events описывает сообщения Kafka по схемам из contracts/events.
package events

import (
	"encoding/json"
	"time"
)

const (
	UsersTopic = "users.events"

	UserChanged            = "user.changed"
	PasswordResetRequested = "password_reset.requested"
)

// Envelope это общая обёртка всех событий.
type Envelope struct {
	EventID    string          `json:"event_id"`
	EventType  string          `json:"event_type"`
	Version    int             `json:"version"`
	OccurredAt time.Time       `json:"occurred_at"`
	Data       json.RawMessage `json:"data"`
}

type UserChangedData struct {
	UserID   string `json:"user_id"`
	Email    string `json:"email"`
	Language string `json:"language"`
}

type PasswordResetData struct {
	UserID    string    `json:"user_id"`
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}
