package events

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/kkllchkv/fat-coconut-ecom/services/notifications/internal/service"
)

// Примеры из contracts должны разбираться: это общий язык сервисов.
func TestParseContractExamples(t *testing.T) {
	cases := map[string]service.Kind{
		"password_reset.requested": service.PasswordReset,
		"payment.succeeded":        service.PaymentSucceeded,
		"payment.refunded":         service.PaymentRefunded,
		"delivery.started":         service.DeliveryStarted,
		"delivery.completed":       service.DeliveryCompleted,
		"delivery.failed":          service.DeliveryFailed,
		"user.changed":             "",
	}
	for name, kind := range cases {
		files, _ := filepath.Glob("../../../../contracts/events/examples/" + name + "*.json")
		if len(files) == 0 {
			t.Skip("контрактов рядом нет: тест запущен внутри образа")
		}
		raw, err := os.ReadFile(files[0])
		if err != nil {
			t.Fatal(err)
		}
		event, err := Parse(raw)
		if err != nil || event.Kind != kind || (kind == "") != (event.Recipient != nil) {
			t.Fatalf("%s: %+v, %v", name, event, err)
		}
	}
}

func TestParseBroken(t *testing.T) {
	const id = "7b0e6c1e-5d0f-4c55-9a53-0f5b1c1f8a17"
	skipped := []string{
		`{"event_id":"` + id + `","event_type":"payment.failed","version":1,"data":{}}`,
		`{"event_id":"` + id + `","event_type":"payment.succeeded","version":1,"data":{"order_id":"` + id + `","amount":5}}`,
	}
	for _, raw := range skipped {
		if _, err := Parse([]byte(raw)); !errors.Is(err, ErrSkip) {
			t.Errorf("%s: %v", raw, err)
		}
	}
	broken := []string{
		`{`, `{}`,
		`{"event_id":"` + id + `","event_type":"user.changed","version":2,"data":{}}`,
		`{"event_id":"` + id + `","event_type":"user.changed","version":1,"data":{"user_id":"` + id + `","email":"a@b.c","language":"xx"}}`,
		`{"event_id":"` + id + `","event_type":"password_reset.requested","version":1,"data":{"user_id":"` + id + `"}}`,
		`{"event_id":"` + id + `","event_type":"payment.refunded","version":1,"data":{"user_id":"` + id + `","amount":0}}`,
	}
	for _, raw := range broken {
		if _, err := Parse([]byte(raw)); err == nil || errors.Is(err, ErrSkip) {
			t.Errorf("%s: %v", raw, err)
		}
	}
}
