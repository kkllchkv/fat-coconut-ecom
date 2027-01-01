package service

import (
	"context"
	"errors"
	"testing"
	"time"
)

var (
	timing   = Timing{RetryInterval: 2 * time.Second, ReconcileInterval: 30 * time.Second, StuckAfter: 5 * time.Minute}
	declined = Session{Status: SessionFailed, Reason: "card_declined"}
	paid     = Session{Status: SessionSucceeded, Captured: 1000}
)

// open возвращает платёж на 1000 копеек с открытой сессией.
func open(now time.Time) *Case {
	c := &Case{
		Payment:  Payment{ID: "p", OrderID: "o", Status: StatusCreated, Amount: 1000, ExpiresAt: now.Add(15 * time.Minute)},
		Attempts: []*Attempt{{ID: "a1", Number: 1, Status: AttemptCreated}},
	}
	c.opened(c.Attempts[0], Session{ID: "s1", CheckoutURL: "u1"}, timing, now)
	return c
}

// retried отклоняет первую попытку и открывает вторую.
func retried(t *testing.T, now time.Time) *Case {
	c := open(now)
	c.settle(c.Attempts[0], declined, timing, now)
	if created, err := c.retry(now); err != nil || !created {
		t.Fatal(created, err)
	}
	c.opened(c.Attempts[1], Session{ID: "s2"}, timing, now)
	return c
}

// check проверяет статус, баланс счетов и число событий. Деньги не должны появляться и пропадать.
func check(t *testing.T, c *Case, status Status, sales, suspense int64, events int) {
	t.Helper()
	balance := map[string]int64{}
	for _, e := range c.Ledger {
		balance[e.Account] += e.Amount
	}
	if balance[AccountGateway]+balance[AccountSales]+balance[AccountSuspense] != 0 {
		t.Fatalf("журнал не сходится: %v", balance)
	}
	if c.Payment.Status != status || -balance[AccountSales] != sales || -balance[AccountSuspense] != suspense || len(c.Events) != events {
		t.Fatalf("статус %s, sales %d, suspense %d, событий %d", c.Payment.Status, -balance[AccountSales], -balance[AccountSuspense], len(c.Events))
	}
}

