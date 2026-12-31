// Package handler принимает HTTP-запросы по контракту contracts/openapi/payments.yaml:
// статус платежа для покупателя и вебхук от шлюза.
package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/kkllchkv/fat-coconut-ecom/services/payments/internal/events"
	"github.com/kkllchkv/fat-coconut-ecom/services/payments/internal/gateway"
	"github.com/kkllchkv/fat-coconut-ecom/services/payments/internal/service"
)

const maxBodyBytes = 1 << 20 // 1 МБ

type TokenVerifier interface {
	Verify(token string) (userID string, err error)
}

type Handler struct {
	svc           *service.Service
	tokens        TokenVerifier
	webhookSecret []byte
	ready         func(ctx context.Context) error
}

func New(svc *service.Service, tokens TokenVerifier, webhookSecret string, ready func(ctx context.Context) error) *Handler {
	return &Handler{svc: svc, tokens: tokens, webhookSecret: []byte(webhookSecret), ready: ready}
}

func (h *Handler) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/payments", h.getPayment)
	mux.HandleFunc("POST /webhooks/gateway", h.webhook)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("GET /readyz", h.readyz)
	return logRequests(mux)
}

type paymentResponse struct {
	ID            string         `json:"id"`
	OrderID       string         `json:"order_id"`
	Status        service.Status `json:"status"`
	Amount        int64          `json:"amount"`
	Currency      string         `json:"currency"`
	CheckoutURL   *string        `json:"checkout_url"`
	FailureReason *string        `json:"failure_reason"`
	CreatedAt     time.Time      `json:"created_at"`
	UpdatedAt     time.Time      `json:"updated_at"`
}

func (h *Handler) getPayment(w http.ResponseWriter, r *http.Request) {
	scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	userID, err := h.tokens.Verify(token)
	if !strings.EqualFold(scheme, "Bearer") || err != nil {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Нет токена, он неверный или истёк", nil)
		return
	}
	orderID := r.URL.Query().Get("order_id")
	if !events.IsUUID(orderID) {
		invalid(w, "order_id", "нужен UUID")
		return
	}
	p, err := h.svc.PaymentByOrder(r.Context(), userID, orderID)
	if errors.Is(err, service.ErrPaymentNotFound) {
		writeError(w, http.StatusNotFound, "payment_not_found", "Событие о заказе ещё не обработано, либо заказ чужой", nil)
		return
	}
	if err != nil {
		internal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, paymentResponse{
		ID: p.ID, OrderID: p.OrderID, Status: p.Status, Amount: p.Amount, Currency: p.Currency,
		CheckoutURL: p.CheckoutURL, FailureReason: p.FailureReason,
		CreatedAt: p.CreatedAt.UTC(), UpdatedAt: p.UpdatedAt.UTC(),
	})
}

func (h *Handler) webhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		invalid(w, "body", "тело не прочитано или слишком большое")
		return
	}
	// Подпись считается от сырых байтов, поэтому проверяем её до разбора JSON.
	if !gateway.ValidSignature(h.webhookSecret, r.Header.Get("X-Signature"), body, time.Now()) {
		writeError(w, http.StatusUnauthorized, "invalid_signature", "Подпись неверна или устарела", nil)
		return
	}
	var in struct {
		Type      string  `json:"type"`
		SessionID string  `json:"session_id"`
		PaymentID string  `json:"payment_id"`
		Reason    *string `json:"reason"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		invalid(w, "body", "это не нужный JSON")
		return
	}
	if !events.IsUUID(in.PaymentID) {
		invalid(w, "payment_id", "нужен UUID")
		return
	}
	reason := ""
	switch in.Type {
	case "session.succeeded":
	case "session.failed":
		if in.Reason == nil || !slices.Contains([]string{"card_declined", "insufficient_funds"}, *in.Reason) {
			invalid(w, "reason", "card_declined или insufficient_funds")
			return
		}
		reason = *in.Reason
	default:
		invalid(w, "type", "session.succeeded или session.failed")
		return
	}
	err = h.svc.ApplyWebhook(r.Context(), in.PaymentID, in.SessionID, reason)
	if errors.Is(err, service.ErrPaymentNotFound) {
		invalid(w, "payment_id", "нет платежа с такой сессией")
		return
	}
	if err != nil {
		internal(w, r, err) // шлюз получит 500 и повторит вебхук
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (h *Handler) readyz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := h.ready(ctx); err != nil {
		slog.Warn("сервис не готов", "error", err)
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func invalid(w http.ResponseWriter, field, reason string) {
	writeError(w, http.StatusUnprocessableEntity, "validation_error", "Запрос не прошёл проверку",
		map[string]any{"field": field, "reason": reason})
}

func internal(w http.ResponseWriter, r *http.Request, err error) {
	slog.Error("внутренняя ошибка", "method", r.Method, "path", r.URL.Path, "error", err)
	writeError(w, http.StatusInternalServerError, "internal_error", "Внутренняя ошибка", nil)
}
