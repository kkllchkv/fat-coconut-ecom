package service

import (
	"crypto/rand"
	"fmt"
	"time"
)

// Case это платёж вместе с попытками и возвратами. Repository отдаёт его под блокировкой,
// правила ниже меняют его в памяти, а repository одной транзакцией сохраняет всё, что изменилось.
type Case struct {
	Payment  Payment
	Attempts []*Attempt
	Refunds  []*Refund

	Ledger []LedgerEntry // новые проводки
	Events []Event       // новые события
}

// Timing это сроки, которые нужны правилам.
type Timing struct {
	RetryInterval     time.Duration // пауза перед повтором, если шлюз не ответил
	ReconcileInterval time.Duration // как часто спрашивать шлюз об открытых операциях
	StuckAfter        time.Duration // когда звать человека
}

// Open: заказ ещё ждёт денег по этому платежу.
func (p Payment) Open() bool {
	switch p.Status {
	case StatusCreated, StatusPending, StatusProcessing, StatusDeclined:
		return true
	}
	return false
}

// maxFailures: после стольких отказов заказ закрывается. Причины отказов могут быть разными.
const maxFailures = 2

// AttemptsLeft: сколько раз ещё можно платить, считая открытую попытку.
func (c *Case) AttemptsLeft() int {
	if !c.Payment.Open() {
		return 0
	}
	left := maxFailures
	for _, a := range c.Attempts {
		if a.Status == AttemptFailed {
			left--
		}
	}
	return max(left, 0)
}

// Active возвращает открытую попытку. Она не больше чем одна.
func (c *Case) Active() *Attempt {
	return c.find(func(a *Attempt) bool {
		return a.Status == AttemptCreated || a.Status == AttemptPending || a.Status == AttemptProcessing
	})
}

func (c *Case) review() *Attempt {
	return c.find(func(a *Attempt) bool { return a.Status == AttemptReview })
}

func (c *Case) attempt(id string) *Attempt {
	return c.find(func(a *Attempt) bool { return a.ID == id })
}

func (c *Case) find(match func(*Attempt) bool) *Attempt {
	for _, a := range c.Attempts {
		if match(a) {
			return a
		}
	}
	return nil
}

func (c *Case) refund(id string) *Refund {
	for _, r := range c.Refunds {
		if r.ID == id {
			return r
		}
	}
	return nil
}

func (c *Case) NeedsReview() bool {
	if c.Payment.ReviewReason != nil {
		return true
	}
	for _, r := range c.Refunds {
		if r.ReviewReason != nil {
			return true
		}
	}
	return false
}

// visible описывает всё, что видит покупатель. По этой строке заметно, изменилось ли что-то для него.
func (c *Case) visible() string {
	out := fmt.Sprint(c.Payment.Status, len(c.Attempts), c.NeedsReview())
	for _, r := range c.Refunds {
		out += string(r.Status)
	}
	return out
}

// closing: открытая попытка больше не нужна, её надо закрыть в шлюзе.
func (c *Case) closing(now time.Time) bool {
	return !c.Payment.Open() || c.review() != nil || !now.Before(c.Payment.ExpiresAt)
}

// settle применяет ответ шлюза по попытке. Повтор и устаревший ответ ничего не меняют.
func (c *Case) settle(a *Attempt, s Session, t Timing, now time.Time) {
	active := a == c.Active()
	switch s.Status {
	case SessionProcessing:
		if a.Status != AttemptPending {
			return
		}
		a.Status, a.UpdatedAt = AttemptProcessing, now
		if c.Payment.Open() {
			c.setStatus(StatusProcessing, now)
		}
		c.wake(now.Add(t.ReconcileInterval))
	case SessionSucceeded:
		if a.Status == AttemptSucceeded || a.Status == AttemptReview {
			return
		}
		c.capture(a, s.Captured, now)
	case SessionFailed:
		if !active {
			return
		}
		a.Status, a.FailureReason, a.UpdatedAt = AttemptFailed, &s.Reason, now
		c.clearReview()
		switch {
		case !c.Payment.Open() || c.review() != nil:
			c.Payment.NextCheckAt = nil
		case c.AttemptsLeft() == 0:
			c.fail(s.Reason, now)
		default:
			c.Payment.FailureReason = &s.Reason
			c.setStatus(StatusDeclined, now)
			c.wake(c.Payment.ExpiresAt) // до этого времени покупатель может попробовать снова
		}
	case SessionExpired:
		if !active {
			return
		}
		a.Status, a.UpdatedAt = AttemptExpired, now
		c.clearReview()
		c.Payment.NextCheckAt = nil
		if c.Payment.Open() && c.review() == nil {
			c.fail(ReasonExpired, now)
		}
	}
}

