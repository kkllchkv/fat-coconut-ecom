// Package service содержит правила магазина: каталог, заказы, итог оплаты.
// Про HTTP, SQL и Kafka этот слой ничего не знает.
package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"
)

type Status string

const (
	StatusPendingPayment    Status = "PENDING_PAYMENT"
	StatusPaid              Status = "PAID"
	StatusPaymentFailed     Status = "PAYMENT_FAILED"
	StatusCancelled         Status = "CANCELLED"
	StatusPartiallyRefunded Status = "PARTIALLY_REFUNDED"
	StatusRefunded          Status = "REFUNDED"
)

const (
	maxItems    = 20
	maxQuantity = 99
)

var (
	ErrProductNotFound = errors.New("товар не найден")
	ErrOrderNotFound   = errors.New("заказ не найден")
	ErrNotCancellable  = errors.New("заказ уже оплачен или закрыт")
	ErrKeyReused       = errors.New("ключ идемпотентности повторён с другим телом")
)

type ValidationError struct {
	Field  string
	Reason string
}

func (e ValidationError) Error() string { return e.Field + ": " + e.Reason }

// OutOfStockError сообщает, какого товара не хватило и сколько его осталось.
type OutOfStockError struct {
	ProductID int
	Available int
}

func (e OutOfStockError) Error() string {
	return fmt.Sprintf("товара %d осталось %d", e.ProductID, e.Available)
}

// Source говорит, откуда взят ответ каталога. Значение попадает в заголовок X-Cache.
type Source string

const (
	SourceHit    Source = "HIT"
	SourceMiss   Source = "MISS"
	SourceBypass Source = "BYPASS" // Redis недоступен
)

type ProductFilter struct {
	Limit  int
	Offset int
}

type ProductPage struct {
	Items  []Product
	Total  int
	Source Source `json:"-"`
}

type Product struct {
	ID          int
	Name        string
	Description string
	VolumeML    int
	Price       int64
	Currency    string
	Available   int
	ImageURL    string
	Source      Source `json:"-"`
}

type Order struct {
	ID        string
	UserID    string
	Status    Status
	Items     []OrderItem
	Amount    int64
	Refunded  int64
	Currency  string
	CreatedAt time.Time
	UpdatedAt time.Time
}

type OrderItem struct {
	ProductID int
	Name      string
	Quantity  int
	Price     int64
}

// RequestedItem это то, что прислал покупатель: цену и название он не выбирает.
type RequestedItem struct {
	ProductID int `json:"product_id"`
	Quantity  int `json:"quantity"`
}

type NewOrder struct {
	UserID         string
	IdempotencyKey string
	RequestHash    []byte
	Items          []RequestedItem
}

// PaymentResult приходит из Kafka событием payment.succeeded или payment.failed.
type PaymentResult struct {
	EventID string
	OrderID string
	Paid    bool
}

// RefundResult приходит событием payment.refunded.
type RefundResult struct {
	EventID string
	OrderID string
	Total   int64 // всего возвращено по заказу
	Full    bool
}

type Repository interface {
	Products(ctx context.Context, f ProductFilter) (ProductPage, error)
	Product(ctx context.Context, id int) (Product, error)
	// CreateOrder возвращает created=false, если такой запрос уже был выполнен.
	CreateOrder(ctx context.Context, order NewOrder) (result Order, created bool, err error)
	Orders(ctx context.Context, userID string, limit, offset int) ([]Order, int, error)
	Order(ctx context.Context, userID, orderID string) (Order, error)
	// CancelOrder отменяет неоплаченный заказ. Уже отменённый возвращает без изменений.
	CancelOrder(ctx context.Context, userID, orderID string) (Order, error)
	ApplyPayment(ctx context.Context, result PaymentResult) (applied bool, err error)
	ApplyRefund(ctx context.Context, result RefundResult) (applied bool, err error)
}

// Notifier сообщает открытым страницам, что заказ изменился.
type Notifier interface {
	OrderChanged(ctx context.Context, orderID string)
}

type Service struct {
	repo   Repository
	notify Notifier
}

func New(repo Repository, notify Notifier) *Service {
	return &Service{repo: repo, notify: notify}
}

func (s *Service) Products(ctx context.Context, f ProductFilter) (ProductPage, error) {
	return s.repo.Products(ctx, f)
}

func (s *Service) Product(ctx context.Context, id int) (Product, error) {
	return s.repo.Product(ctx, id)
}

func (s *Service) Orders(ctx context.Context, userID string, limit, offset int) ([]Order, int, error) {
	return s.repo.Orders(ctx, userID, limit, offset)
}

func (s *Service) Order(ctx context.Context, userID, orderID string) (Order, error) {
	return s.repo.Order(ctx, userID, orderID)
}

func (s *Service) CreateOrder(ctx context.Context, userID, key string, items []RequestedItem) (Order, bool, error) {
	if err := validateItems(items); err != nil {
		return Order{}, false, err
	}
	// Единый порядок товаров нужен дважды: порядок в запросе не влияет на хеш,
	// а два заказа с одинаковыми товарами не заблокируют друг друга в базе.
	items = slices.Clone(items)
	slices.SortFunc(items, func(a, b RequestedItem) int { return a.ProductID - b.ProductID })

	body, err := json.Marshal(items)
	if err != nil {
		return Order{}, false, err
	}
	hash := sha256.Sum256(body)
	return s.repo.CreateOrder(ctx, NewOrder{
		UserID: userID, IdempotencyKey: key, RequestHash: hash[:], Items: items,
	})
}

func (s *Service) CancelOrder(ctx context.Context, userID, orderID string) (Order, error) {
	order, err := s.repo.CancelOrder(ctx, userID, orderID)
	if err == nil {
		s.notify.OrderChanged(ctx, order.ID)
	}
	return order, err
}

func (s *Service) ApplyRefund(ctx context.Context, result RefundResult) (bool, error) {
	applied, err := s.repo.ApplyRefund(ctx, result)
	if applied {
		s.notify.OrderChanged(ctx, result.OrderID)
	}
	return applied, err
}

// ApplyPayment переводит заказ в PAID или PAYMENT_FAILED. Повтор события ничего не меняет.
func (s *Service) ApplyPayment(ctx context.Context, result PaymentResult) (bool, error) {
	applied, err := s.repo.ApplyPayment(ctx, result)
	if applied {
		s.notify.OrderChanged(ctx, result.OrderID)
	}
	return applied, err
}

func validateItems(items []RequestedItem) error {
	if len(items) == 0 || len(items) > maxItems {
		return ValidationError{Field: "items", Reason: fmt.Sprintf("от 1 до %d позиций", maxItems)}
	}
	seen := map[int]bool{}
	for _, item := range items {
		if item.Quantity < 1 || item.Quantity > maxQuantity {
			return ValidationError{Field: "quantity", Reason: fmt.Sprintf("от 1 до %d", maxQuantity)}
		}
		if seen[item.ProductID] {
			return ValidationError{Field: "product_id", Reason: "товар указан дважды"}
		}
		seen[item.ProductID] = true
	}
	return nil
}
