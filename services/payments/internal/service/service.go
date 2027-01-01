package service

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/kkllchkv/fat-coconut-ecom/services/payments/internal/tracing"
)

type Gateway interface {
	CreateSession(ctx context.Context, p Payment, a Attempt, returnURL string) (Session, error)
	Session(ctx context.Context, id string) (Session, error)
	ExpireSession(ctx context.Context, id string) (Session, error)
	CreateRefund(ctx context.Context, r Refund, sessionID string) (GatewayRefund, error)
	Refund(ctx context.Context, id string) (GatewayRefund, error)
	Registry(ctx context.Context, from, to time.Time) (startedAt time.Time, ops []Operation, err error)
}

// Key говорит, по какому номеру искать платёж.
type Key struct {
	Column string // id, order_id, attempt_id, refund_id
	Value  string
}

func ByID(id string) Key           { return Key{"id", id} }
func ByOrder(orderID string) Key   { return Key{"order_id", orderID} }
func ByAttempt(id string) Key      { return Key{"attempt_id", id} }
func ByRefund(refundID string) Key { return Key{"refund_id", refundID} }

type Repository interface {
	// Create возвращает false, если событие или заказ уже обработаны.
	Create(ctx context.Context, p NewPayment) (bool, error)
	Load(ctx context.Context, key Key) (*Case, error)
	// Change блокирует платёж, отдаёт его правилам и одной транзакцией сохраняет изменения.
	Change(ctx context.Context, key Key, rules func(*Case) error) (*Case, error)
	// ChangeOnce делает то же для события Kafka. Возвращает false, если событие уже обработано
	// или такого платежа нет.
	ChangeOnce(ctx context.Context, eventID string, key Key, rules func(*Case) error) (bool, error)
	Ledger(ctx context.Context, paymentID string) ([]LedgerEntry, error)
	Stuck(ctx context.Context) ([]StuckItem, error)

	// ClaimPayment и ClaimRefund берут одну операцию, которой пора заняться,
	// и прячут её от других до времени lease. trace это путь запроса, из-за которого она появилась.
	ClaimPayment(ctx context.Context, lease time.Time) (id, trace string, err error)
	ClaimRefund(ctx context.Context, lease time.Time) (id, trace string, err error)

	FinishedOperations(ctx context.Context, from, to time.Time) ([]Operation, error)
	Operations(ctx context.Context, ids []string) ([]Operation, error)
	SaveReconciliation(ctx context.Context, r Reconciliation) (Reconciliation, error)
	Reconciliations(ctx context.Context, limit int) ([]Reconciliation, error)
}

// Notifier сообщает открытым страницам, что платёж изменился.
type Notifier interface {
	PaymentChanged(ctx context.Context, orderID string)
}

type Config struct {
	Timing
	ReturnURL      string
	PaymentTTL     time.Duration
	GatewayTimeout time.Duration
}

type Service struct {
	repo   Repository
	gw     Gateway
	notify Notifier
	cfg    Config
}

func New(repo Repository, gw Gateway, notify Notifier, cfg Config) *Service {
	return &Service{repo: repo, gw: gw, notify: notify, cfg: cfg}
}

// change применяет правила и сообщает покупателю, если он увидит разницу.
func (s *Service) change(ctx context.Context, key Key, rules func(*Case) error) (*Case, error) {
	before := ""
	c, err := s.repo.Change(ctx, key, func(c *Case) error {
		before = c.visible()
		return rules(c)
	})
	if err == nil && c.visible() != before {
		s.notify.PaymentChanged(ctx, c.Payment.OrderID)
	}
	return c, err
}

// clock округляет время до микросекунд: точнее PostgreSQL не хранит.
func clock() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }

// PaymentByOrder прячет чужой платёж: он выглядит как несуществующий.
func (s *Service) PaymentByOrder(ctx context.Context, userID, orderID string) (*Case, error) {
	c, err := s.repo.Load(ctx, ByOrder(orderID))
	if err == nil && c.Payment.UserID != userID {
		return nil, ErrPaymentNotFound
	}
	return c, err
}

// AdminPayment возвращает платёж вместе с журналом проводок.
func (s *Service) AdminPayment(ctx context.Context, key Key) (*Case, []LedgerEntry, error) {
	c, err := s.repo.Load(ctx, key)
	if err != nil {
		return nil, nil, err
	}
	ledger, err := s.repo.Ledger(ctx, c.Payment.ID)
	return c, ledger, err
}