// capture записывает списанные деньги. Заказ оплачивает только первая успешная попытка на верную сумму.
func (c *Case) capture(a *Attempt, amount int64, now time.Time) {
	a.Captured, a.FailureReason, a.UpdatedAt = &amount, nil, now
	wanted := c.Payment.Open() && c.review() == nil
	switch {
	case wanted && amount == c.Payment.Amount:
		a.Status = AttemptSucceeded
		c.post(a.ID, "capture", AccountGateway, AccountSales, amount, now)
		c.succeed(a, now)
	case wanted:
		// Ни принять, ни вернуть деньги наугад нельзя: решит администратор.
		a.Status = AttemptReview
		c.post(a.ID, "capture", AccountGateway, AccountSuspense, amount, now)
		c.setStatus(StatusProcessing, now)
		c.flag(ReviewAmountMismatch, now)
	default:
		a.Status = AttemptSucceeded
		c.post(a.ID, "capture", AccountGateway, AccountSuspense, amount, now)
		kind := RefundExtraPayment
		if c.Payment.Status == StatusCancelled {
			kind = RefundOrderCancelled
		}
		c.addRefund(a, amount, kind, AccountSuspense, nil, now)
	}
	if c.review() == nil && !c.Payment.Open() {
		c.clearReview()
	}
	c.Payment.NextCheckAt = nil
	if c.Active() != nil {
		c.wake(now) // осталась ненужная попытка, её надо закрыть
	}
}

func (c *Case) succeed(a *Attempt, now time.Time) {
	c.Payment.PaidAttemptID, c.Payment.FailureReason = &a.ID, nil
	c.setStatus(StatusSucceeded, now)
	c.Events = append(c.Events, Event{Paid: true, Amount: *a.Captured})
}

func (c *Case) fail(reason string, now time.Time) {
	c.Payment.FailureReason, c.Payment.NextCheckAt = &reason, nil
	c.setStatus(StatusFailed, now)
	c.Events = append(c.Events, Event{Reason: reason})
}

// opened запоминает сессию новой попытки.
func (c *Case) opened(a *Attempt, s Session, t Timing, now time.Time) {
	if a.Status != AttemptCreated {
		return
	}
	a.Status, a.SessionID, a.CheckoutURL, a.UpdatedAt = AttemptPending, &s.ID, &s.CheckoutURL, now
	c.setStatus(StatusPending, now)
	c.wake(earliest(now.Add(t.ReconcileInterval), c.Payment.ExpiresAt))
}

// abandon закрывает попытку, у которой нет сессии, а если вышел срок, то и весь платёж.
func (c *Case) abandon(now time.Time) {
	reason := ReasonExpired
	if a := c.Active(); a != nil {
		if a.Status != AttemptCreated {
			return
		}
		// Ссылку на оплату покупатель не получал, значит, заплатить он не мог.
		a.Status, a.UpdatedAt, reason = AttemptExpired, now, ReasonGatewayUnavailable
	}
	c.Payment.NextCheckAt = nil
	if c.Payment.Open() && c.review() == nil {
		c.fail(reason, now)
	}
}

