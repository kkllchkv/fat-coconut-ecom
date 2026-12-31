// Package gateway содержит правила тестового шлюза: сессии, карты и сценарии сбоев.
// Всё хранится в памяти: после перезапуска шлюз начинает с чистого листа.
package gateway

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"
)

type Status string

const (
	StatusOpen      Status = "OPEN"
	StatusSucceeded Status = "SUCCEEDED"
	StatusFailed    Status = "FAILED"
	StatusExpired   Status = "EXPIRED"
)

// Номер карты задаёт результат оплаты. Пустая причина значит успех.
var cards = map[string]string{
	"4242424242424242": "",
	"4000000000000002": "card_declined",
	"4000000000009995": "insufficient_funds",
}

var (
	ErrNotFound    = errors.New("сессия не найдена")
	ErrClosed      = errors.New("сессия уже завершена")
	ErrUnknownCard = errors.New("это не тестовая карта")
)

type NewSession struct {
	PaymentID  string
	UserID     string
	Amount     int64
	Currency   string
	ReturnURL  string
	WebhookURL string
}

type Session struct {
	NewSession
	ID     string
	Status Status
	Reason string
}

// Scenario включает сбои для одного пользователя.
type Scenario struct {
	CreateSession string // ok, timeout, http_500
	Webhook       string // normal, duplicate, delayed, missing
}

var defaultScenario = Scenario{CreateSession: "ok", Webhook: "normal"}

// Webhook это уведомление магазина об итоге оплаты.
type Webhook struct {
	ID        string    `json:"id"`
	Type      string    `json:"type"`
	SessionID string    `json:"session_id"`
	PaymentID string    `json:"payment_id"`
	Reason    *string   `json:"reason"`
	CreatedAt time.Time `json:"created_at"`
}

type Gateway struct {
	mu        sync.Mutex
	sessions  map[string]*Session // по id сессии
	byKey     map[string]*Session // по Idempotency-Key
	scenarios map[string]Scenario // по id пользователя
	send      func(url, mode string, w Webhook)
}

// New принимает функцию, которая доставляет вебхук. Она не должна блокировать.
func New(send func(url, mode string, w Webhook)) *Gateway {
	return &Gateway{
		sessions:  map[string]*Session{},
		byKey:     map[string]*Session{},
		scenarios: map[string]Scenario{},
		send:      send,
	}
}

// Create возвращает прежнюю сессию, если ключ уже встречался.
func (g *Gateway) Create(key string, in NewSession) (s Session, created bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	key = strings.ToLower(key)
	if old, ok := g.byKey[key]; ok {
		return *old, false
	}
	session := &Session{NewSession: in, ID: newID("ses_"), Status: StatusOpen}
	g.sessions[session.ID], g.byKey[key] = session, session
	return *session, true
}

func (g *Gateway) Session(id string) (Session, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	s, ok := g.sessions[id]
	if !ok {
		return Session{}, ErrNotFound
	}
	return *s, nil
}

// Expire закрывает открытую сессию. Завершённая сессия не меняется.
func (g *Gateway) Expire(id string) (Session, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	s, ok := g.sessions[id]
	if !ok {
		return Session{}, ErrNotFound
	}
	if s.Status == StatusOpen {
		s.Status = StatusExpired
	}
	return *s, nil
}

// Pay завершает сессию по номеру карты и отправляет вебхук.
func (g *Gateway) Pay(id, card string) (Session, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	s, ok := g.sessions[id]
	if !ok {
		return Session{}, ErrNotFound
	}
	if s.Status != StatusOpen {
		return *s, ErrClosed
	}
	reason, ok := cards[strings.ReplaceAll(card, " ", "")]
	if !ok {
		return *s, ErrUnknownCard
	}
	w := Webhook{ID: newID("whk_"), SessionID: s.ID, PaymentID: s.PaymentID, CreatedAt: time.Now().UTC()}
	if reason == "" {
		s.Status, w.Type = StatusSucceeded, "session.succeeded"
	} else {
		s.Status, s.Reason = StatusFailed, reason
		w.Type, w.Reason = "session.failed", &reason
	}
	g.send(s.WebhookURL, g.scenario(s.UserID).Webhook, w)
	return *s, nil
}

func (g *Gateway) SetScenario(userID string, s Scenario) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.scenarios[strings.ToLower(userID)] = s
}

func (g *Gateway) Scenario(userID string) Scenario {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.scenario(userID)
}

func (g *Gateway) scenario(userID string) Scenario {
	if s, ok := g.scenarios[strings.ToLower(userID)]; ok {
		return s
	}
	return defaultScenario
}

// newID случайный: чужую страницу оплаты нельзя подобрать.
func newID(prefix string) string {
	b := make([]byte, 12)
	rand.Read(b) // по документации ошибку не возвращает
	return prefix + hex.EncodeToString(b)
}
