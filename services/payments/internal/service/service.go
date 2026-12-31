// Package service содержит правила оплаты: открыть сессию в шлюзе, принять итог, не ждать вечно.
// Про HTTP, SQL и Kafka этот слой ничего не знает.
package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
)

type Status string

const (
	StatusCreated   Status = "CREATED" // сессии в шлюзе ещё нет
	StatusPending   Status = "PENDING" // сессия открыта, ждём покупателя
	StatusSucceeded Status = "SUCCEEDED"
	StatusFailed    Status = "FAILED"
)

const (
	ReasonExpired            = "expired"
	ReasonGatewayUnavailable = "gateway_unavailable"
)

var (
	ErrPaymentNotFound = errors.New("платёж не найден")
	ErrSessionNotFound = errors.New("шлюз не знает такую сессию")
)

type Payment struct {
	ID            string
	OrderID       string
	UserID        string
	Status        Status
	Amount        int64
	Currency      string
	SessionID     *string
	CheckoutURL   *string
	FailureReason *string
	ExpiresAt     time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

type NewPayment struct {
	EventID   string
	OrderID   string
	UserID    string
	Amount    int64
	Currency  string
	ExpiresAt time.Time
}

type SessionStatus string

const (
	SessionOpen      SessionStatus = "OPEN"
	SessionSucceeded SessionStatus = "SUCCEEDED"
	SessionFailed    SessionStatus = "FAILED"
	SessionExpired   SessionStatus = "EXPIRED"
)

type Session struct {
	ID          string
	Status      SessionStatus
	CheckoutURL string
	Reason      string
}

type Gateway interface {
	CreateSession(ctx context.Context, p Payment, returnURL string) (Session, error)
	Session(ctx context.Context, id string) (Session, error)
	ExpireSession(ctx context.Context, id string) (Session, error)
}

type Repository interface {
	// Create возвращает false, если событие или заказ уже обработаны.
	Create(ctx context.Context, p NewPayment) (bool, error)
	ByOrder(ctx context.Context, userID, orderID string) (Payment, error)
	// ClaimDue берёт один платёж, которым пора заняться, и прячет его от других на время lease.
	ClaimDue(ctx context.Context, lease time.Duration) (p Payment, found bool, err error)
	Open(ctx context.Context, id string, s Session, nextCheck time.Time) error
	Postpone(ctx context.Context, id string, nextCheck time.Time) error
	// Finish ставит конечный статус и записывает событие. Пустая причина значит успех.
	// Возвращает false, если платёж уже завершён.
	Finish(ctx context.Context, id, reason string) (bool, error)
	// HasSession проверяет, что вебхук относится к известному платежу и его сессии.
	HasSession(ctx context.Context, id, sessionID string) (bool, error)
}

type Config struct {
	ReturnURL         string
	PaymentTTL        time.Duration
	RetryInterval     time.Duration
	ReconcileInterval time.Duration
	GatewayTimeout    time.Duration
}

type Service struct {
	repo Repository
	gw   Gateway
	cfg  Config
}

func New(repo Repository, gw Gateway, cfg Config) *Service {
	return &Service{repo: repo, gw: gw, cfg: cfg}
}

func (s *Service) PaymentByOrder(ctx context.Context, userID, orderID string) (Payment, error) {
	return s.repo.ByOrder(ctx, userID, orderID)
}

// CreatePayment вызывается на событие order.created. Сессию откроет фоновый процесс,
// поэтому медленный шлюз не останавливает чтение Kafka.
func (s *Service) CreatePayment(ctx context.Context, p NewPayment) (bool, error) {
	p.ExpiresAt = time.Now().Add(s.cfg.PaymentTTL)
	return s.repo.Create(ctx, p)
}

// ApplyWebhook записывает итог из вебхука. Повтор ничего не меняет.
func (s *Service) ApplyWebhook(ctx context.Context, paymentID, sessionID, reason string) error {
	known, err := s.repo.HasSession(ctx, paymentID, sessionID)
	if err != nil {
		return err
	}
	if !known {
		return ErrPaymentNotFound
	}
	return s.finish(ctx, paymentID, reason, "webhook")
}

const (
	workers      = 8 // сколько платежей обрабатывается одновременно
	pollInterval = 500 * time.Millisecond
)

// Run ведёт незавершённые платежи, пока сервис не остановят.
func (s *Service) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for ctx.Err() == nil {
				payment, found, err := s.repo.ClaimDue(ctx, 2*s.cfg.GatewayTimeout+5*time.Second)
				if err == nil && found {
					err = s.advance(ctx, payment, time.Now())
				}
				if err != nil && ctx.Err() == nil {
					slog.Error("платёж не обработан, попробуем снова", "payment_id", payment.ID, "error", err)
				}
				if err != nil || !found {
					select {
					case <-ctx.Done():
					case <-time.After(pollInterval):
					}
				}
			}
		})
	}
	wg.Wait()
}