func TestPaymentRules(t *testing.T) {
	now := clock()
	one := func(c *Case) *Attempt { return c.Attempts[0] }

	t.Run("оплата, повтор и запоздалый отказ", func(t *testing.T) {
		c := open(now)
		c.settle(one(c), paid, timing, now)
		c.settle(one(c), paid, timing, now)
		c.settle(one(c), declined, timing, now)
		c.settle(one(c), Session{Status: SessionProcessing}, timing, now)
		check(t, c, StatusSucceeded, 1000, 0, 1)
	})
	t.Run("первый отказ оставляет заказ открытым до конца срока", func(t *testing.T) {
		c := open(now)
		c.settle(one(c), declined, timing, now)
		check(t, c, StatusDeclined, 0, 0, 0)
		if !c.Payment.NextCheckAt.Equal(c.Payment.ExpiresAt) {
			t.Fatal("платёж должен проснуться к концу срока")
		}
		c.abandon(c.Payment.ExpiresAt)
		check(t, c, StatusFailed, 0, 0, 1)
		if _, err := c.retry(now); !errors.Is(err, ErrNotRetryable) {
			t.Fatal(err)
		}
	})
	t.Run("второй отказ по любой причине закрывает заказ", func(t *testing.T) {
		c := retried(t, now)
		if c.AttemptsLeft() != 1 {
			t.Fatal(c.AttemptsLeft())
		}
		for range 2 { // вебхук и сверка могут принести один отказ дважды
			c.settle(c.Attempts[1], Session{Status: SessionFailed, Reason: "insufficient_funds"}, timing, now)
		}
		check(t, c, StatusFailed, 0, 0, 1)
		if c.AttemptsLeft() != 0 || c.Payment.NextCheckAt != nil || c.Events[0].Reason != "insufficient_funds" {
			t.Fatalf("%+v", c.Payment)
		}
		if _, err := c.retry(now); !errors.Is(err, ErrNotRetryable) {
			t.Fatal(err)
		}
		c.settle(one(c), paid, timing, now) // банк передумал, но заказ уже закрыт
		check(t, c, StatusFailed, 0, 1000, 1)
		if len(c.Refunds) != 1 {
			t.Fatal("деньги должны вернуться")
		}
	})
	t.Run("двойное нажатие открывает одну попытку", func(t *testing.T) {
		c := retried(t, now)
		if created, err := c.retry(now); created || err != nil || len(c.Attempts) != 2 {
			t.Fatal(created, err, len(c.Attempts))
		}
	})
	t.Run("успешны обе попытки", func(t *testing.T) {
		c := retried(t, now)
		c.settle(c.Attempts[1], paid, timing, now)
		c.settle(one(c), paid, timing, now)
		check(t, c, StatusSucceeded, 1000, 1000, 1)
		if len(c.Refunds) != 1 || c.Refunds[0].Kind != RefundExtraPayment {
			t.Fatal("лишняя оплата должна вернуться")
		}
		c.settleRefund(c.Refunds[0], GatewayRefund{ID: "r", Status: RefundSucceeded}, timing, now)
		check(t, c, StatusSucceeded, 1000, 0, 2)
		if c.Payment.RefundedAmount != 0 || c.Refundable() != 1000 {
			t.Fatal("возврат лишней оплаты не трогает оплату заказа")
		}
	})
	t.Run("первая попытка ожила, вторая ещё открыта", func(t *testing.T) {
		c := retried(t, now)
		c.settle(one(c), paid, timing, now)
		check(t, c, StatusSucceeded, 1000, 0, 1)
		if c.Payment.NextCheckAt == nil || !c.closing(now) {
			t.Fatal("вторую сессию надо закрыть")
		}
	})
	t.Run("отмена победила оплату", func(t *testing.T) {
		c := open(now)
		c.cancel(now)
		c.settle(one(c), paid, timing, now)
		check(t, c, StatusCancelled, 0, 1000, 0)
		if len(c.Refunds) != 1 || c.Refunds[0].Kind != RefundOrderCancelled {
			t.Fatal("деньги должны вернуться")
		}
	})
	t.Run("отмена пришла после оплаты", func(t *testing.T) {
		c := open(now)
		c.settle(one(c), paid, timing, now)
		c.cancel(now)
		c.cancel(now)
		if len(c.Refunds) != 1 || c.Refunds[0].Amount != 1000 || c.Refundable() != 0 {
			t.Fatalf("%+v", c.Refunds)
		}
	})
	t.Run("неверная сумма ждёт решения", func(t *testing.T) {
		for _, accept := range []bool{true, false} {
			c := open(now)
			c.settle(one(c), Session{Status: SessionSucceeded, Captured: 900}, timing, now)
			check(t, c, StatusProcessing, 0, 900, 0)
			c.abandon(c.Payment.ExpiresAt.Add(time.Hour)) // срок вышел, но деньги у нас
			if !c.NeedsReview() || c.Payment.Status != StatusProcessing {
				t.Fatal("платёж закрылся наугад")
			}
			if err := c.resolve(accept, now); err != nil {
				t.Fatal(err)
			}
			if accept {
				check(t, c, StatusSucceeded, 900, 0, 1)
			} else {
				check(t, c, StatusFailed, 0, 900, 1)
			}
			if err := c.resolve(accept, now); !errors.Is(err, ErrNothingToResolve) || c.NeedsReview() {
				t.Fatal(err)
			}
		}
	})
}

