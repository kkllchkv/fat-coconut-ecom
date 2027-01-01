package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

type fakeMailer struct {
	sent []Message
	err  error
}

func (f *fakeMailer) Send(_ context.Context, m Message) error {
	if f.err == nil {
		f.sent = append(f.sent, m)
	}
	return f.err
}

func TestDeliver(t *testing.T) {
	now := time.Now()
	soon := now.Add(time.Minute)
	buyer := &Recipient{Email: "a@b.co", Language: "en"}
	cases := []struct {
		name     string
		letter   Letter
		to       *Recipient
		mailErr  error
		want     Status
		wantNext time.Duration
	}{
		{"уходит", Letter{Kind: PaymentSucceeded}, buyer, nil, Sent, 0},
		{"адрес не известен", Letter{Kind: PaymentSucceeded}, nil, nil, Pending, 2 * time.Second},
		{"почта молчит", Letter{Kind: PaymentSucceeded, Attempts: 3}, buyer, errors.New("нет связи"), Pending, 16 * time.Second},
		{"пауза не больше предела", Letter{Kind: PaymentSucceeded, Attempts: 10}, buyer, errors.New("нет связи"), Pending, maxRetryDelay},
		{"попытки кончились", Letter{Kind: PaymentSucceeded, Attempts: maxAttempts - 1}, buyer, errors.New("нет связи"), Failed, 0},
		{"почта отказала", Letter{Kind: PaymentSucceeded}, buyer, fmt.Errorf("%w: 550", ErrRejected), Failed, 0},
		{"ссылка устарела", Letter{Kind: PasswordReset, Data: Data{Token: "t", ExpiresAt: &now}}, buyer, nil, Expired, 0},
		{"ссылка ещё живёт", Letter{Kind: PasswordReset, Data: Data{Token: "t", ExpiresAt: &soon}}, buyer, nil, Sent, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			letter := c.letter
			letter.Status = Pending
			letter.NextAt = &now
			mailer := &fakeMailer{err: c.mailErr}
			New(nil, mailer, Config{ShopURL: "http://shop", RetryDelay: 2 * time.Second}).deliver(context.Background(), &letter, c.to, now)
			if letter.Status != c.want || (len(mailer.sent) == 1) != (c.want == Sent) {
				t.Fatalf("%+v, писем %d", letter, len(mailer.sent))
			}
			if c.wantNext == 0 && letter.NextAt != nil || c.wantNext != 0 && !letter.NextAt.Equal(now.Add(c.wantNext)) {
				t.Fatalf("следующая попытка %v", letter.NextAt)
			}
			if (c.want == Sent || c.want == Expired) && letter.Data.Token != "" {
				t.Fatal("секретная ссылка должна быть забыта")
			}
		})
	}
}

func TestRender(t *testing.T) {
	s := New(nil, nil, Config{ShopURL: "http://shop"})
	order := Letter{ID: "1", Kind: PaymentRefunded, Data: Data{OrderID: "c2a4f0de-8a0b", Amount: 123456705}}
	en := s.render(order, Recipient{Email: "a@b.co", Language: "en"}, time.Now())
	vi := s.render(order, Recipient{Email: "a@b.co", Language: "vi"}, time.Now())
	if en.Subject != "Refund for order c2a4f0de" || !strings.Contains(en.Text, "₽1,234,567.05") || !strings.Contains(en.HTML, "http://shop/orders/c2a4f0de-8a0b") {
		t.Fatalf("%+v", en)
	}
	if !strings.Contains(vi.HTML, "1.234.567,05\u00a0₽") || !strings.Contains(vi.HTML, `lang="vi"`) {
		t.Fatalf("%+v", vi)
	}
	now := time.Now()
	for ttl, want := range map[time.Duration]string{
		15*time.Minute - time.Second: "expires in 15 minutes.", 30 * time.Minute: "expires in 30 minutes.", 20 * time.Second: "expires in 1 minute.",
	} {
		expires := now.Add(ttl)
		reset := s.render(Letter{Kind: PasswordReset, Data: Data{Token: "a-b_c", ExpiresAt: &expires}}, Recipient{Language: "en"}, now)
		if !strings.Contains(reset.Text, "http://shop/reset-password#token=a-b_c") || !strings.Contains(reset.Text, want) {
			t.Fatal(reset.Text)
		}
	}
}
