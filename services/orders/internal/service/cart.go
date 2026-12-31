package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxGiftBoxes    = 3
	maxMessageRunes = 200
	minPayable      = 100 // меньше рубля шлюз не примет
)

// BoxSize это коробка для подарочного набора. Цена без напитков, в копейках.
type BoxSize struct {
	Size  int   `json:"size"`
	Price int64 `json:"price"`
}

var BoxSizes = []BoxSize{{Size: 4, Price: 19000}, {Size: 6, Price: 25000}}

// boxPrice возвращает false, если такой коробки нет.
func boxPrice(size int) (int64, bool) {
	for _, b := range BoxSizes {
		if b.Size == size {
			return b.Price, true
		}
	}
	return 0, false
}

// Cart это то, что прислал покупатель: цены и названия он не выбирает.
type Cart struct {
	Items     []RequestedItem    `json:"items"`
	GiftBoxes []RequestedGiftBox `json:"gift_boxes"`
	PromoCode string             `json:"promo_code"`
	// ExpectedAmount: сумма, которую покупатель видел перед оформлением.
	ExpectedAmount *int64 `json:"expected_amount,omitempty"`
}

type RequestedItem struct {
	ProductID int `json:"product_id"`
	Quantity  int `json:"quantity"`
}

type RequestedGiftBox struct {
	Size       int    `json:"size"`
	ProductIDs []int  `json:"product_ids"`
	Message    string `json:"message"`
}

var promoPattern = regexp.MustCompile(`^[A-Z0-9_-]{3,30}$`)

// normalize проверяет корзину и приводит её к одному виду: порядок товаров и регистр промокода не важны.
func (c Cart) normalize() (Cart, error) {
	c.Items = slices.Clone(c.Items)
	slices.SortFunc(c.Items, func(a, b RequestedItem) int { return cmp.Compare(a.ProductID, b.ProductID) })
	if len(c.Items) > maxItems {
		return c, ValidationError{Field: "items", Reason: fmt.Sprintf("at most %d items", maxItems)}
	}
	for i, item := range c.Items {
		if item.Quantity < 1 || item.Quantity > maxQuantity {
			return c, ValidationError{Field: "quantity", Reason: fmt.Sprintf("from 1 to %d", maxQuantity)}
		}
		if i > 0 && c.Items[i-1].ProductID == item.ProductID {
			return c, ValidationError{Field: "product_id", Reason: "the product is listed twice"}
		}
	}
	if len(c.GiftBoxes) > maxGiftBoxes {
		return c, ValidationError{Field: "gift_boxes", Reason: fmt.Sprintf("at most %d gift boxes", maxGiftBoxes)}
	}
	c.GiftBoxes = slices.Clone(c.GiftBoxes)
	for i, box := range c.GiftBoxes {
		if _, ok := boxPrice(box.Size); !ok {
			return c, ValidationError{Field: "size", Reason: "no such box"}
		}
		if len(box.ProductIDs) != box.Size {
			return c, ValidationError{Field: "product_ids", Reason: fmt.Sprintf("the box holds exactly %d", box.Size)}
		}
		box.Message = strings.TrimSpace(box.Message)
		if utf8.RuneCountInString(box.Message) > maxMessageRunes || strings.ContainsRune(box.Message, 0) {
			return c, ValidationError{Field: "message", Reason: fmt.Sprintf("at most %d characters", maxMessageRunes)}
		}
		c.GiftBoxes[i] = box
	}
	c.PromoCode = NormalizePromoCode(c.PromoCode)
	return c, nil
}

func NormalizePromoCode(code string) string { return strings.ToUpper(strings.TrimSpace(code)) }

// Bottles складывает одинаковые напитки из товаров и наборов. Результат идёт по возрастанию id:
// два заказа с одинаковыми товарами не заблокируют друг друга в базе.
func (c Cart) Bottles() []RequestedItem {
	total := map[int]int{}
	for _, item := range c.Items {
		total[item.ProductID] += item.Quantity
	}
	for _, box := range c.GiftBoxes {
		for _, id := range box.ProductIDs {
			total[id]++
		}
	}
	var out []RequestedItem
	for _, id := range slices.Sorted(maps.Keys(total)) {
		out = append(out, RequestedItem{ProductID: id, Quantity: total[id]})
	}
	return out
}

// PromoCode это правила скидки. Задан либо процент, либо сумма.
type PromoCode struct {
	Code            string
	Percent         *int
	FixedAmount     *int64
	MinAmount       int64
	MaxUses         *int
	Used            int
	OncePerCustomer bool
	StartsAt        time.Time
	EndsAt          *time.Time
	CreatedAt       time.Time
}