func TestRefundRules(t *testing.T) {
	now := clock()
	c := open(now)
	if _, _, err := c.requestRefund("k", 1, now); !errors.Is(err, ErrNotRefundable) {
		t.Fatal(err)
	}
	c.settle(c.Attempts[0], paid, timing, now)
	first, created, err := c.requestRefund("k1", 600, now)
	if err != nil || !created {
		t.Fatal(err)
	}
	if again, created, err := c.requestRefund("k1", 600, now); again != first || created || err != nil {
		t.Fatal("повтор должен вернуть тот же возврат")
	}
	if _, _, err := c.requestRefund("k1", 1, now); !errors.Is(err, ErrKeyReused) {
		t.Fatal(err)
	}
	var exceeds ExceedsPaidError
	if _, _, err := c.requestRefund("k2", 401, now); !errors.As(err, &exceeds) || exceeds.Refundable != 400 {
		t.Fatal(err)
	}
	c.settleRefund(first, GatewayRefund{Status: RefundFailed}, timing, now)
	second, _, err := c.requestRefund("k3", 1000, now) // неудачный возврат деньги не занял
	if err != nil {
		t.Fatal(err)
	}
	c.settleRefund(second, GatewayRefund{ID: "r", Status: RefundPending}, timing, now.Add(time.Hour))
	if !c.NeedsReview() {
		t.Fatal("возврат завис, нужен человек")
	}
	c.settleRefund(second, GatewayRefund{ID: "r", Status: RefundSucceeded}, timing, now)
	c.settleRefund(second, GatewayRefund{ID: "r", Status: RefundSucceeded}, timing, now)
	check(t, c, StatusSucceeded, 0, 0, 2)
	if last := c.Events[1]; !last.Full || last.Total != 1000 || c.NeedsReview() {
		t.Fatalf("%+v", last)
	}
}

func TestFailedAutoRefundIsSentAgain(t *testing.T) {
	now := clock()
	c := open(now)
	c.settle(c.Attempts[0], paid, timing, now)
	c.cancel(now)
	c.settleRefund(c.Refunds[0], GatewayRefund{Status: RefundFailed}, timing, now)
	if !c.NeedsReview() {
		t.Fatal("о неудачном автоматическом возврате должен узнать человек")
	}
	c.recheck(now)
	c.recheck(now)
	if len(c.Refunds) != 2 || c.Refunds[1].Status != RefundPending || c.NeedsReview() {
		t.Fatalf("возвратов %d", len(c.Refunds))
	}
}

// memory это хранилище с одним платежом.
type memory struct {
	Repository
	c *Case
}

func (m memory) Load(context.Context, Key) (*Case, error) { return m.c, nil }
func (m memory) Change(_ context.Context, _ Key, rules func(*Case) error) (*Case, error) {
	return m.c, rules(m.c)
}

type silent struct{}

func (silent) PaymentChanged(context.Context, string) {}

type fakeGateway struct {
	Gateway
	session Session
	err     error
	called  string
}

func (g *fakeGateway) CreateSession(context.Context, Payment, Attempt, string) (Session, error) {
	g.called = "create"
	return g.session, g.err
}

func (g *fakeGateway) Session(context.Context, string) (Session, error) {
	g.called = "get"
	return g.session, g.err
}

func (g *fakeGateway) ExpireSession(context.Context, string) (Session, error) {
	g.called = "expire"
	return g.session, g.err
}