// cancel выполняет отмену заказа. Отменяет заказы сервис orders, спорить с ним нельзя:
// если деньги уже пришли, их надо вернуть.
func (c *Case) cancel(now time.Time) {
	p := &c.Payment
	if p.Status == StatusSucceeded {
		if left := c.Refundable(); left > 0 {
			c.addRefund(c.attempt(*p.PaidAttemptID), left, RefundOrderCancelled, AccountSales, nil, now)
		}
		return
	}
	if !p.Open() {
		return
	}
	p.FailureReason, p.NextCheckAt = nil, nil
	c.setStatus(StatusCancelled, now)
	if a := c.review(); a != nil {
		a.Status, a.UpdatedAt = AttemptSucceeded, now
		c.addRefund(a, *a.Captured, RefundOrderCancelled, AccountSuspense, nil, now)
		c.clearReview()
	}
	if a := c.Active(); a != nil {
		if a.Status == AttemptCreated {
			a.Status, a.UpdatedAt = AttemptExpired, now
		} else {
			c.wake(now)
		}
	}
}

// retry открывает новую попытку после отказа. Если она уже открыта, это повтор запроса.
func (c *Case) retry(now time.Time) (created bool, err error) {
	switch c.Payment.Status {
	case StatusCreated, StatusPending:
		return false, nil
	case StatusDeclined:
		if !now.Before(c.Payment.ExpiresAt) || c.AttemptsLeft() == 0 {
			return false, ErrNotRetryable
		}
	default:
		return false, ErrNotRetryable
	}
	c.Attempts = append(c.Attempts, &Attempt{
		ID: newUUID(), Number: len(c.Attempts) + 1, Status: AttemptCreated, CreatedAt: now, UpdatedAt: now,
	})
	c.Payment.FailureReason = nil
	c.setStatus(StatusCreated, now)
	c.wake(now)
	return true, nil
}

// Refundable это остаток оплаты заказа. Неудачные возвраты деньги не заняли.
func (c *Case) Refundable() int64 {
	if c.Payment.PaidAttemptID == nil {
		return 0
	}
	left := *c.attempt(*c.Payment.PaidAttemptID).Captured
	for _, r := range c.Refunds {
		if r.Account == AccountSales && r.Status != RefundFailed {
			left -= r.Amount
		}
	}
	return left
}

// requestRefund оформляет возврат по просьбе администратора.
func (c *Case) requestRefund(key string, amount int64, now time.Time) (r *Refund, created bool, err error) {
	for _, old := range c.Refunds {
		if old.Key != nil && *old.Key == key {
			if old.Amount != amount {
				return nil, false, ErrKeyReused
			}
			return old, false, nil
		}
	}
	if c.Payment.Status != StatusSucceeded {
		return nil, false, ErrNotRefundable
	}
	if left := c.Refundable(); amount > left {
		return nil, false, ExceedsPaidError{Refundable: left}
	}
	return c.addRefund(c.attempt(*c.Payment.PaidAttemptID), amount, RefundRequested, AccountSales, &key, now), true, nil
}

func (c *Case) addRefund(a *Attempt, amount int64, kind RefundKind, account string, key *string, now time.Time) *Refund {
	r := &Refund{
		ID: newUUID(), AttemptID: a.ID, Amount: amount, Kind: kind, Account: account, Status: RefundPending,
		Key: key, NextCheckAt: &now, CreatedAt: now, UpdatedAt: now,
	}
	c.Refunds = append(c.Refunds, r)
	return r
}

