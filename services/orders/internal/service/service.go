// Package service содержит правила магазина: каталог, заказы, итог оплаты.
// Про HTTP, SQL и Kafka этот слой ничего не знает.
package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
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

// ProductFilter: пустое поле значит, что покупатель этот фильтр не задал.
type ProductFilter struct {
	Words    []string // каждое слово должно найтись в названии или описании
	Kinds    []string
	MinPrice *int64
	MaxPrice *int64
	InStock  bool
	Sort     string
	Language string // язык названий и описаний
	Limit    int
	Offset   int
}

// Kinds это виды напитков, Sorts это порядки каталога.
var (
	Kinds = []string{"pure", "fruit", "sparkling", "dessert"}
	Sorts = []string{"", "price_asc", "price_desc", "name"}
)

type PriceRange struct{ Min, Max int64 }

type ProductPage struct {
	Items  []Product
	Total  int
	Prices *PriceRange // без учёта MinPrice и MaxPrice
	Source Source      `json:"-"`
}

type Product struct {
	ID           int
	Name         string
	Description  string
	Kind         string
	VolumeML     int
	Price        int64
	Currency     string
	Available    int
	ImageURL     string
	Rating       *float64 // nil, пока отзывов нет
	ReviewsCount int
	Source       Source `json:"-"`
}

type Order struct {
	ID        string
	UserID    string
	Status    Status
	Items     []OrderItem
	GiftBoxes []GiftBox
	Subtotal  int64 // до скидки
	Discount  int64
	PromoCode *string
	Amount    int64 // к оплате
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

type GiftBox struct {
	Size    int
	Price   int64 // цена коробки
	Message string
	Items   []GiftBoxItem
}

type GiftBoxItem struct {
	ProductID int
	Name      string
	Price     int64
}

type NewOrder struct {
	UserID         string
	IdempotencyKey string
	RequestHash    []byte
	Cart           Cart
	Language       string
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
	AdminRepository
	ReviewRepository
	Products(ctx context.Context, f ProductFilter) (ProductPage, error)
	Product(ctx context.Context, id int, language string) (Product, error)
	// ProductsByID пропускает id, которых нет в каталоге.
	ProductsByID(ctx context.Context, ids []int, language string) (map[int]Product, error)
	PromoCode(ctx context.Context, code string) (PromoCode, error)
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
	repo         Repository
	notify       Notifier
	preparePhoto func([]byte) ([]byte, error)
}

func New(repo Repository, notify Notifier, preparePhoto func([]byte) ([]byte, error)) *Service {
	return &Service{repo: repo, notify: notify, preparePhoto: preparePhoto}
}

func (s *Service) Products(ctx context.Context, f ProductFilter) (ProductPage, error) {
	return s.repo.Products(ctx, f)
}

func (s *Service) Product(ctx context.Context, id int, language string) (Product, error) {
	return s.repo.Product(ctx, id, language)
}

func (s *Service) Orders(ctx context.Context, userID string, limit, offset int) ([]Order, int, error) {
	return s.repo.Orders(ctx, userID, limit, offset)
}

func (s *Service) Order(ctx context.Context, userID, orderID string) (Order, error) {
	return s.repo.Order(ctx, userID, orderID)
}

func (s *Service) CreateOrder(ctx context.Context, userID, key, language string, cart Cart) (Order, bool, error) {
	cart, err := cart.normalize()
	if err != nil {
		return Order{}, false, err
	}
	if len(cart.Items)+len(cart.GiftBoxes) == 0 {
		return Order{}, false, ValidationError{Field: "items", Reason: "the order is empty"}
	}
	if cart.PromoCode != "" && !promoPattern.MatchString(cart.PromoCode) {
		return Order{}, false, PromoError{Reason: PromoUnknown}
	}
	body, err := json.Marshal(cart)
	if err != nil {
		return Order{}, false, err
	}
	hash := sha256.Sum256(body)
	return s.repo.CreateOrder(ctx, NewOrder{
		UserID: userID, IdempotencyKey: key, RequestHash: hash[:], Cart: cart, Language: language,
	})
}

// BoxPrice нужен хранилищу, чтобы записать цену коробки в заказ. Размер уже проверен.
func BoxPrice(size int) int64 {
	price, _ := boxPrice(size)
	return price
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
