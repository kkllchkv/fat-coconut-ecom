package gateway

import (
	"errors"
	"testing"
	"time"
)

const paymentID = "0d3c9b8a-7f6e-4d5c-9b4a-392817161504"

func TestPay(t *testing.T) {
	cases := []struct {
		card       string
		wantErr    error
		wantStatus Status
		wantReason string
	}{
		{"4242 4242 4242 4242", nil, StatusSucceeded, ""},
		{"4000000000000002", nil, StatusFailed, "card_declined"},
		{"4000 0000 0000 9995", nil, StatusFailed, "insufficient_funds"},
		{"5555 5555 5555 4444", ErrUnknownCard, StatusOpen, ""},
	}
	for _, c := range cases {
		t.Run(c.card, func(t *testing.T) {
			sent := 0
			g := New(time.Millisecond, func(string, string, Webhook) { sent++ })
			s, _ := g.Create(paymentID, NewSession{PaymentID: paymentID})
			got, err := g.Pay(s.ID, c.card)
			if !errors.Is(err, c.wantErr) || got.Status != c.wantStatus || got.Reason != c.wantReason {
				t.Fatalf("получили %+v, %v", got, err)
			}
			if (err == nil) != (sent == 1) {
				t.Fatalf("отправлено вебхуков: %d", sent)
			}
			if err == nil {
				if _, err := g.Pay(s.ID, c.card); !errors.Is(err, ErrClosed) || sent != 1 {
					t.Fatalf("вторая оплата: %v, вебхуков %d", err, sent)
				}
			}
		})
	}
}

func TestExpireKeepsPaidSession(t *testing.T) {
	g := New(time.Millisecond, func(string, string, Webhook) {})
	s, created := g.Create(paymentID, NewSession{})
	if again, repeated := g.Create(paymentID, NewSession{}); !created || repeated || again.ID != s.ID {
		t.Fatal("повтор с тем же ключом должен вернуть ту же сессию")
	}
	g.Pay(s.ID, "4242424242424242")
	if got, _ := g.Expire(s.ID); got.Status != StatusSucceeded {
		t.Fatalf("статус оплаченной сессии изменился: %s", got.Status)
	}
}

func TestThreeDS(t *testing.T) {
	g := New(time.Millisecond, func(string, string, Webhook) {})
	pay := func(key string) string {
		s, _ := g.Create(key, NewSession{PaymentID: key, Amount: 500})
		if got, err := g.Pay(s.ID, threeDSCard); err != nil || got.Status != StatusOpen || !got.ThreeDS {
			t.Fatalf("получили %+v, %v", got, err)
		}
		return s.ID
	}
	first := pay("1")
	if _, err := g.Confirm(first, "0000"); !errors.Is(err, ErrWrongCode) {
		t.Fatal(err)
	}
	if got, err := g.Confirm(first, " 1234 "); err != nil || got.Status != StatusSucceeded || got.Captured != 500 {
		t.Fatalf("получили %+v, %v", got, err)
	}
	second := pay("2")
	g.Confirm(second, "0")
	g.Pay(second, threeDSCard) // счётчик не сбрасывается
	g.Confirm(second, "0")
	if got, err := g.Confirm(second, "0"); err != nil || got.Reason != reasonAuthFailed {
		t.Fatalf("получили %+v, %v", got, err)
	}
	if _, err := g.Confirm(second, threeDSCode); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestRefundLimit(t *testing.T) {
	g := New(time.Millisecond, func(string, string, Webhook) {})
	s, _ := g.Create(paymentID, NewSession{PaymentID: paymentID, Amount: 500})
	if _, _, err := g.Refund("k0", s.ID, 1); !errors.Is(err, ErrExceedsCaptured) {
		t.Fatal("неоплаченную сессию нельзя вернуть")
	}
	g.Pay(s.ID, "4242424242424242")
	first, created, err := g.Refund("k1", s.ID, 300)
	if err != nil || !created {
		t.Fatal(err)
	}
	if again, created, _ := g.Refund("K1", s.ID, 300); created || again.ID != first.ID {
		t.Fatal("повтор должен вернуть тот же возврат")
	}
	if _, _, err := g.Refund("k2", s.ID, 201); !errors.Is(err, ErrExceedsCaptured) {
		t.Fatal("вернули больше, чем списали")
	}
	if _, _, err := g.Refund("k3", s.ID, 200); err != nil {
		t.Fatal(err)
	}
	if _, ops := g.Registry(time.Time{}, time.Now().Add(time.Hour)); len(ops) != 3 {
		t.Fatalf("строк в реестре: %d", len(ops))
	}
}
