// Package gateway ходит в платёжный шлюз по контракту contracts/openapi/gateway.yaml
// и проверяет подпись его вебхуков.
package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/kkllchkv/fat-coconut-ecom/services/payments/internal/service"
)

type Client struct {
	baseURL    string
	apiKey     string
	webhookURL string
	http       *http.Client
}

func NewClient(baseURL, apiKey, webhookURL string, timeout time.Duration) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"), apiKey: apiKey, webhookURL: webhookURL,
		http: &http.Client{Timeout: timeout},
	}
}

func (c *Client) CreateSession(ctx context.Context, p service.Payment, returnURL string) (service.Session, error) {
	body, err := json.Marshal(map[string]any{
		"payment_id": p.ID, "user_id": p.UserID, "amount": p.Amount, "currency": p.Currency,
		"return_url": returnURL, "webhook_url": c.webhookURL,
	})
	if err != nil {
		return service.Session{}, err
	}
	return c.do(ctx, http.MethodPost, "/v1/sessions", p.ID, body)
}

func (c *Client) Session(ctx context.Context, id string) (service.Session, error) {
	return c.do(ctx, http.MethodGet, "/v1/sessions/"+url.PathEscape(id), "", nil)
}

func (c *Client) ExpireSession(ctx context.Context, id string) (service.Session, error) {
	return c.do(ctx, http.MethodPost, "/v1/sessions/"+url.PathEscape(id)+"/expire", "", nil)
}

func (c *Client) do(ctx context.Context, method, path, idempotencyKey string, body []byte) (service.Session, error) {
	var session service.Session
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return session, err
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", "application/json")
	if idempotencyKey != "" {
		req.Header.Set("Idempotency-Key", idempotencyKey)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return session, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return session, err
	}
	switch resp.StatusCode {
	case http.StatusOK, http.StatusCreated:
	case http.StatusNotFound:
		return session, service.ErrSessionNotFound
	default:
		return session, fmt.Errorf("шлюз ответил %d", resp.StatusCode)
	}
	var out struct {
		ID          string  `json:"id"`
		Status      string  `json:"status"`
		CheckoutURL string  `json:"checkout_url"`
		Reason      *string `json:"reason"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return session, fmt.Errorf("ответ шлюза: %w", err)
	}
	session = service.Session{ID: out.ID, Status: service.SessionStatus(out.Status), CheckoutURL: out.CheckoutURL}
	if out.Reason != nil {
		session.Reason = *out.Reason
	}
	// Отказ без причины нельзя пропустить дальше: пустая причина значит успех.
	if session.ID == "" || (session.Status == service.SessionFailed && session.Reason == "") {
		return session, fmt.Errorf("неполный ответ шлюза")
	}
	return session, nil
}
