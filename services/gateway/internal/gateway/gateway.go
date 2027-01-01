// Package gateway содержит правила тестового шлюза: сессии, карты, возвраты и сценарии сбоев.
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
	StatusOpen       Status = "OPEN"
	StatusProcessing Status = "PROCESSING" // банк ещё не ответил
	StatusSucceeded  Status = "SUCCEEDED"
	StatusFailed     Status = "FAILED"
	StatusExpired    Status = "EXPIRED"
)

const (
	reasonDeclined   = "card_declined"
	reasonAuthFailed = "authentication_failed"

	threeDSCard     = "4000002760003184"
	threeDSCode     = "1234"
	threeDSAttempts = 3
)

// Номер карты задаёт результат оплаты. Пустая причина значит успех.
var cards = map[string]string{
	"4242424242424242": "",
	"4000000000000002": reasonDeclined,
	"4000000000009995": "insufficient_funds",
}

var (
	ErrNotFound      = errors.New("сессия не найдена")
	ErrClosed        = errors.New("сессия уже завершена")
	ErrUnknownCard   = errors.New("это не тестовая карта")
	ErrWrongCode     = errors.New("неверный код подтверждения")
	ErrNotProcessing = errors.New("операция не ждёт банк")
)

type NewSession struct {
	PaymentID  string
	UserID     string
	Amount     int64
	Currency   string
	Language   string // язык страницы оплаты
	ReturnURL  string
	WebhookURL string
	Trace      string // путь запроса магазина, вебхук его продолжит
}

type Session struct {
	NewSession
	ID         string
	Status     Status
	Reason     string
	Captured   int64 // списано, только в SUCCEEDED
	FinishedAt time.Time

	ThreeDS   bool // ждём код подтверждения от покупателя
	CodesLeft int
}

// Scenario включает сбои для одного пользователя.
type Scenario struct {
	CreateSession string // ok, timeout, http_500
	Webhook       string // normal, duplicate, delayed, missing, out_of_order
	Payment       string // normal, stuck, late_success, wrong_amount
	Refund        string // ok, timeout, http_500, pending, failed
	Registry      string // ok, missing, wrong_amount, wrong_status, extra
}

var DefaultScenario = Scenario{CreateSession: "ok", Webhook: "normal", Payment: "normal", Refund: "ok", Registry: "ok"}

// Webhook это уведомление магазина об итоге оплаты.
type Webhook struct {
	ID        string    `json:"id"`
	Type      string    `json:"type"`
	SessionID string    `json:"session_id"`
	PaymentID string    `json:"payment_id"`
	Captured  *int64    `json:"captured_amount"`
	Reason    *string   `json:"reason"`
	CreatedAt time.Time `json:"created_at"`

	Trace string `json:"-"`
}

type Gateway struct {
	mu           sync.Mutex
	startedAt    time.Time
	lateDelay    time.Duration
	sessions     map[string]*Session // по id сессии
	byKey        map[string]*Session // по Idempotency-Key
	refunds      map[string]*Refund  // по id возврата
	refundsByKey map[string]*Refund
	scenarios    map[string]Scenario // по id пользователя
	send         func(url, mode string, w Webhook)
}

