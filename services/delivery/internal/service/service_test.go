package service

import (
	"errors"
	"testing"
	"time"
)

var (
	now  = time.Date(2027, 1, 15, 3, 0, 0, 0, time.UTC) // 10:00 на острове
	zone = time.FixedZone("UTC+7", 7*3600)
	home = Plan{Slot: now.Add(time.Hour), To: Point{600, 400}, Address: "Palm street 7"}
)

func planned(t *testing.T) *Delivery {
	t.Helper()
	d := &Delivery{ID: "1", Status: AwaitingSlot}
	if err := d.plan(home, now); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestPath(t *testing.T) {
	d := planned(t)
	steps := []struct {
		name string
		do   func() error
		err  error
		want Status
	}{
		{"чужой не выезжает", func() error { return d.start("a", now) }, ErrNotFound, Scheduled},
		{"взял", func() error { return d.take("a", now) }, nil, Assigned},
		{"взял ещё раз", func() error { return d.take("a", now) }, nil, Assigned},
		{"второй опоздал", func() error { return d.take("b", now) }, ErrAlreadyTaken, Assigned},
		{"перенести уже нельзя", func() error { return d.plan(home, now) }, ErrNotPlannable, Assigned},
		{"отдать до выезда нельзя", func() error { return d.complete("a", now) }, ErrWrongStatus, Assigned},
		{"выехал", func() error { return d.start("a", now) }, nil, OnTheWay},
		{"не отдал", func() error { return d.fail("a", NobodyHome, now) }, nil, AwaitingSlot},
		{"новое время", func() error { return d.plan(home, now) }, nil, Scheduled},
		{"взял другой", func() error { return d.take("b", now) }, nil, Assigned},
		{"первый больше не при чём", func() error { return d.start("a", now) }, ErrNotFound, Assigned},
		{"выехал другой", func() error { return d.start("b", now) }, nil, OnTheWay},
		{"отдал", func() error { return d.complete("b", now) }, nil, Delivered},
		{"отдал ещё раз", func() error { return d.complete("b", now) }, nil, Delivered},
		{"отнять отданное нельзя", func() error { return d.release(now) }, ErrNotReleasable, Delivered},
		{"отменить отданное нельзя", func() error { d.cancel(now); return nil }, nil, Delivered},
	}
	for _, s := range steps {
		if err := s.do(); !errors.Is(err, s.err) || d.Status != s.want {
			t.Fatalf("%s: %v, статус %s", s.name, err, d.Status)
		}
	}
	if d.FailedAttempts != 1 || d.FailureReason != nil {
		t.Fatalf("%+v", d)
	}
}

func TestMove(t *testing.T) {
	d := planned(t)
	d.take("a", now)
	d.start("a", now)
	at := func(s int) Location { return Location{Point{s, s}, now.Add(time.Duration(s) * time.Second)} }
	for _, c := range []struct {
		name string
		l    Location
		want bool
	}{
		{"первая точка, даже если часы курьера отстают", at(-3), true},
		{"вперёд", at(2), true},
		{"повтор", at(2), false},
		{"запоздала", at(1), false},
		{"из будущего", at(60), false},
	} {
		if ok, err := d.move("a", c.l, now); ok != c.want || err != nil {
			t.Errorf("%s: %v %v", c.name, ok, err)
		}
	}
	d.cancel(now)
	if _, err := d.move("a", at(3), now); !errors.Is(err, ErrCancelled) {
		t.Errorf("отменённая: %v", err)
	}
}

func TestSlotMoves(t *testing.T) {
	first, second := now, now.Add(2*time.Hour)
	in := func(s Status, slot *time.Time) *Delivery { return &Delivery{Status: s, Slot: slot} }
	for _, c := range []struct {
		name          string
		before, after *Delivery
		free, take    *time.Time
	}{
		{"выбрал время", in(AwaitingSlot, nil), in(Scheduled, &first), nil, &first},
		{"перенёс", in(Scheduled, &first), in(Scheduled, &second), &first, &second},
		{"поменял только адрес", in(Scheduled, &first), in(Scheduled, &first), nil, nil},
		{"отдали", in(OnTheWay, &first), in(Delivered, &first), nil, nil},
		{"не отдали", in(OnTheWay, &first), in(AwaitingSlot, nil), &first, nil},
		{"отменили", in(Assigned, &first), in(Cancelled, &first), &first, nil},
		{"забрали у курьера", in(OnTheWay, &first), in(Scheduled, &first), nil, nil},
	} {
		if free, take := SlotMoves(c.before, c.after); free != c.free || take != c.take {
			t.Errorf("%s: %v %v", c.name, free, take)
		}
	}
}

func TestPlanValidate(t *testing.T) {
	for _, c := range []struct {
		name string
		to   Point
		text string
		err  error
	}{
		{"граница зоны", Point{950, 500}, "a", nil},
		{"за границей", Point{951, 500}, "a", ErrOutsideZone},
		{"угол карты", Point{0, 0}, "a", ErrOutsideZone},
		{"вне карты", Point{500, 1001}, "a", ValidationError{"address", "x and y from 0 to 1000"}},
		{"нет адреса", Point{500, 500}, "  ", ValidationError{"address.text", "from 1 to 200 characters"}},
	} {
		if err := (&Plan{To: c.to, Address: c.text}).validate(); !errors.Is(err, c.err) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

func TestCalendar(t *testing.T) {
	c := Calendar{Zone: zone, Capacity: 5}
	starts := c.upcoming(now) // 10:00 на острове: слот 10:00 уже начался
	if len(starts) != 4+6+6 || !starts[0].Equal(now.Add(2*time.Hour)) {
		t.Fatalf("%d слотов, первый %v", len(starts), starts[0])
	}
	for _, v := range []struct {
		name string
		at   time.Time
		err  error
	}{
		{"ближайший", starts[0], nil},
		{"уже начался", now, ErrSlotClosed},
		{"не из расписания", now.Add(time.Hour), ValidationError{}},
		{"слишком далеко", now.AddDate(0, 0, 3), ValidationError{}},
		{"ночью", now.Add(12 * time.Hour), ValidationError{}},
	} {
		err := c.check(v.at, now)
		if _, bad := errors.AsType[ValidationError](v.err); bad {
			if _, got := errors.AsType[ValidationError](err); !got {
				t.Errorf("%s: %v", v.name, err)
			}
		} else if !errors.Is(err, v.err) {
			t.Errorf("%s: %v", v.name, err)
		}
	}
}
