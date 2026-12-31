package gateway

import (
	"errors"
	"testing"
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
			g := New(func(string, string, Webhook) { sent++ })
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
	g := New(func(string, string, Webhook) {})
	s, created := g.Create(paymentID, NewSession{})
	if again, repeated := g.Create(paymentID, NewSession{}); !created || repeated || again.ID != s.ID {
		t.Fatal("повтор с тем же ключом должен вернуть ту же сессию")
	}
	g.Pay(s.ID, "4242424242424242")
	if got, _ := g.Expire(s.ID); got.Status != StatusSucceeded {
		t.Fatalf("статус оплаченной сессии изменился: %s", got.Status)
	}
}