func TestAdvancePayment(t *testing.T) {
	down := errors.New("нет связи")
	sessionID := "s1"
	cases := []struct {
		name       string
		payment    Status
		attempt    AttemptStatus
		left       time.Duration // сколько осталось до конца срока
		session    Session
		err        error
		wantCall   string
		wantStatus Status
		wantNext   time.Duration // 0: проверок больше не будет
		wantReview string
	}{
		{"сессия открыта", StatusCreated, AttemptCreated, time.Hour, Session{ID: "s", Status: SessionOpen}, nil, "create", StatusPending, 30 * time.Second, ""},
		{"сверка не позже конца срока", StatusCreated, AttemptCreated, 10 * time.Second, Session{ID: "s", Status: SessionOpen}, nil, "create", StatusPending, 10 * time.Second, ""},
		{"шлюз не ответил", StatusCreated, AttemptCreated, time.Hour, Session{}, down, "create", StatusCreated, 2 * time.Second, ""},
		{"шлюз так и не ответил", StatusCreated, AttemptCreated, 0, Session{}, nil, "", StatusFailed, 0, ""},
		{"покупатель думает", StatusPending, AttemptPending, time.Hour, Session{Status: SessionOpen}, nil, "get", StatusPending, 30 * time.Second, ""},
		{"вебхук потерялся, оплачено", StatusPending, AttemptPending, time.Hour, paid, nil, "get", StatusSucceeded, 0, ""},
		{"вебхук потерялся, отказ", StatusPending, AttemptPending, time.Hour, declined, nil, "get", StatusDeclined, time.Hour, ""},
		{"срок вышел", StatusPending, AttemptPending, 0, Session{Status: SessionExpired}, nil, "expire", StatusFailed, 0, ""},
		{"срок вышел, но успел оплатить", StatusPending, AttemptPending, 0, paid, nil, "expire", StatusSucceeded, 0, ""},
		{"срок вышел, шлюз молчит", StatusPending, AttemptPending, 0, Session{}, down, "expire", StatusPending, 2 * time.Second, ""},
		{"шлюз молчит слишком долго", StatusPending, AttemptPending, -time.Hour, Session{}, down, "expire", StatusPending, 2 * time.Second, ReviewGatewaySilent},
		{"шлюз потерял сессию", StatusPending, AttemptPending, 0, Session{}, ErrSessionNotFound, "expire", StatusFailed, 0, ""},
		{"банк думает и после срока", StatusProcessing, AttemptProcessing, 0, Session{Status: SessionProcessing}, nil, "expire", StatusProcessing, 30 * time.Second, ReviewProcessingTooLong},
		{"отменён, сессию закрываем", StatusCancelled, AttemptPending, time.Hour, Session{Status: SessionExpired}, nil, "expire", StatusCancelled, 0, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			now := clock()
			lease := now.Add(time.Minute)
			c := &Case{
				Payment:  Payment{ID: "p", Status: tc.payment, Amount: 1000, ExpiresAt: now.Add(tc.left), NextCheckAt: &lease},
				Attempts: []*Attempt{{ID: "a", Number: 1, Status: tc.attempt, SessionID: &sessionID, UpdatedAt: now.Add(-time.Hour)}},
			}
			gw := &fakeGateway{session: tc.session, err: tc.err}
			if err := New(memory{c: c}, gw, silent{}, Config{Timing: timing}).advancePayment(context.Background(), "p", lease); err != nil {
				t.Fatal(err)
			}
			if gw.called != tc.wantCall || c.Payment.Status != tc.wantStatus {
				t.Fatalf("вызов %q, статус %s", gw.called, c.Payment.Status)
			}
			next := time.Duration(0)
			if c.Payment.NextCheckAt != nil {
				next = c.Payment.NextCheckAt.Sub(now)
			}
			if (next - tc.wantNext).Abs() > time.Second/2 {
				t.Fatalf("следующая проверка через %s", next)
			}
			review := ""
			if c.Payment.ReviewReason != nil {
				review = *c.Payment.ReviewReason
			}
			if review != tc.wantReview {
				t.Fatalf("причина разбора %q", review)
			}
		})
	}
}

func TestCompare(t *testing.T) {
	start := time.Now()
	op := func(kind, id, status string, amount int64, ago time.Duration) Operation {
		return Operation{Kind: kind, ID: id, PaymentID: "p", Status: status, Amount: amount, FinishedAt: start.Add(-ago)}
	}
	ok, late := op("payment", "ok", "SUCCEEDED", 5, 0), op("payment", "late", "SUCCEEDED", 5, time.Hour)
	registry := []Operation{ok, late, op("payment", "status", "SUCCEEDED", 5, 0), op("refund", "amount", "SUCCEEDED", 6, 0), op("payment", "stranger", "SUCCEEDED", 5, 0)}
	ours := []Operation{ok, op("payment", "late", "SUCCEEDED", 5, 0), op("payment", "lost", "SUCCEEDED", 5, 0), op("payment", "old", "SUCCEEDED", 5, 3*time.Hour)}
	known := []Operation{ok, op("payment", "status", "EXPIRED", 5, 0), op("refund", "amount", "SUCCEEDED", 5, 0)}

	checked, found := compare(start.Add(-time.Minute), start.Add(-2*time.Hour), registry, ours, known)
	got := map[string]string{}
	for _, d := range found {
		got[d.OperationID] = d.Type
	}
	want := map[string]string{"status": "status_mismatch", "amount": "amount_mismatch", "stranger": "missing_in_shop", "lost": "missing_in_gateway"}
	if checked != 6 || len(got) != len(want) {
		t.Fatalf("проверено %d, найдено %v", checked, got)
	}
	for id, kind := range want {
		if got[id] != kind {
			t.Fatalf("%s: %q", id, got[id])
		}
	}
}
