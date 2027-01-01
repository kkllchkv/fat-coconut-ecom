package gateway

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/kkllchkv/fat-coconut-ecom/services/gateway/internal/tracing"
)

const webhookAttempts = 5

// Sender доставляет вебхуки с подписью и повторами.
type Sender struct {
	ctx    context.Context
	secret []byte
	delay  time.Duration // задержка в режиме delayed
	client *http.Client
}

func NewSender(ctx context.Context, secret string, delay time.Duration) *Sender {
	return &Sender{ctx: ctx, secret: []byte(secret), delay: delay, client: &http.Client{Timeout: 5 * time.Second, Transport: tracing.Transport{}}}
}

// Send выполняет сценарий пользователя в фоне, чтобы покупатель не ждал.
func (s *Sender) Send(url, mode string, w Webhook) {
	ctx := tracing.Continue(s.ctx, w.Trace)
	if mode == "missing" {
		slog.InfoContext(ctx, "вебхук не отправлен по сценарию", "webhook_id", w.ID)
		return
	}
	go func() {
		if mode == "delayed" && !s.sleep(s.delay) {
			return
		}
		s.deliver(ctx, url, w)
		switch mode {
		case "duplicate":
			s.deliver(ctx, url, w)
		case "out_of_order":
			// Промежуточный статус приходит позже итога. Магазин не должен откатиться назад.
			s.deliver(ctx, url, Webhook{
				ID: newID("whk_"), Type: "session.processing", SessionID: w.SessionID, PaymentID: w.PaymentID,
				CreatedAt: w.CreatedAt.Add(-time.Second),
			})
		}
	}()
}

func (s *Sender) deliver(ctx context.Context, url string, w Webhook) {
	body, err := json.Marshal(w)
	if err != nil {
		slog.ErrorContext(ctx, "вебхук не собран", "error", err)
		return
	}
	pause := time.Second
	for attempt := 1; attempt <= webhookAttempts; attempt++ {
		err := s.post(ctx, url, body)
		if err == nil {
			slog.InfoContext(ctx, "вебхук доставлен", "webhook_id", w.ID, "payment_id", w.PaymentID, "attempt", attempt)
			return
		}
		slog.WarnContext(ctx, "вебхук не доставлен", "webhook_id", w.ID, "attempt", attempt, "error", err)
		if attempt == webhookAttempts || !s.sleep(pause) {
			return
		}
		pause *= 2
	}
}

func (s *Sender) post(ctx context.Context, url string, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Signature", Sign(s.secret, time.Now(), body))
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("магазин ответил %d", resp.StatusCode)
	}
	return nil
}

func (s *Sender) sleep(d time.Duration) bool {
	select {
	case <-s.ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// Sign собирает заголовок X-Signature: t=<unix-время>,v1=HMAC-SHA256(секрет, "<t>.<тело>").
func Sign(secret []byte, at time.Time, body []byte) string {
	t := strconv.FormatInt(at.Unix(), 10)
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(t + "."))
	mac.Write(body)
	return "t=" + t + ",v1=" + hex.EncodeToString(mac.Sum(nil))
}