func (s *Service) Stuck(ctx context.Context) ([]StuckItem, error) { return s.repo.Stuck(ctx) }

// CreatePayment вызывается на событие order.created. Сессию откроет фоновый процесс,
// поэтому медленный шлюз не останавливает чтение Kafka.
func (s *Service) CreatePayment(ctx context.Context, p NewPayment) (bool, error) {
	p.ExpiresAt = clock().Add(s.cfg.PaymentTTL)
	return s.repo.Create(ctx, p)
}

// CancelOrder вызывается на событие order.cancelled.
func (s *Service) CancelOrder(ctx context.Context, eventID, orderID string) (bool, error) {
	applied, err := s.repo.ChangeOnce(ctx, eventID, ByOrder(orderID), func(c *Case) error {
		c.cancel(clock())
		return nil
	})
	if applied {
		s.notify.PaymentChanged(ctx, orderID)
	}
	return applied, err
}

func (s *Service) Retry(ctx context.Context, userID, paymentID string) (c *Case, created bool, err error) {
	c, err = s.change(ctx, ByID(paymentID), func(c *Case) error {
		if c.Payment.UserID != userID {
			return ErrPaymentNotFound
		}
		created, err = c.retry(clock())
		return err
	})
	return c, created, err
}

func (s *Service) Refund(ctx context.Context, paymentID, key string, amount int64) (r Refund, created bool, err error) {
	key = strings.ToLower(key) // UUID в базе хранится строчными буквами
	_, err = s.change(ctx, ByID(paymentID), func(c *Case) error {
		refund, isNew, err := c.requestRefund(key, amount, clock())
		if err == nil {
			r, created = *refund, isNew
		}
		return err
	})
	return r, created, err
}

func (s *Service) Recheck(ctx context.Context, paymentID string) error {
	_, err := s.change(ctx, ByID(paymentID), func(c *Case) error {
		c.recheck(clock())
		return nil
	})
	return err
}

func (s *Service) Resolve(ctx context.Context, paymentID string, accept bool) error {
	_, err := s.change(ctx, ByID(paymentID), func(c *Case) error { return c.resolve(accept, clock()) })
	return err
}

// ApplyWebhook записывает ответ банка из вебхука.
func (s *Service) ApplyWebhook(ctx context.Context, attemptID string, session Session) error {
	attemptID = strings.ToLower(attemptID)
	_, err := s.change(ctx, ByAttempt(attemptID), func(c *Case) error {
		a := c.attempt(attemptID)
		if a.SessionID == nil || *a.SessionID != session.ID {
			return ErrPaymentNotFound
		}
		c.settle(a, session, s.cfg.Timing, clock())
		return nil
	})
	return err
}

const (
	workers      = 8 // сколько операций обрабатывается одновременно
	pollInterval = 500 * time.Millisecond
)

// Run ведёт незавершённые платежи и возвраты, пока сервис не остановят.
func (s *Service) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() { s.work(ctx, "advance payment", s.repo.ClaimPayment, s.advancePayment) })
		wg.Go(func() { s.work(ctx, "advance refund", s.repo.ClaimRefund, s.advanceRefund) })
	}
	wg.Wait()
}

func (s *Service) work(ctx context.Context, name string,
	claim func(ctx context.Context, lease time.Time) (id, trace string, err error),
	advance func(ctx context.Context, id string, lease time.Time) error,
) {
	for ctx.Err() == nil {
		// Если сервис упадёт посреди работы, операция снова станет доступна после lease.
		lease := clock().Add(2*s.cfg.GatewayTimeout + 5*time.Second)
		id, carried, err := claim(ctx, lease)
		ctx := tracing.Continue(ctx, carried)
		if err == nil && id != "" {
			stepCtx, span := tracing.Start(ctx, name, trace.SpanKindInternal, attribute.String("id", id))
			err = advance(stepCtx, id, lease)
			tracing.End(span, err)
		}
		if err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "операция не обработана, попробуем снова", "step", name, "id", id, "error", err)
		}
		if err != nil || id == "" {
			select {
			case <-ctx.Done():
			case <-time.After(pollInterval):
			}
		}
	}
}

