// Package service решает, кому, когда и какое письмо отправить.
// Про Kafka, SQL и SMTP этот слой ничего не знает.
package service

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

type Kind string

const (
	PasswordReset    Kind = "password_reset"
	PaymentSucceeded Kind = "payment_succeeded"
	PaymentRefunded  Kind = "payment_refunded"
)

type Status string

const (
	Pending Status = "PENDING"
	Sent    Status = "SENT"
	Failed  Status = "FAILED"
	Expired Status = "EXPIRED"
)

const (
	maxAttempts   = 12
	maxRetryDelay = 10 * time.Minute
)

var (
	ErrNotFound  = errors.New("письма нет")
	ErrNotFailed = errors.New("письмо не в статусе FAILED")
	// ErrRejected: почтовый сервер отказал навсегда, повторять бесполезно.
	ErrRejected = errors.New("the mail server rejected the letter")
)

type Recipient struct {
	Email    string
	Language string
}

// Event это разобранное событие. Если задан Recipient, поменялся адресат, иначе нужно письмо Kind.
type Event struct {
	ID        string
	UserID    string
	Recipient *Recipient
	Kind      Kind
	Data      Data
}

// Data это то, что подставляется в письмо.
type Data struct {
	OrderID   string     `json:"order_id,omitempty"`
	Amount    int64      `json:"amount,omitempty"`
	Token     string     `json:"token,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

type Letter struct {
	ID        string
	EventID   string
	UserID    string
	Kind      Kind
	Data      Data
	Email     *string
	Status    Status
	Attempts  int
	LastError *string
	NextAt    *time.Time
	CreatedAt time.Time
	SentAt    *time.Time
}

type Filter struct {
	Status        string
	UserID        string
	Limit, Offset int
}

type Repository interface {
	SaveRecipient(ctx context.Context, eventID, userID string, r Recipient) (applied bool, err error)
	SaveLetter(ctx context.Context, e Event) (applied bool, err error)
	// NextLetter берёт одно письмо, которому пора уйти, и сохраняет то, что решит deliver.
	// Адресат равен nil, если событие о нём ещё не дошло.
	NextLetter(ctx context.Context, deliver func(*Letter, *Recipient)) (found bool, err error)
	Letters(ctx context.Context, f Filter) ([]Letter, int, error)
	Retry(ctx context.Context, id string) (Letter, error)
}

type Message struct {
	ID      string
	To      string
	Subject string
	Text    string
	HTML    string
}

type Mailer interface {
	Send(ctx context.Context, m Message) error
}

type Config struct {
	ShopURL    string
	RetryDelay time.Duration
}

type Service struct {
	repo   Repository
	mailer Mailer
	cfg    Config
}

func New(repo Repository, mailer Mailer, cfg Config) *Service {
	return &Service{repo: repo, mailer: mailer, cfg: cfg}
}

// Accept обрабатывает событие. Письмо только записывается: отправка не должна задерживать очередь.
func (s *Service) Accept(ctx context.Context, e Event) (bool, error) {
	if e.Recipient != nil {
		return s.repo.SaveRecipient(ctx, e.ID, e.UserID, *e.Recipient)
	}
	return s.repo.SaveLetter(ctx, e)
}

// SendLoop отправляет письма, пока сервис не остановят.
func (s *Service) SendLoop(ctx context.Context, interval time.Duration) {
	for ctx.Err() == nil {
		found, err := s.repo.NextLetter(ctx, func(l *Letter, to *Recipient) { s.deliver(ctx, l, to, time.Now()) })
		if err != nil && ctx.Err() == nil {
			slog.Error("письмо не обработано, попробуем снова", "error", err)
		}
		if found && err == nil {
			continue // может ждать следующее
		}
		select {
		case <-ctx.Done():
		case <-time.After(interval):
		}
	}
}

func (s *Service) deliver(ctx context.Context, l *Letter, to *Recipient, now time.Time) {
	if l.Data.ExpiresAt != nil && !now.Before(*l.Data.ExpiresAt) {
		l.finish(Expired)
		return
	}
	l.Attempts++
	err := errors.New("the customer address is not known yet")
	if to != nil {
		l.Email = &to.Email
		err = s.mailer.Send(ctx, s.render(*l, *to, now))
	}
	if err == nil {
		l.finish(Sent)
		l.SentAt = &now
		l.LastError = nil
		slog.Info("письмо отправлено", "letter_id", l.ID, "kind", l.Kind)
		return
	}
	text := err.Error()
	l.LastError = &text
	slog.Warn("письмо не ушло", "letter_id", l.ID, "attempt", l.Attempts, "error", err)
	if errors.Is(err, ErrRejected) || l.Attempts >= maxAttempts {
		l.Status, l.NextAt = Failed, nil
		return
	}
	next := now.Add(min(s.cfg.RetryDelay<<(l.Attempts-1), maxRetryDelay))
	l.NextAt = &next
}

// finish закрывает письмо и забывает секретную ссылку: она больше не нужна.
func (l *Letter) finish(status Status) {
	l.Status, l.NextAt = status, nil
	l.Data.Token = ""
}

func (s *Service) Letters(ctx context.Context, f Filter) ([]Letter, int, error) {
	return s.repo.Letters(ctx, f)
}

func (s *Service) Retry(ctx context.Context, id string) (Letter, error) { return s.repo.Retry(ctx, id) }