// advance делает следующий шаг: открывает сессию, сверяет её статус или закрывает по времени.
func (s *Service) advance(ctx context.Context, p Payment, now time.Time) error {
	expired := !now.Before(p.ExpiresAt)
	if p.Status == StatusCreated {
		if expired {
			// Ссылку на оплату покупатель не получал, значит, заплатить он не мог.
			return s.finish(ctx, p.ID, ReasonGatewayUnavailable, "timeout")
		}
		// Ключ идемпотентности это id платежа: повтор вернёт ту же сессию, а не создаст вторую.
		session, err := s.gw.CreateSession(ctx, p, strings.ReplaceAll(s.cfg.ReturnURL, "{order_id}", p.OrderID))
		if err != nil {
			return s.retry(ctx, p, now, err)
		}
		slog.Info("сессия оплаты открыта", "payment_id", p.ID, "session_id", session.ID)
		return s.repo.Open(ctx, p.ID, session, earliest(now.Add(s.cfg.ReconcileInterval), p.ExpiresAt))
	}

	if p.SessionID == nil {
		return fmt.Errorf("у платежа %s в статусе PENDING нет сессии", p.ID)
	}
	ask := s.gw.Session
	if expired {
		ask = s.gw.ExpireSession // если покупатель успел заплатить, шлюз ответит SUCCEEDED
	}
	session, err := ask(ctx, *p.SessionID)
	if expired && errors.Is(err, ErrSessionNotFound) {
		return s.finish(ctx, p.ID, ReasonExpired, "timeout") // шлюз потерял сессию, оплатить её нельзя
	}
	if err != nil {
		return s.retry(ctx, p, now, err)
	}
	switch session.Status {
	case SessionSucceeded:
		return s.finish(ctx, p.ID, "", "reconcile")
	case SessionFailed:
		return s.finish(ctx, p.ID, session.Reason, "reconcile")
	case SessionExpired:
		return s.finish(ctx, p.ID, ReasonExpired, "timeout")
	default:
		return s.repo.Postpone(ctx, p.ID, earliest(now.Add(s.cfg.ReconcileInterval), p.ExpiresAt))
	}
}

func (s *Service) retry(ctx context.Context, p Payment, now time.Time, reason error) error {
	slog.Warn("шлюз не ответил, попробуем снова", "payment_id", p.ID, "error", reason)
	next := now.Add(s.cfg.RetryInterval)
	if p.ExpiresAt.After(now) {
		next = earliest(next, p.ExpiresAt)
	}
	return s.repo.Postpone(ctx, p.ID, next)
}

func (s *Service) finish(ctx context.Context, id, reason, source string) error {
	changed, err := s.repo.Finish(ctx, id, reason)
	if err != nil {
		return err
	}
	slog.Info("итог оплаты", "payment_id", id, "reason", reason, "source", source, "applied", changed)
	return nil
}

func earliest(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
