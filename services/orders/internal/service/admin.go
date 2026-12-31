package service

import (
	"context"
	"errors"
	"time"
)

// Правила для администратора: заказы всех покупателей, цены, остатки и промокоды.

var (
	ErrPromoExists   = errors.New("такой промокод уже есть")
	ErrPromoNotFound = errors.New("такого промокода нет")
)

// ProductChangedError: пока администратор правил товар, это сделал кто-то другой.
type ProductChangedError struct{ Current AdminProduct }

func (e ProductChangedError) Error() string { return "товар уже изменён" }

var (
	Statuses = []Status{
		StatusPendingPayment, StatusPaid, StatusPaymentFailed, StatusCancelled, StatusPartiallyRefunded, StatusRefunded,
	}
	OrderSorts = []string{"newest", "oldest", "amount_desc", "amount_asc"}
)

type OrderFilter struct {
	Statuses []string
	Prefix   string // начало номера заказа или покупателя
	From, To *time.Time
	Sort     string
	Limit    int
	Offset   int
}

type AdminProduct struct {
	Product
	Version int
}

type ProductChange struct {
	ID          int
	Version     int
	Price       *int64
	StockChange int
}

type AdminRepository interface {
	AllOrders(ctx context.Context, f OrderFilter) ([]Order, int, error)
	AnyOrder(ctx context.Context, orderID string) (Order, error)
	// ExportOrders вызывает write для каждой строки, не собирая все заказы в памяти.
	ExportOrders(ctx context.Context, f OrderFilter, write func(ExportRow) error) error
	AdminProducts(ctx context.Context) ([]AdminProduct, error)
	UpdateProduct(ctx context.Context, change ProductChange) (AdminProduct, error)
	PromoCodes(ctx context.Context) ([]PromoCode, error)
	CreatePromoCode(ctx context.Context, promo PromoCode) (PromoCode, error)
	StopPromoCode(ctx context.Context, code string) (PromoCode, error)
}

type ExportRow struct {
	Order   Order // без списка товаров
	Bottles int
}

func (s *Service) AllOrders(ctx context.Context, f OrderFilter) ([]Order, int, error) {
	return s.repo.AllOrders(ctx, f)
}

func (s *Service) AnyOrder(ctx context.Context, orderID string) (Order, error) {
	return s.repo.AnyOrder(ctx, orderID)
}

func (s *Service) ExportOrders(ctx context.Context, f OrderFilter, write func(ExportRow) error) error {
	return s.repo.ExportOrders(ctx, f, write)
}

func (s *Service) AdminProducts(ctx context.Context) ([]AdminProduct, error) {
	return s.repo.AdminProducts(ctx)
}

const (
	minPrice       = 100
	maxPrice       = 100_000_000
	maxStockChange = 1_000_000
	maxPromoUses   = 1_000_000
)

func (s *Service) UpdateProduct(ctx context.Context, change ProductChange) (AdminProduct, error) {
	switch {
	case change.Price == nil && change.StockChange == 0:
		return AdminProduct{}, ValidationError{Field: "price", Reason: "a new price or a stock change is required"}
	case change.Price != nil && (*change.Price < minPrice || *change.Price > maxPrice):
		return AdminProduct{}, ValidationError{Field: "price", Reason: "from 1 to 1,000,000 rubles"}
	case change.StockChange < -maxStockChange || change.StockChange > maxStockChange:
		return AdminProduct{}, ValidationError{Field: "stock_change", Reason: "the change is too big"}
	}
	return s.repo.UpdateProduct(ctx, change)
}

func (s *Service) PromoCodes(ctx context.Context) ([]PromoCode, error) { return s.repo.PromoCodes(ctx) }

func (s *Service) CreatePromoCode(ctx context.Context, p PromoCode) (PromoCode, error) {
	p.Code = NormalizePromoCode(p.Code)
	if p.StartsAt.IsZero() {
		p.StartsAt = time.Now()
	}
	invalid := func(field, reason string) (PromoCode, error) {
		return PromoCode{}, ValidationError{Field: field, Reason: reason}
	}
	switch {
	case !promoPattern.MatchString(p.Code):
		return invalid("code", "3 to 30 latin letters, digits, _ and -")
	case (p.Percent == nil) == (p.FixedAmount == nil):
		return invalid("percent", "exactly one is required: percent or fixed_amount")
	case p.Percent != nil && (*p.Percent < 1 || *p.Percent > 100):
		return invalid("percent", "from 1 to 100")
	case p.FixedAmount != nil && (*p.FixedAmount < 1 || *p.FixedAmount > maxPrice):
		return invalid("fixed_amount", "from 1 kopeck to 1,000,000 rubles")
	case p.MinAmount < 0 || p.MinAmount > maxPrice:
		return invalid("min_amount", "from 0 to 1,000,000 rubles")
	case p.MaxUses != nil && (*p.MaxUses < 1 || *p.MaxUses > maxPromoUses):
		return invalid("max_uses", "from 1 to 1,000,000")
	case p.EndsAt != nil && !p.EndsAt.After(p.StartsAt):
		return invalid("ends_at", "later than the start")
	}
	return s.repo.CreatePromoCode(ctx, p)
}

func (s *Service) StopPromoCode(ctx context.Context, code string) (PromoCode, error) {
	return s.repo.StopPromoCode(ctx, NormalizePromoCode(code))
}
