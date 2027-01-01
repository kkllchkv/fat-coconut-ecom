package events

import (
	"errors"
	"os"
	"testing"
)

const id = "7b0e6c1e-5d0f-4c55-9a53-0f5b1c1f8a17"

func TestParse(t *testing.T) {
	for name, refunded := range map[string]bool{"payment.succeeded": false, "payment.refunded": true} {
		raw, err := os.ReadFile("../../../../contracts/events/examples/" + name + ".v1.json")
		if os.IsNotExist(err) {
			t.Skip("контрактов рядом нет: тест запущен внутри образа")
		}
		if p, err := Parse(raw); err != nil || p.Refunded != refunded || p.OrderID == "" {
			t.Fatalf("%s: %+v, %v", name, p, err)
		}
	}
	head := `{"event_id":"` + id + `","version":1,"event_type":`
	for _, raw := range []string{
		head + `"payment.failed","data":{}}`,
		head + `"payment.succeeded","data":{"order_id":"` + id + `"}}`,
		head + `"payment.refunded","data":{"order_id":"` + id + `","fully_refunded":false}}`,
	} {
		if _, err := Parse([]byte(raw)); !errors.Is(err, ErrSkip) {
			t.Errorf("%s: %v", raw, err)
		}
	}
	for _, raw := range []string{
		`{`, `{}`, head + `"payment.succeeded","data":{"order_id":"1","user_id":"` + id + `"}}`,
		head + `"payment.succeeded","data":{"order_id":"` + id + `","user_id":"1"}}`,
		`{"event_id":"` + id + `","version":2,"event_type":"payment.succeeded","data":{}}`,
	} {
		if _, err := Parse([]byte(raw)); err == nil || errors.Is(err, ErrSkip) {
			t.Errorf("%s: %v", raw, err)
		}
	}
}
