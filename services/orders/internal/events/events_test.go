package events

import (
	"errors"
	"testing"
)

func TestParsePayment(t *testing.T) {
	const id = "c2a4f0de-8a0b-4a35-9d1e-0c3b5f6a7d10"
	cases := []struct {
		name, value string
		ok, unknown bool
	}{
		{"верное", `{"event_id":"` + id + `","event_type":"payment.failed","version":1,"data":{"order_id":"` + id + `","new":1}}`, true, false},
		{"чужой тип", `{"event_id":"` + id + `","event_type":"payment.pending","version":1,"data":{}}`, false, true},
		{"возврат", `{"event_id":"` + id + `","event_type":"payment.refunded","version":1,"data":{"order_id":"` + id + `","refunded_total":5}}`, true, false},
		{"возврат без суммы", `{"event_id":"` + id + `","event_type":"payment.refunded","version":1,"data":{"order_id":"` + id + `"}}`, false, false},
		{"не JSON", `{oops`, false, false},
		{"JSON без полей", `{}`, false, false},
		{"новая версия", `{"event_id":"` + id + `","event_type":"payment.failed","version":2,"data":{"order_id":"` + id + `"}}`, false, false},
		{"нет data", `{"event_id":"` + id + `","event_type":"payment.failed","version":1}`, false, false},
		{"order_id не UUID", `{"event_id":"` + id + `","event_type":"payment.failed","version":1,"data":{"order_id":"1"}}`, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p, err := ParsePayment([]byte(c.value))
			if (err == nil) != c.ok || errors.Is(err, ErrUnknownType) != c.unknown || (c.ok && p.OrderID != id) {
				t.Fatalf("получили %+v, %v", p, err)
			}
		})
	}
}