// advancePayment делает следующий шаг: открывает сессию, спрашивает о ней или закрывает.
// Запрос к шлюзу идёт без блокировки в базе, поэтому после него платёж читается заново.
func (s *Service) advancePayment(ctx context.Context, id string, lease time.Time) error {
	c, err := s.repo.Load(ctx, ByID(id))
	if err != nil {
		return err
	}
	a, closing := c.Active(), c.closing(clock())
	if a == nil || (a.Status == AttemptCreated && closing) {
		_, err := s.change(ctx, ByID(id), func(c *Case) error {
			if now := clock(); c.closing(now) {
				c.abandon(now)
			} else if c.Payment.Status == StatusDeclined {
				c.wake(c.Payment.ExpiresAt)
			}
			return nil
		})
		return err
	}

	var session Session
	switch {
	case a.Status == AttemptCreated:
		// Ключ идемпотентности это id попытки: повтор вернёт ту же сессию, а не создаст вторую.
		session, err = s.gw.CreateSession(ctx, c.Payment, *a, strings.ReplaceAll(s.cfg.ReturnURL, "{order_id}", c.Payment.OrderID))
	case closing:
		session, err = s.gw.ExpireSession(ctx, *a.SessionID) // если покупатель успел заплатить, ответ будет SUCCEEDED
		if errors.Is(err, ErrSessionNotFound) {
			session, err = Session{Status: SessionExpired}, nil // шлюз потерял сессию, оплатить её нельзя
		}
	default:
		session, err = s.gw.Session(ctx, *a.SessionID)
	}
	if err != nil {
		slog.WarnContext(ctx, "шлюз не ответил, попробуем снова", "payment_id", id, "attempt_id", a.ID, "error", err)
	}
	_, changeErr := s.change(ctx, ByID(id), func(c *Case) error {
		c.answer(c.attempt(a.ID), session, err, lease, s.cfg.Timing, clock())
		return nil
	})
	return changeErr
}

// answer применяет ответ шлюза на запрос фонового процесса. Ошибка значит, что ответа нет.
func (c *Case) answer(a *Attempt, s Session, err error, lease time.Time, t Timing, now time.Time) {
	switch {
	case err != nil:
	case a.Status == AttemptCreated:
		c.opened(a, s, t, now)
		return
	case s.Status != SessionOpen:
		c.settle(a, s, t, now)
	}
	// Пока мы ждали шлюз, платёж мог измениться, и следующую проверку уже назначили.
	if c.Payment.NextCheckAt == nil || !c.Payment.NextCheckAt.Equal(lease) {
		return
	}
	next := now.Add(t.ReconcileInterval)
	if err != nil {
		next = now.Add(t.RetryInterval)
		if now.Sub(c.Payment.ExpiresAt) >= t.StuckAfter {
			c.flag(ReviewGatewaySilent, now)
		}
	}
	if a.Status == AttemptProcessing && now.Sub(a.UpdatedAt) >= t.StuckAfter {
		c.flag(ReviewProcessingTooLong, now)
	}
	if c.Payment.Open() && c.Payment.ExpiresAt.After(now) {
		next = earliest(next, c.Payment.ExpiresAt)
	}
	c.wake(next)
}

// advanceRefund отправляет возврат в шлюз или узнаёт, чем он закончился.
func (s *Service) advanceRefund(ctx context.Context, id string, _ time.Time) error {
	c, err := s.repo.Load(ctx, ByRefund(id))
	if err != nil {
		return err
	}
	r := c.refund(id)
	if r.Status != RefundPending {
		return nil
	}
	var answer GatewayRefund
	if r.GatewayID != nil {
		answer, err = s.gw.Refund(ctx, *r.GatewayID)
	} else {
		answer, err = s.gw.CreateRefund(ctx, *r, *c.attempt(r.AttemptID).SessionID)
	}
	if errors.Is(err, ErrRefundRejected) {
		slog.WarnContext(ctx, "шлюз отказал в возврате", "refund_id", id)
		answer, err = GatewayRefund{Status: RefundFailed}, nil
	}
	_, changeErr := s.change(ctx, ByRefund(id), func(c *Case) error {
		now, r := clock(), c.refund(id)
		if err != nil {
			slog.WarnContext(ctx, "шлюз не ответил на возврат, попробуем снова", "refund_id", id, "error", err)
			c.postponeRefund(r, now.Add(s.cfg.RetryInterval), s.cfg.Timing, now)
			return nil
		}
		c.settleRefund(r, answer, s.cfg.Timing, now)
		return nil
	})
	return changeErr
}