// New принимает функцию, которая доставляет вебхук. Она не должна блокировать.
// lateDelay это время, через которое сценарий late_success меняет отказ на успех.
func New(lateDelay time.Duration, send func(url, mode string, w Webhook)) *Gateway {
	return &Gateway{
		startedAt:    time.Now().UTC(),
		lateDelay:    lateDelay,
		sessions:     map[string]*Session{},
		byKey:        map[string]*Session{},
		refunds:      map[string]*Refund{},
		refundsByKey: map[string]*Refund{},
		scenarios:    map[string]Scenario{},
		send:         send,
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

// Expire закрывает открытую сессию. Если банк уже думает или ответил, сессия не меняется.
func (g *Gateway) Expire(id string) (Session, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	s, ok := g.sessions[id]
	if !ok {
		return Session{}, ErrNotFound
	}
	if s.Status == StatusOpen {
		s.Status, s.ThreeDS = StatusExpired, false
	}
	return *s, nil
}

// Pay принимает номер карты. Карта с подтверждением оставляет сессию открытой и ждёт Confirm.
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
	card = strings.ReplaceAll(card, " ", "")
	if card == threeDSCard {
		if !s.ThreeDS { // повторная отправка карты не даёт новых попыток ввести код
			s.ThreeDS, s.CodesLeft = true, threeDSAttempts
		}
		return *s, nil
	}
	reason, ok := cards[card]
	if !ok {
		return *s, ErrUnknownCard
	}
	g.settle(s, reason)
	return *s, nil
}

// Confirm проверяет код подтверждения. После трёх неверных кодов оплата отклоняется.
func (g *Gateway) Confirm(id, code string) (Session, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	s, ok := g.sessions[id]
	if !ok || s.Status != StatusOpen || !s.ThreeDS {
		return Session{}, ErrNotFound
	}
	if strings.TrimSpace(code) == threeDSCode {
		g.settle(s, "")
		return *s, nil
	}
	s.CodesLeft--
	if s.CodesLeft > 0 {
		return *s, ErrWrongCode
	}
	g.settle(s, reasonAuthFailed)
	return *s, nil
}

// Complete отвечает за банк по сессии, которая зависла в PROCESSING.
func (g *Gateway) Complete(id string, succeeded bool) (Session, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	s, ok := g.sessions[id]
	if !ok {
		return Session{}, ErrNotFound
	}
	if s.Status != StatusProcessing {
		return *s, ErrNotProcessing
	}
	if succeeded {
		g.succeed(s, s.Amount)
	} else {
		g.fail(s, reasonDeclined)
	}
	return *s, nil
}

// settle применяет решение по карте с учётом сценария пользователя.
func (g *Gateway) settle(s *Session, reason string) {
	s.ThreeDS = false
	scenario := g.scenario(s.UserID).Payment
	switch {
	case reason != "":
		g.fail(s, reason)
		if scenario == "late_success" {
			time.AfterFunc(g.lateDelay, func() {
				g.mu.Lock()
				defer g.mu.Unlock()
				g.succeed(s, s.Amount)
			})
		}
	case scenario == "stuck":
		s.Status, s.FinishedAt = StatusProcessing, time.Now().UTC()
		g.notify(s, "session.processing")
	case scenario == "wrong_amount":
		g.succeed(s, max(s.Amount-100, 1))
	default:
		g.succeed(s, s.Amount)
	}
}

func (g *Gateway) succeed(s *Session, captured int64) {
	s.Status, s.Reason, s.Captured, s.FinishedAt = StatusSucceeded, "", captured, time.Now().UTC()
	g.notify(s, "session.succeeded")
}

func (g *Gateway) fail(s *Session, reason string) {
	s.Status, s.Reason, s.FinishedAt = StatusFailed, reason, time.Now().UTC()
	g.notify(s, "session.failed")
}

func (g *Gateway) notify(s *Session, kind string) {
	w := Webhook{ID: newID("whk_"), Type: kind, SessionID: s.ID, PaymentID: s.PaymentID, CreatedAt: s.FinishedAt, Trace: s.Trace}
	switch s.Status {
	case StatusSucceeded:
		captured := s.Captured
		w.Captured = &captured
	case StatusFailed:
		reason := s.Reason
		w.Reason = &reason
	}
	g.send(s.WebhookURL, g.scenario(s.UserID).Webhook, w)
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
	return DefaultScenario
}

// newID случайный: чужую страницу оплаты нельзя подобрать.
func newID(prefix string) string {
	b := make([]byte, 12)
	rand.Read(b) // по документации ошибку не возвращает
	return prefix + hex.EncodeToString(b)
}
