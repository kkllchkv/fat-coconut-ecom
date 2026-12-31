package events

import (
	"errors"
	"strings"
	"testing"
)

func TestParseOrder(t *testing.T) {
	const id = "c2a4f0de-8a0b-4a35-9d1e-0c3b5f6a7d10"
	valid := `{"event_id":"` + id + `","event_type":"order.created","version":1,"data":{"order_id":"` + id +
		`","user_id":"` + id + `","amount":100,"currency":"RUB","items":[],"new":1}}`
	cases := []struct {
		name, old, new string
		ok, unknown    bool
	}{
		{"верное", "", "", true, false},
		{"отмена", "order.created", "order.cancelled", true, false},
		{"чужой тип", "order.created", "order.shipped", false, true},
		{"не JSON", "{", "", false, false},
		{"новая версия", `"version":1`, `"version":2`, false, false},
		{"нет суммы", `"amount":100,`, "", false, false},
		{"сумма меньше нуля", "100", "-1", false, false},
		{"чужая валюта", "RUB", "USD", false, false},
		{"order_id не UUID", `"order_id":"` + id, `"order_id":"1`, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			o, err := ParseOrder([]byte(strings.Replace(valid, c.old, c.new, 1)))
			if (err == nil) != c.ok || errors.Is(err, ErrUnknownType) != c.unknown || (c.ok && (o.OrderID != id || *o.Amount != 100)) {
				t.Fatalf("получили %+v, %v", o, err)
			}
		})
	}
}
