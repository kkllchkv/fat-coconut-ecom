// Package gateway ходит в платёжный шлюз по контракту contracts/openapi/gateway.yaml
// и проверяет подпись его вебхуков.
package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/kkllchkv/fat-coconut-ecom/services/payments/internal/service"
	"github.com/kkllchkv/fat-coconut-ecom/services/payments/internal/tracing"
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
		http: &http.Client{Timeout: timeout, Transport: tracing.Transport{}},
	}
}

func (c *Client) CreateSession(ctx context.Context, p service.Payment, a service.Attempt, returnURL string) (service.Session, error) {
	return c.session(ctx, http.MethodPost, "/v1/sessions", a.ID, map[string]any{
		"payment_id": a.ID, "user_id": p.UserID, "amount": p.Amount, "currency": p.Currency, "language": p.Language,
		"return_url": returnURL, "webhook_url": c.webhookURL,
	})
}

func (c *Client) Session(ctx context.Context, id string) (service.Session, error) {
	return c.session(ctx, http.MethodGet, "/v1/sessions/"+url.PathEscape(id), "", nil)
}

func (c *Client) ExpireSession(ctx context.Context, id string) (service.Session, error) {
	return c.session(ctx, http.MethodPost, "/v1/sessions/"+url.PathEscape(id)+"/expire", "", nil)
}

func (c *Client) session(ctx context.Context, method, path, idempotencyKey string, body any) (service.Session, error) {
	var out struct {
		ID          string                `json:"id"`
		Status      service.SessionStatus `json:"status"`
		CheckoutURL string                `json:"checkout_url"`
		Reason      string                `json:"reason"`
		Captured    *int64                `json:"captured_amount"`
	}
	status, err := c.do(ctx, method, path, idempotencyKey, body, &out)
	if status == http.StatusNotFound {
		return service.Session{}, service.ErrSessionNotFound
	}
	if err != nil {
		return service.Session{}, err
	}
	// Отказ без причины и успех без суммы дальше не пропускаем.
	if out.ID == "" || (out.Status == service.SessionFailed && out.Reason == "") ||
		(out.Status == service.SessionSucceeded && out.Captured == nil) {
		return service.Session{}, errIncomplete
	}
	session := service.Session{ID: out.ID, Status: out.Status, CheckoutURL: out.CheckoutURL, Reason: out.Reason}
	if out.Captured != nil {
		session.Captured = *out.Captured
	}
	return session, nil
}

// CreateRefund: ключ идемпотентности это номер возврата, поэтому повтор денег второй раз не вернёт.
func (c *Client) CreateRefund(ctx context.Context, r service.Refund, sessionID string) (service.GatewayRefund, error) {
	return c.refund(ctx, http.MethodPost, "/v1/refunds", r.ID, map[string]any{"session_id": sessionID, "amount": r.Amount})
}

func (c *Client) Refund(ctx context.Context, id string) (service.GatewayRefund, error) {
	return c.refund(ctx, http.MethodGet, "/v1/refunds/"+url.PathEscape(id), "", nil)
}

func (c *Client) refund(ctx context.Context, method, path, idempotencyKey string, body any) (service.GatewayRefund, error) {
	var out struct {
		ID     string               `json:"id"`
		Status service.RefundStatus `json:"status"`
	}
	status, err := c.do(ctx, method, path, idempotencyKey, body, &out)
	if status == http.StatusNotFound || status == http.StatusConflict {
		return service.GatewayRefund{}, service.ErrRefundRejected
	}
	if err == nil && (out.ID == "" || out.Status == "") {
		err = errIncomplete
	}
	return service.GatewayRefund{ID: out.ID, Status: out.Status}, err
}

func (c *Client) Registry(ctx context.Context, from, to time.Time) (time.Time, []service.Operation, error) {
	var out struct {
		StartedAt time.Time `json:"started_at"`
		Items     []struct {
			Operation   string    `json:"operation"`
			OperationID string    `json:"operation_id"`
			Status      string    `json:"status"`
			Amount      int64     `json:"amount"`
			FinishedAt  time.Time `json:"finished_at"`
		} `json:"items"`
	}
	query := url.Values{"from": {from.UTC().Format(time.RFC3339Nano)}, "to": {to.UTC().Format(time.RFC3339Nano)}}
	if _, err := c.do(ctx, http.MethodGet, "/v1/registry?"+query.Encode(), "", nil, &out); err != nil {
		return time.Time{}, nil, err
	}
	ops := make([]service.Operation, len(out.Items))
	for i, item := range out.Items {
		ops[i] = service.Operation{Kind: item.Operation, ID: item.OperationID, Status: item.Status, Amount: item.Amount, FinishedAt: item.FinishedAt}
	}
	return out.StartedAt, ops, nil
}

var errIncomplete = errors.New("неполный ответ шлюза")

// do возвращает код ответа и ошибку, если это не 200 и не 201. Код 0 значит, что ответа не было.
func (c *Client) do(ctx context.Context, method, path, idempotencyKey string, in, out any) (int, error) {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return 0, err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", "application/json")
	if idempotencyKey != "" {
		req.Header.Set("Idempotency-Key", idempotencyKey)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return 0, err
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return resp.StatusCode, fmt.Errorf("шлюз ответил %d", resp.StatusCode)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return 0, fmt.Errorf("ответ шлюза: %w", err)
	}
	return resp.StatusCode, nil
}