// settleRefund применяет ответ шлюза по возврату.
func (c *Case) settleRefund(r *Refund, g GatewayRefund, t Timing, now time.Time) {
	if r.Status != RefundPending {
		return
	}
	if g.ID != "" {
		r.GatewayID = &g.ID
	}
	switch g.Status {
	case RefundPending:
		c.postponeRefund(r, now.Add(t.ReconcileInterval), t, now)
		return
	case RefundSucceeded:
		r.ReviewReason, r.ReviewSince = nil, nil
		c.post(r.ID, "refund", r.Account, AccountGateway, r.Amount, now)
		if r.Account == AccountSales {
			c.Payment.RefundedAmount += r.Amount
		}
		c.Events = append(c.Events, Event{
			Refund: r, Amount: r.Amount, Total: c.Payment.RefundedAmount,
			Full: c.Payment.PaidAttemptID != nil && c.Payment.RefundedAmount == *c.attempt(*c.Payment.PaidAttemptID).Captured,
		})
	case RefundFailed:
		r.ReviewReason, r.ReviewSince = nil, nil
		if r.Kind != RefundRequested {
			// Администратор увидит отказ сам, а про автоматический возврат никто не знает.
			reason := ReviewRefundFailed
			r.ReviewReason, r.ReviewSince = &reason, &now
		}
	default:
		return
	}
	r.Status, r.UpdatedAt, r.NextCheckAt, c.Payment.UpdatedAt = g.Status, now, nil, now
}

func (c *Case) postponeRefund(r *Refund, next time.Time, t Timing, now time.Time) {
	if r.Status != RefundPending {
		return
	}
	r.NextCheckAt = &next
	if r.ReviewReason == nil && now.Sub(r.CreatedAt) >= t.StuckAfter {
		reason := ReviewRefundTooLong
		r.ReviewReason, r.ReviewSince = &reason, &now
	}
}

// recheck просит фоновый процесс спросить шлюз сейчас. Неудачный автоматический возврат
// отправляется заново под новым номером: прежний номер шлюз уже закрыл отказом.
func (c *Case) recheck(now time.Time) {
	if c.Active() != nil {
		c.wake(now)
	}
	for _, r := range c.Refunds { // новые возвраты в этот обход не попадут
		switch {
		case r.Status == RefundPending:
			r.NextCheckAt = &now
		case r.Status == RefundFailed && r.ReviewReason != nil:
			r.ReviewReason, r.ReviewSince = nil, nil
			amount := r.Amount
			if r.Account == AccountSales {
				amount = min(amount, c.Refundable()) // часть денег могли вернуть вручную
			}
			if amount > 0 {
				c.addRefund(c.attempt(r.AttemptID), amount, r.Kind, r.Account, nil, now)
			}
		}
	}
}

// resolve завершает платёж с неверной суммой по решению администратора.
func (c *Case) resolve(accept bool, now time.Time) error {
	a := c.review()
	if a == nil {
		return ErrNothingToResolve
	}
	a.Status, a.UpdatedAt = AttemptSucceeded, now
	c.clearReview()
	if accept {
		c.post(a.ID, "accept", AccountSuspense, AccountSales, *a.Captured, now)
		c.succeed(a, now)
		return nil
	}
	c.addRefund(a, *a.Captured, RefundAmountMismatch, AccountSuspense, nil, now)
	c.fail(ReasonAmountMismatch, now)
	return nil
}

// post добавляет две проводки с нулевой суммой.
func (c *Case) post(operationID, kind, debit, credit string, amount int64, now time.Time) {
	if amount == 0 {
		return // бесплатный заказ: двигать нечего
	}
	c.Ledger = append(c.Ledger,
		LedgerEntry{OperationID: operationID, Kind: kind, Account: debit, Amount: amount, CreatedAt: now},
		LedgerEntry{OperationID: operationID, Kind: kind, Account: credit, Amount: -amount, CreatedAt: now})
}

func (c *Case) setStatus(s Status, now time.Time) { c.Payment.Status, c.Payment.UpdatedAt = s, now }

func (c *Case) flag(reason string, now time.Time) {
	if c.Payment.ReviewReason == nil {
		c.Payment.ReviewReason, c.Payment.ReviewSince = &reason, &now
	}
}

func (c *Case) clearReview() {
	if c.review() == nil {
		c.Payment.ReviewReason, c.Payment.ReviewSince = nil, nil
	}
}

func (c *Case) wake(at time.Time) { c.Payment.NextCheckAt = &at }

func earliest(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func newUUID() string {
	b := make([]byte, 16)
	rand.Read(b) // по документации ошибку не возвращает
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}
