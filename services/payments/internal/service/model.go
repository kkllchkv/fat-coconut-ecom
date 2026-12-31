// Package service содержит правила оплаты. Про HTTP, SQL и Kafka этот слой ничего не знает.
//
// С чего начать: case.go описывает, как меняются платёж, попытки, возвраты и проводки,
// service.go решает, когда спросить шлюз, reconcile.go сверяет базу с реестром шлюза.
package service

import (
	"errors"
	"fmt"
	"time"
)

type Status string

const (
	StatusCreated    Status = "CREATED"    // попытка есть, сессии в шлюзе ещё нет
	StatusPending    Status = "PENDING"    // сессия открыта, ждём покупателя
	StatusProcessing Status = "PROCESSING" // банк ещё не ответил
	StatusDeclined   Status = "DECLINED"   // отказ, но можно попробовать снова
	StatusSucceeded  Status = "SUCCEEDED"
	StatusFailed     Status = "FAILED"
	StatusCancelled  Status = "CANCELLED"
)

type AttemptStatus string

const (
	AttemptCreated    AttemptStatus = "CREATED"
	AttemptPending    AttemptStatus = "PENDING"
	AttemptProcessing AttemptStatus = "PROCESSING"
	AttemptReview     AttemptStatus = "REVIEW" // списана не та сумма, решает администратор
	AttemptSucceeded  AttemptStatus = "SUCCEEDED"
	AttemptFailed     AttemptStatus = "FAILED"
	AttemptExpired    AttemptStatus = "EXPIRED"
)

type RefundStatus string

const (
	RefundPending   RefundStatus = "PENDING"
	RefundSucceeded RefundStatus = "SUCCEEDED"
	RefundFailed    RefundStatus = "FAILED"
)

type RefundKind string

const (
	RefundRequested      RefundKind = "requested" // оформил администратор
	RefundOrderCancelled RefundKind = "order_cancelled"
	RefundExtraPayment   RefundKind = "extra_payment"
	RefundAmountMismatch RefundKind = "amount_mismatch"
)

const (
	ReasonExpired            = "expired"
	ReasonGatewayUnavailable = "gateway_unavailable"
	ReasonAmountMismatch     = "amount_mismatch"
)

// Почему операцию разбирает человек.
const (
	ReviewProcessingTooLong = "processing_too_long"
	ReviewGatewaySilent     = "gateway_silent"
	ReviewAmountMismatch    = "amount_mismatch"
	ReviewRefundTooLong     = "refund_too_long"
	ReviewRefundFailed      = "refund_failed"
)

// Счета журнала. На suspense лежат деньги, которые не относятся к продаже.
const (
	AccountGateway  = "gateway"
	AccountSales    = "sales"
	AccountSuspense = "suspense"
)

var (
	ErrPaymentNotFound  = errors.New("платёж не найден")
	ErrNotRetryable     = errors.New("новую попытку открыть нельзя")
	ErrNotRefundable    = errors.New("платёж не оплачен")
	ErrKeyReused        = errors.New("ключ идемпотентности повторён с другой суммой")
	ErrNothingToResolve = errors.New("платёж не ждёт решения")
	ErrSessionNotFound  = errors.New("шлюз не знает такую сессию")
	ErrRefundRejected   = errors.New("шлюз отказал в возврате")
	ErrGatewayDown      = errors.New("шлюз не ответил")
)

// ExceedsPaidError сообщает, сколько ещё можно вернуть.
type ExceedsPaidError struct{ Refundable int64 }

func (e ExceedsPaidError) Error() string {
	return fmt.Sprintf("вернуть можно не больше %d", e.Refundable)
}

type Payment struct {
	ID             string
	OrderID        string
	UserID         string
	Status         Status
	Amount         int64
	RefundedAmount int64
	Currency       string
	Language       string
	PaidAttemptID  *string
	FailureReason  *string
	ReviewReason   *string
	ReviewSince    *time.Time
	NextCheckAt    *time.Time // nil: фоновому процессу здесь делать нечего
	ExpiresAt      time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type Attempt struct {
	ID            string
	Number        int
	Status        AttemptStatus
	SessionID     *string
	CheckoutURL   *string
	Captured      *int64
	FailureReason *string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

type Refund struct {
	ID           string
	AttemptID    string
	Amount       int64
	Kind         RefundKind
	Account      string
	Status       RefundStatus
	Key          *string
	GatewayID    *string
	ReviewReason *string
	ReviewSince  *time.Time
	NextCheckAt  *time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

type LedgerEntry struct {
	OperationID string
	Kind        string
	Account     string
	Amount      int64
	CreatedAt   time.Time
}

// Event это факт, о котором надо сообщить другим сервисам. Формат сообщения знает repository.
type Event struct {
	Refund *Refund // nil: событие об итоге оплаты
	Paid   bool
	Reason string
	Amount int64
	Total  int64 // всего возвращено по оплате заказа
	Full   bool  // возвращать больше нечего
}

type NewPayment struct {
	EventID   string
	OrderID   string
	UserID    string
	Amount    int64
	Currency  string
	Language  string
	ExpiresAt time.Time
}

type StuckItem struct {
	PaymentID string
	OrderID   string
	RefundID  *string
	Reason    string
	Amount    int64
	Since     time.Time
}

type SessionStatus string

const (
	SessionOpen       SessionStatus = "OPEN"
	SessionProcessing SessionStatus = "PROCESSING"
	SessionSucceeded  SessionStatus = "SUCCEEDED"
	SessionFailed     SessionStatus = "FAILED"
	SessionExpired    SessionStatus = "EXPIRED"
)

type Session struct {
	ID          string
	Status      SessionStatus
	CheckoutURL string
	Reason      string
	Captured    int64
}

type GatewayRefund struct {
	ID     string
	Status RefundStatus
}