type PromoReason string

const (
	PromoUnknown     PromoReason = "unknown"
	PromoExpired     PromoReason = "expired"
	PromoExhausted   PromoReason = "exhausted"
	PromoAlreadyUsed PromoReason = "already_used"
	PromoMinAmount   PromoReason = "min_amount"
)

// PromoError объясняет, почему промокод не подошёл.
type PromoError struct {
	Reason    PromoReason
	MinAmount int64 // для PromoMinAmount
}

func (e PromoError) Error() string {
	return "промокод не подошёл: " + string(e.Reason)
}

// PriceChangedError: пока покупатель смотрел корзину, сумма стала другой.
type PriceChangedError struct{ Amount int64 }

func (e PriceChangedError) Error() string { return "сумма заказа изменилась" }

// Discount возвращает скидку или PromoError.
func (p PromoCode) Discount(subtotal int64, now time.Time) (int64, error) {
	switch {
	case now.Before(p.StartsAt):
		return 0, PromoError{Reason: PromoUnknown}
	case p.EndsAt != nil && !now.Before(*p.EndsAt):
		return 0, PromoError{Reason: PromoExpired}
	case p.MaxUses != nil && p.Used >= *p.MaxUses:
		return 0, PromoError{Reason: PromoExhausted}
	case subtotal < p.MinAmount:
		return 0, PromoError{Reason: PromoMinAmount, MinAmount: p.MinAmount}
	}
	var discount int64
	if p.Percent != nil {
		discount = subtotal * int64(*p.Percent) / 100 // деление целых чисел округляет вниз
	} else {
		discount = *p.FixedAmount
	}
	return max(0, min(discount, subtotal-minPayable)), nil
}

type QuoteLine struct {
	Product  Product
	Quantity int
}

type QuoteBox struct {
	Size     int
	Price    int64
	Message  string
	Products []Product
}

type QuotePromo struct {
	Code  string
	Error *PromoError // nil, если код применён
}

type Shortage struct {
	ProductID int
	Available int
}

type Quote struct {
	Items     []QuoteLine
	GiftBoxes []QuoteBox
	Shortages []Shortage
	Promo     *QuotePromo
	Subtotal  int64
	Discount  int64
}

// Quote считает корзину по тем же правилам, что и заказ, но ничего не резервирует.
func (s *Service) Quote(ctx context.Context, cart Cart, language string) (Quote, error) {
	var quote Quote
	cart, err := cart.normalize()
	if err != nil {
		return quote, err
	}
	bottles := cart.Bottles()
	ids := make([]int, len(bottles))
	for i, b := range bottles {
		ids[i] = b.ProductID
	}
	products, err := s.repo.ProductsByID(ctx, ids, language)
	if err != nil {
		return quote, err
	}
	for _, item := range cart.Items {
		if p, ok := products[item.ProductID]; ok {
			quote.Items = append(quote.Items, QuoteLine{Product: p, Quantity: item.Quantity})
			quote.Subtotal += p.Price * int64(item.Quantity)
		}
	}
	for _, box := range cart.GiftBoxes {
		price, _ := boxPrice(box.Size)
		line := QuoteBox{Size: box.Size, Price: price, Message: box.Message}
		quote.Subtotal += price
		for _, id := range box.ProductIDs {
			if p, ok := products[id]; ok {
				line.Products = append(line.Products, p)
				quote.Subtotal += p.Price
			}
		}
		quote.GiftBoxes = append(quote.GiftBoxes, line)
	}
	for _, b := range bottles {
		if p, ok := products[b.ProductID]; ok && p.Available < b.Quantity {
			quote.Shortages = append(quote.Shortages, Shortage{ProductID: p.ID, Available: p.Available})
		}
	}
	if cart.PromoCode != "" {
		quote.Promo = &QuotePromo{Code: cart.PromoCode}
		quote.Discount, err = s.discount(ctx, cart.PromoCode, quote.Subtotal)
		if rejected, ok := errors.AsType[PromoError](err); ok {
			quote.Promo.Error = &rejected
		} else if err != nil {
			return quote, err
		}
	}
	return quote, nil
}

func (s *Service) discount(ctx context.Context, code string, subtotal int64) (int64, error) {
	if !promoPattern.MatchString(code) {
		return 0, PromoError{Reason: PromoUnknown}
	}
	promo, err := s.repo.PromoCode(ctx, code)
	if err != nil {
		return 0, err
	}
	return promo.Discount(subtotal, time.Now())
}
