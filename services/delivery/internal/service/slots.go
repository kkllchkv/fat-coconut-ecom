package service

import "time"

type Slot struct {
	StartsAt  time.Time
	Available int
}

// upcoming перечисляет начала слотов, которые ещё не начались: сегодня и два следующих дня
// по времени острова.
func (c Calendar) upcoming(now time.Time) []time.Time {
	var out []time.Time
	year, month, day := now.In(c.Zone).Date()
	for d := range slotDaysAhead {
		for hour := firstSlotHour; hour < lastSlotHour; hour += int(SlotLength / time.Hour) {
			if start := time.Date(year, month, day+d, hour, 0, 0, 0, c.Zone); start.After(now) {
				out = append(out, start.UTC())
			}
		}
	}
	return out
}

// Calendar знает, по какому времени работает магазин и сколько доставок помещается в слот.
type Calendar struct {
	Zone     *time.Location
	Capacity int
}

// check различает слот, который уже начался, и время, которого в расписании нет.
func (c Calendar) check(start, now time.Time) error {
	for _, s := range c.upcoming(now) {
		if s.Equal(start) {
			return nil
		}
	}
	local := start.In(c.Zone)
	onGrid := local.Hour() >= firstSlotHour && local.Hour() < lastSlotHour && (local.Hour()-firstSlotHour)%2 == 0 &&
		local.Equal(time.Date(local.Year(), local.Month(), local.Day(), local.Hour(), 0, 0, 0, c.Zone))
	if onGrid && !start.After(now) {
		return ErrSlotClosed
	}
	return ValidationError{"slot_starts_at", "choose one of GET /api/deliveries/slots"}
}
