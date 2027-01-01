package service

import (
	"strings"
	"time"
	"unicode/utf8"
)

// Правила доставки. Здесь нет ни базы, ни сети: repository отдаёт доставку под блокировкой,
// правило меняет её в памяти, а repository сохраняет результат одной транзакцией.

type Status string

const (
	AwaitingSlot Status = "AWAITING_SLOT" // покупатель ещё не выбрал время
	Scheduled    Status = "SCHEDULED"     // ждёт курьера
	Assigned     Status = "ASSIGNED"      // курьер забирает заказ
	OnTheWay     Status = "ON_THE_WAY"
	Delivered    Status = "DELIVERED"
	Cancelled    Status = "CANCELLED" // деньги за заказ вернули целиком
)

var Statuses = []Status{AwaitingSlot, Scheduled, Assigned, OnTheWay, Delivered, Cancelled}

const (
	NobodyHome   = "nobody_home"
	WrongAddress = "wrong_address"
)

const (
	zoneRadius    = 450
	maxAddress    = 200
	maxComment    = 200
	maxClockSkew  = 5 * time.Second // на столько часы курьера могут спешить
	SlotLength    = 2 * time.Hour
	firstSlotHour = 8
	lastSlotHour  = 20 // в это время заканчивается последний слот
	slotDaysAhead = 3
)

// Point это точка на карте острова: от 0 до 1000 по каждой оси.
type Point struct{ X, Y int }

// Shop: отсюда выезжает курьер.
var Shop = Point{500, 500}

// inZone: возим не дальше 450 от магазина, граница входит.
func (p Point) inZone() bool {
	dx, dy := p.X-Shop.X, p.Y-Shop.Y
	return dx*dx+dy*dy <= zoneRadius*zoneRadius
}

type Location struct {
	Point
	At time.Time
}

type Delivery struct {
	ID             string
	OrderID        string
	UserID         string
	Status         Status
	Slot           *time.Time // начало слота
	To             *Point
	Address        string
	Comment        string
	CourierID      *string
	Location       *Location
	FailedAttempts int
	FailureReason  *string
	DeliveredAt    *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// Late: слот закончился, а заказ ещё не привезли.
func (d *Delivery) Late(now time.Time) bool {
	switch d.Status {
	case Scheduled, Assigned, OnTheWay:
		return !now.Before(d.Slot.Add(SlotLength))
	}
	return false
}

// Plan это выбор покупателя.
type Plan struct {
	Slot    time.Time
	To      Point
	Address string
	Comment string
}

func (p *Plan) validate() error {
	p.Address, p.Comment = strings.TrimSpace(p.Address), strings.TrimSpace(p.Comment)
	switch {
	case p.Address == "" || utf8.RuneCountInString(p.Address) > maxAddress:
		return ValidationError{"address.text", "from 1 to 200 characters"}
	case utf8.RuneCountInString(p.Comment) > maxComment:
		return ValidationError{"comment", "at most 200 characters"}
	case p.To.X < 0 || p.To.X > 1000 || p.To.Y < 0 || p.To.Y > 1000:
		return ValidationError{"address", "x and y from 0 to 1000"}
	case !p.To.inZone():
		return ErrOutsideZone
	}
	return nil
}

// plan назначает или переносит доставку, пока её не взял курьер.
func (d *Delivery) plan(p Plan, now time.Time) error {
	if d.Status != AwaitingSlot && d.Status != Scheduled {
		return ErrNotPlannable
	}
	d.Status, d.Slot, d.To, d.Address, d.Comment, d.UpdatedAt = Scheduled, &p.Slot, &p.To, p.Address, p.Comment, now
	return nil
}

// take: повтор тем же курьером ничего не меняет, чужая доставка не отдаётся.
func (d *Delivery) take(courier string, now time.Time) error {
	switch {
	case d.Status == Scheduled:
		d.Status, d.CourierID, d.UpdatedAt = Assigned, &courier, now
		return nil
	case d.Status == Assigned && *d.CourierID == courier:
		return nil
	case d.Status == Assigned || d.Status == OnTheWay || d.Status == Delivered:
		return ErrAlreadyTaken
	case d.Status == Cancelled:
		return ErrCancelled
	}
	return ErrWrongStatus
}

// own проверяет, что доставку везёт этот курьер.
func (d *Delivery) own(courier string) error {
	switch {
	case d.CourierID == nil || *d.CourierID != courier:
		return ErrNotFound
	case d.Status == Cancelled:
		return ErrCancelled
	}
	return nil
}

func (d *Delivery) start(courier string, now time.Time) error {
	if err := d.own(courier); err != nil {
		return err
	}
	switch d.Status {
	case OnTheWay:
		return nil
	case Assigned:
		d.Status, d.UpdatedAt = OnTheWay, now
		return nil
	}
	return ErrWrongStatus
}

// move возвращает false, если точка запоздала или повторилась.
func (d *Delivery) move(courier string, l Location, now time.Time) (bool, error) {
	if err := d.own(courier); err != nil {
		return false, err
	}
	if d.Status != OnTheWay {
		return false, ErrWrongStatus
	}
	l.At = l.At.Truncate(time.Microsecond) // точнее база не хранит, и повтор показался бы новой точкой
	if d.Location != nil && !l.At.After(d.Location.At) || l.At.After(now.Add(maxClockSkew)) {
		return false, nil
	}
	d.Location = &l
	return true, nil
}

func (d *Delivery) complete(courier string, now time.Time) error {
	if err := d.own(courier); err != nil {
		return err
	}
	switch d.Status {
	case Delivered:
		return nil
	case OnTheWay:
		d.Status, d.DeliveredAt, d.FailureReason, d.UpdatedAt = Delivered, &now, nil, now
		return nil
	}
	return ErrWrongStatus
}

// fail возвращает доставку покупателю: он выберет новое время. Адрес остаётся как подсказка.
func (d *Delivery) fail(courier, reason string, now time.Time) error {
	if err := d.own(courier); err != nil {
		return err
	}
	if d.Status != OnTheWay {
		return ErrWrongStatus
	}
	d.Status, d.FailureReason, d.UpdatedAt = AwaitingSlot, &reason, now
	d.FailedAttempts++
	d.Slot, d.CourierID, d.Location = nil, nil, nil
	return nil
}

// release забирает доставку у пропавшего курьера. Это решает администратор.
func (d *Delivery) release(now time.Time) error {
	if d.Status != Assigned && d.Status != OnTheWay {
		return ErrNotReleasable
	}
	d.Status, d.CourierID, d.Location, d.UpdatedAt = Scheduled, nil, nil, now
	return nil
}

// cancel: деньги вернули целиком. Отданный заказ отменить уже нельзя.
func (d *Delivery) cancel(now time.Time) {
	if d.Status == Delivered || d.Status == Cancelled {
		return
	}
	d.Status, d.UpdatedAt = Cancelled, now
}

// holds: какой слот занимает доставка. Неудачная и отменённая место освобождают.
func (d *Delivery) holds() *time.Time {
	if d.Status == AwaitingSlot || d.Status == Cancelled {
		return nil
	}
	return d.Slot
}

// SlotMoves сравнивает слоты до и после правила: какой освободить и какой занять.
func SlotMoves(before, after *Delivery) (free, take *time.Time) {
	free, take = before.holds(), after.holds()
	if free != nil && take != nil && free.Equal(*take) {
		return nil, nil
	}
	return free, take
}
