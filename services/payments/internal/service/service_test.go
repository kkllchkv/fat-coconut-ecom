package service

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeRepo struct {
	Repository
	action string
	next   time.Time
}

func (r *fakeRepo) Open(_ context.Context, _ string, _ Session, next time.Time) error {
	r.action, r.next = "open", next
	return nil
}

func (r *fakeRepo) Postpone(_ context.Context, _ string, next time.Time) error {
	r.action, r.next = "postpone", next
	return nil
}

func (r *fakeRepo) Finish(_ context.Context, _, reason string) (bool, error) {
	r.action = "finish:" + reason
	return true, nil
}

type fakeGateway struct {
	session Session
	err     error
	called  string
}

func (g *fakeGateway) CreateSession(context.Context, Payment, string) (Session, error) {
	g.called = "create"
	return g.session, g.err
}

func (g *fakeGateway) Session(context.Context, string) (Session, error) {
	g.called = "get"
	return g.session, g.err
}

func (g *fakeGateway) ExpireSession(context.Context, string) (Session, error) {
	g.called = "expire"
	return g.session, g.err
}

func TestAdvance(t *testing.T) {
	now := time.Now()
	down := errors.New("нет связи")
	cases := []struct {
		name       string
		status     Status
		left       time.Duration // сколько осталось до конца срока
		session    Session
		err        error
		wantCall   string
		wantAction string
		wantNext   time.Duration
	}{
		{"сессия открыта", StatusCreated, time.Hour, Session{Status: SessionOpen}, nil, "create", "open", 30 * time.Second},
		{"сверка не позже конца срока", StatusCreated, 10 * time.Second, Session{Status: SessionOpen}, nil, "create", "open", 10 * time.Second},
		{"шлюз не ответил", StatusCreated, time.Hour, Session{}, down, "create", "postpone", 2 * time.Second},
		{"шлюз так и не ответил", StatusCreated, 0, Session{}, nil, "", "finish:gateway_unavailable", 0},
		{"покупатель думает", StatusPending, time.Hour, Session{Status: SessionOpen}, nil, "get", "postpone", 30 * time.Second},
		{"вебхук потерялся, оплачено", StatusPending, time.Hour, Session{Status: SessionSucceeded}, nil, "get", "finish:", 0},
		{"вебхук потерялся, отказ", StatusPending, time.Hour, Session{Status: SessionFailed, Reason: "card_declined"}, nil, "get", "finish:card_declined", 0},
		{"срок вышел", StatusPending, 0, Session{Status: SessionExpired}, nil, "expire", "finish:expired", 0},
		{"срок вышел, но успел оплатить", StatusPending, 0, Session{Status: SessionSucceeded}, nil, "expire", "finish:", 0},
		{"срок вышел, шлюз молчит", StatusPending, 0, Session{}, down, "expire", "postpone", 2 * time.Second},
		{"шлюз потерял сессию", StatusPending, 0, Session{}, ErrSessionNotFound, "expire", "finish:expired", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo, gw := &fakeRepo{}, &fakeGateway{session: c.session, err: c.err}
			s := New(repo, gw, Config{RetryInterval: 2 * time.Second, ReconcileInterval: 30 * time.Second})
			id := "ses_1"
			if err := s.advance(context.Background(), Payment{Status: c.status, SessionID: &id, ExpiresAt: now.Add(c.left)}, now); err != nil {
				t.Fatal(err)
			}
			if gw.called != c.wantCall || repo.action != c.wantAction {
				t.Fatalf("вызов %q, действие %q", gw.called, repo.action)
			}
			if c.wantNext > 0 && !repo.next.Equal(now.Add(c.wantNext)) {
				t.Fatalf("следующая проверка через %s", repo.next.Sub(now))
			}
		})
	}
}
