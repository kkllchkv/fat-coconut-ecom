package gateway

import (
	"errors"
	"slices"
	"strings"
	"time"
)

var (
	ErrRefundNotFound  = errors.New("возврат не найден")
	ErrExceedsCaptured = errors.New("возвратов больше, чем списано")
)

type RefundStatus string

const (
	RefundPending   RefundStatus = "PENDING"
	RefundSucceeded RefundStatus = "SUCCEEDED"
	RefundFailed    RefundStatus = "FAILED"
)

type Refund struct {
	ID         string
	Key        string // номер возврата в магазине
	SessionID  string
	UserID     string
	Amount     int64
	Status     RefundStatus
	FinishedAt time.Time
}

// Refund создаёт возврат. Повтор с тем же ключом вернёт прежний и денег не спишет.
func (g *Gateway) Refund(key, sessionID string, amount int64) (r Refund, created bool, err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	key = strings.ToLower(key)
	if old, ok := g.refundsByKey[key]; ok {
		return *old, false, nil
	}
	s, ok := g.sessions[sessionID]
	if !ok {
		return Refund{}, false, ErrNotFound
	}
	returned := int64(0)
	for _, other := range g.refunds {
		if other.SessionID == sessionID && other.Status != RefundFailed {
			returned += other.Amount
		}
	}
	if s.Status != StatusSucceeded || returned+amount > s.Captured {
		return Refund{}, false, ErrExceedsCaptured
	}
	refund := &Refund{
		ID: newID("ref_"), Key: key, SessionID: sessionID, UserID: s.UserID, Amount: amount,
		Status: RefundSucceeded, FinishedAt: time.Now().UTC(),
	}
	switch g.scenario(s.UserID).Refund {
	case "pending":
		refund.Status = RefundPending
	case "failed":
		refund.Status = RefundFailed
	}
	g.refunds[refund.ID], g.refundsByKey[key] = refund, refund
	return *refund, true, nil
}

func (g *Gateway) RefundByID(id string) (Refund, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	r, ok := g.refunds[id]
	if !ok {
		return Refund{}, ErrRefundNotFound
	}
	return *r, nil
}

// CompleteRefund отвечает за банк по возврату, который ждёт в PENDING.
func (g *Gateway) CompleteRefund(id string, succeeded bool) (Refund, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	r, ok := g.refunds[id]
	if !ok {
		return Refund{}, ErrRefundNotFound
	}
	if r.Status != RefundPending {
		return *r, ErrNotProcessing
	}
	r.Status, r.FinishedAt = RefundSucceeded, time.Now().UTC()
	if !succeeded {
		r.Status = RefundFailed
	}
	return *r, nil
}

// Operation это строка реестра, по которому магазин сверяет свою базу.
type Operation struct {
	Kind       string    `json:"operation"`
	ID         string    `json:"operation_id"`
	Status     Status    `json:"status"`
	Amount     int64     `json:"amount"`
	FinishedAt time.Time `json:"finished_at"`
}

// Registry возвращает операции за период. Сценарий registry портит строки своего пользователя.
func (g *Gateway) Registry(from, to time.Time) (startedAt time.Time, ops []Operation) {
	g.mu.Lock()
	defer g.mu.Unlock()
	ops = []Operation{}
	add := func(userID string, op Operation) {
		if op.FinishedAt.Before(from) || !op.FinishedAt.Before(to) {
			return
		}
		switch g.scenario(userID).Registry {
		case "missing":
			return
		case "wrong_amount":
			op.Amount += 100
		case "wrong_status":
			if op.Status == StatusSucceeded {
				op.Status = StatusFailed
			} else {
				op.Status = StatusSucceeded
			}
		case "extra":
			stranger := op
			stranger.ID = strangerID(op.ID)
			ops = append(ops, stranger)
		}
		ops = append(ops, op)
	}
	for _, s := range g.sessions {
		if s.Status == StatusOpen || s.Status == StatusExpired {
			continue
		}
		amount := s.Amount
		if s.Status == StatusSucceeded {
			amount = s.Captured
		}
		add(s.UserID, Operation{Kind: "payment", ID: strings.ToLower(s.PaymentID), Status: s.Status, Amount: amount, FinishedAt: s.FinishedAt})
	}
	for _, r := range g.refunds {
		status := Status(r.Status)
		if r.Status == RefundPending {
			status = StatusProcessing
		}
		add(r.UserID, Operation{Kind: "refund", ID: r.Key, Status: status, Amount: r.Amount, FinishedAt: r.FinishedAt})
	}
	slices.SortFunc(ops, func(a, b Operation) int {
		if c := a.FinishedAt.Compare(b.FinishedAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return g.startedAt, ops
}

// strangerID делает номер, которого в магазине нет. Для одной операции он всегда одинаков.
func strangerID(id string) string { return "ffffffff" + id[8:] }
