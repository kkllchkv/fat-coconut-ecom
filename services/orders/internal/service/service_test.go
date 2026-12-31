package service

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// captureRepo запоминает заказ, который service передал в хранилище.
type captureRepo struct {
	Repository
	got NewOrder
}

func (r *captureRepo) CreateOrder(_ context.Context, o NewOrder) (Order, bool, error) {
	r.got = o
	return Order{}, true, nil
}

func box(size, bottles int, message string) RequestedGiftBox {
	b := RequestedGiftBox{Size: size, Message: message}
	for range bottles {
		b.ProductIDs = append(b.ProductIDs, 1)
	}
	return b
}

func TestCreateOrderValidation(t *testing.T) {
	cases := []struct {
		name      string
		cart      Cart
		wantField string
	}{
		{"один товар", Cart{Items: []RequestedItem{{1, 1}}}, ""},
		{"только набор", Cart{GiftBoxes: []RequestedGiftBox{box(4, 4, strings.Repeat("ờ", 200))}}, ""},
		{"пусто", Cart{}, "items"},
		{"21 позиция", Cart{Items: make([]RequestedItem, 21)}, "items"},
		{"ноль штук", Cart{Items: []RequestedItem{{1, 0}}}, "quantity"},
		{"100 штук", Cart{Items: []RequestedItem{{1, 100}}}, "quantity"},
		{"товар дважды", Cart{Items: []RequestedItem{{1, 1}, {2, 1}, {1, 2}}}, "product_id"},
		{"нет такой коробки", Cart{GiftBoxes: []RequestedGiftBox{box(5, 5, "")}}, "size"},
		{"пустая ячейка", Cart{GiftBoxes: []RequestedGiftBox{box(4, 3, "")}}, "product_ids"},
		{"длинная открытка", Cart{GiftBoxes: []RequestedGiftBox{box(4, 4, strings.Repeat("ờ", 201))}}, "message"},
		{"4 набора", Cart{GiftBoxes: make([]RequestedGiftBox, 4)}, "gift_boxes"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, _, err := New(&captureRepo{}, nil, nil).CreateOrder(context.Background(), "u", "k", "en", c.cart)
			invalid, _ := errors.AsType[ValidationError](err)
			if invalid.Field != c.wantField || (c.wantField == "" && err != nil) {
				t.Fatalf("ожидали ошибку в поле %q, получили %v", c.wantField, err)
			}
		})
	}
}

func TestRequestHash(t *testing.T) {
	hash := func(cart Cart) []byte {
		repo := &captureRepo{}
		if _, _, err := New(repo, nil, nil).CreateOrder(context.Background(), "u", "k", "en", cart); err != nil {
			t.Fatal(err)
		}
		return repo.got.RequestHash
	}
	base := hash(Cart{Items: []RequestedItem{{1, 1}, {2, 3}}, PromoCode: "COCO10"})
	if !bytes.Equal(base, hash(Cart{Items: []RequestedItem{{2, 3}, {1, 1}}, PromoCode: " coco10 "})) {
		t.Fatal("порядок товаров и регистр промокода не должны менять хеш")
	}
	if bytes.Equal(base, hash(Cart{Items: []RequestedItem{{1, 1}, {2, 3}}})) {
		t.Fatal("без промокода это другой заказ")
	}
}

func TestBottles(t *testing.T) {
	cart := Cart{Items: []RequestedItem{{3, 2}}, GiftBoxes: []RequestedGiftBox{{Size: 4, ProductIDs: []int{3, 1, 3, 1}}}}
	got := cart.Bottles()
	if len(got) != 2 || got[0] != (RequestedItem{1, 2}) || got[1] != (RequestedItem{3, 4}) {
		t.Fatal(got)
	}
}

func TestDiscount(t *testing.T) {
	now := time.Now()
	past, soon := now.Add(-time.Hour), now.Add(time.Hour)
	ptr := func(n int) *int { return &n }
	fixed := int64(30000)
	cases := []struct {
		name     string
		promo    PromoCode
		subtotal int64
		want     int64
		reason   PromoReason
	}{
		{"процент округляется вниз", PromoCode{Percent: ptr(10)}, 25999, 2599, ""},
		{"сумма", PromoCode{FixedAmount: &fixed}, 50000, 30000, ""},
		{"остаётся рубль", PromoCode{FixedAmount: &fixed}, 20000, 19900, ""},
		{"сто процентов", PromoCode{Percent: ptr(100)}, 20000, 19900, ""},
		{"ещё не начался", PromoCode{Percent: ptr(10), StartsAt: soon}, 20000, 0, PromoUnknown},
		{"закончился", PromoCode{Percent: ptr(10), EndsAt: &past}, 20000, 0, PromoExpired},
		{"кончились применения", PromoCode{Percent: ptr(10), MaxUses: ptr(2), Used: 2}, 20000, 0, PromoExhausted},
		{"маленькая сумма", PromoCode{Percent: ptr(10), MinAmount: 20001}, 20000, 0, PromoMinAmount},
		{"ровно нужная сумма", PromoCode{Percent: ptr(10), MinAmount: 20000}, 20000, 2000, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := c.promo.Discount(c.subtotal, now)
			rejected, _ := errors.AsType[PromoError](err)
			if got != c.want || rejected.Reason != c.reason {
				t.Fatalf("скидка %d, ошибка %v", got, err)
			}
		})
	}
}
