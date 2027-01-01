// Package service решает, кому, когда и кто везёт заказ.
// Про Kafka, SQL, HTTP и gRPC этот слой ничего не знает.
package service

import (
	"context"
	"errors"
	"time"
)

var (
	ErrNotFound      = errors.New("доставки нет")
	ErrNotPlannable  = errors.New("доставку уже взял курьер")
	ErrOutsideZone   = errors.New("адрес вне зоны доставки")
	ErrSlotFull      = errors.New("в слоте нет мест")
	ErrSlotClosed    = errors.New("слот уже начался")
	ErrAlreadyTaken  = errors.New("доставку взял другой курьер")
	ErrWrongStatus   = errors.New("действие не подходит к статусу")
	ErrCancelled     = errors.New("доставку отменили")
	ErrNotReleasable = errors.New("у доставки нет курьера")
)

type ValidationError struct{ Field, Reason string }

func (e ValidationError) Error() string { return e.Field + ": " + e.Reason }

type Filter struct {
	Status        string
	LateOnly      bool
	Limit, Offset int
}

// Event это событие для других сервисов.
type Event string

const (
	Started   Event = "delivery.started"
	Completed Event = "delivery.completed"
	Failed    Event = "delivery.failed"
)

type Repository interface {
	// Create и Cancel запоминают eventID, поэтому повтор события ничего не меняет.
	Create(ctx context.Context, eventID, orderID, userID string) (applied bool, err error)
	Cancel(ctx context.Context, eventID, orderID string, rule func(*Delivery)) (deliveryID string, applied bool, err error)
	// Change берёт доставку под блокировку, применяет правило и вместе с ней сохраняет места в слотах и событие.
	Change(ctx context.Context, id string, capacity int, rule func(*Delivery) (Event, error)) (Delivery, error)
	ByOrder(ctx context.Context, userID, orderID string) (Delivery, error)
	ByID(ctx context.Context, userID, id string) (Delivery, error)
	Available(ctx context.Context) ([]Delivery, error)
	Active(ctx context.Context, courierID string) ([]Delivery, error)
	All(ctx context.Context, f Filter, lateBefore time.Time) ([]Delivery, int, error)
	Booked(ctx context.Context, from time.Time) (map[int64]int, error)
}

// Live рассказывает открытым страницам, что изменилось.
type Live interface {
	Changed(ctx context.Context, deliveryID string)
	Moved(ctx context.Context, deliveryID string, l Location)
}

type Service struct {
	repo     Repository
	live     Live
	calendar Calendar
}

// clock округляет время до микросекунд: точнее PostgreSQL не хранит, и ответы иначе бы расходились.
func clock() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }

func New(repo Repository, live Live, calendar Calendar) *Service {
	return &Service{repo: repo, live: live, calendar: calendar}
}

func (s *Service) Zone() string { return s.calendar.Zone.String() }

func (s *Service) Paid(ctx context.Context, eventID, orderID, userID string) (bool, error) {
	return s.repo.Create(ctx, eventID, orderID, userID)
}

func (s *Service) Refunded(ctx context.Context, eventID, orderID string) (bool, error) {
	id, applied, err := s.repo.Cancel(ctx, eventID, orderID, func(d *Delivery) { d.cancel(clock()) })
	if applied && id != "" {
		s.live.Changed(ctx, id)
	}
	return applied, err
}

func (s *Service) Slots(ctx context.Context) ([]Slot, error) {
	now := clock()
	booked, err := s.repo.Booked(ctx, now)
	if err != nil {
		return nil, err
	}
	starts := s.calendar.upcoming(now)
	out := make([]Slot, len(starts))
	for i, start := range starts {
		out[i] = Slot{StartsAt: start, Available: max(s.calendar.Capacity-booked[start.Unix()], 0)}
	}
	return out, nil
}

func (s *Service) ByOrder(ctx context.Context, userID, orderID string) (Delivery, error) {
	return s.repo.ByOrder(ctx, userID, orderID)
}

func (s *Service) ByID(ctx context.Context, userID, id string) (Delivery, error) {
	return s.repo.ByID(ctx, userID, id)
}

func (s *Service) Plan(ctx context.Context, userID, id string, p Plan) (Delivery, error) {
	if err := p.validate(); err != nil {
		return Delivery{}, err
	}
	p.Slot = p.Slot.UTC()
	return s.change(ctx, id, func(d *Delivery, now time.Time) (Event, error) {
		if d.UserID != userID {
			return "", ErrNotFound
		}
		// Слот, который уже выбран, можно оставить и после его начала: покупатель поправляет адрес.
		if d.Slot == nil || !d.Slot.Equal(p.Slot) {
			if err := s.calendar.check(p.Slot, now); err != nil {
				return "", err
			}
		}
		return "", d.plan(p, now)
	})
}

func (s *Service) Available(ctx context.Context) ([]Delivery, error) { return s.repo.Available(ctx) }

func (s *Service) Active(ctx context.Context, courierID string) ([]Delivery, error) {
	return s.repo.Active(ctx, courierID)
}

func (s *Service) Take(ctx context.Context, courierID, id string) (Delivery, error) {
	return s.change(ctx, id, func(d *Delivery, now time.Time) (Event, error) { return "", d.take(courierID, now) })
}

func (s *Service) Start(ctx context.Context, courierID, id string) (Delivery, error) {
	return s.change(ctx, id, func(d *Delivery, now time.Time) (Event, error) {
		was := d.Status
		return changedTo(d, was, Started, d.start(courierID, now))
	})
}

func (s *Service) Complete(ctx context.Context, courierID, id string) (Delivery, error) {
	return s.change(ctx, id, func(d *Delivery, now time.Time) (Event, error) {
		was := d.Status
		return changedTo(d, was, Completed, d.complete(courierID, now))
	})
}

func (s *Service) Fail(ctx context.Context, courierID, id, reason string) (Delivery, error) {
	return s.change(ctx, id, func(d *Delivery, now time.Time) (Event, error) {
		was := d.Status
		return changedTo(d, was, Failed, d.fail(courierID, reason, now))
	})
}

// changedTo: повтор того же действия второго события не создаёт.
func changedTo(d *Delivery, was Status, event Event, err error) (Event, error) {
	if err != nil || d.Status == was {
		return "", err
	}
	return event, nil
}

func (s *Service) Move(ctx context.Context, courierID, id string, l Location) (bool, error) {
	accepted := false
	_, err := s.repo.Change(ctx, id, s.calendar.Capacity, func(d *Delivery) (Event, error) {
		var err error
		accepted, err = d.move(courierID, l, clock())
		return "", err
	})
	if err != nil {
		return false, err
	}
	if accepted {
		s.live.Moved(ctx, id, l)
	}
	return accepted, nil
}

func (s *Service) All(ctx context.Context, f Filter) ([]Delivery, int, error) {
	return s.repo.All(ctx, f, time.Now().Add(-SlotLength))
}

func (s *Service) Release(ctx context.Context, id string) (Delivery, error) {
	return s.change(ctx, id, func(d *Delivery, now time.Time) (Event, error) { return "", d.release(now) })
}

func (s *Service) change(ctx context.Context, id string, rule func(*Delivery, time.Time) (Event, error)) (Delivery, error) {
	d, err := s.repo.Change(ctx, id, s.calendar.Capacity, func(d *Delivery) (Event, error) { return rule(d, clock()) })
	if err == nil {
		s.live.Changed(ctx, id)
	}
	return d, err
}
