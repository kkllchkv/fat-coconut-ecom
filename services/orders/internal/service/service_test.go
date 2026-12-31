package service

import (
	"bytes"
	"context"
	"errors"
	"testing"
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

func TestCreateOrderValidation(t *testing.T) {
	cases := []struct {
		name      string
		items     []RequestedItem
		wantField string
	}{
		{"один товар", []RequestedItem{{1, 1}}, ""},
		{"пусто", nil, "items"},
		{"21 позиция", make([]RequestedItem, 21), "items"},
		{"ноль штук", []RequestedItem{{1, 0}}, "quantity"},
		{"100 штук", []RequestedItem{{1, 100}}, "quantity"},
		{"товар дважды", []RequestedItem{{1, 1}, {1, 2}}, "product_id"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, _, err := New(&captureRepo{}).CreateOrder(context.Background(), "u", "k", c.items)
			var invalid ValidationError
			errors.As(err, &invalid)
			if invalid.Field != c.wantField || (c.wantField == "" && err != nil) {
				t.Fatalf("ожидали ошибку в поле %q, получили %v", c.wantField, err)
			}
		})
	}
}

func TestRequestHashIgnoresItemOrder(t *testing.T) {
	hash := func(items ...RequestedItem) []byte {
		repo := &captureRepo{}
		if _, _, err := New(repo, nil).CreateOrder(context.Background(), "u", "k", items); err != nil {
			t.Fatal(err)
		}
		return repo.got.RequestHash
	}
	if !bytes.Equal(hash(RequestedItem{1, 1}, RequestedItem{2, 3}), hash(RequestedItem{2, 3}, RequestedItem{1, 1})) {
		t.Fatal("порядок товаров не должен менять хеш")
	}
	if bytes.Equal(hash(RequestedItem{1, 1}), hash(RequestedItem{1, 2})) {
		t.Fatal("другое количество должно менять хеш")
	}
}
