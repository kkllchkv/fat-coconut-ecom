// Package handler принимает HTTP-запросы по контракту contracts/openapi/payments.yaml:
// платёж для покупателя, вебхук от шлюза и действия администратора (admin.go).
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
	"github.com/kkllchkv/fat-coconut-ecom/services/payments/internal/token"
)

const maxBodyBytes = 1 << 20 // 1 МБ

// Причины, по которым банк отклоняет карту.
var declineReasons = []string{"card_declined", "insufficient_funds", "authentication_failed"}

type TokenVerifier interface {
	Verify(raw string) (token.User, error)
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
	mux.HandleFunc("GET /api/payments", h.withUser(h.getPayment))
	mux.HandleFunc("POST /api/payments/{id}/retry", h.withUser(h.retry))
	mux.HandleFunc("GET /api/admin/payments", h.withAdmin(h.adminPayment))
	mux.HandleFunc("GET /api/admin/payments/stuck", h.withAdmin(h.stuck))
	mux.HandleFunc("POST /api/admin/payments/{id}/refunds", h.withAdmin(h.createRefund))
	mux.HandleFunc("POST /api/admin/payments/{id}/recheck", h.withAdmin(h.recheck))
	mux.HandleFunc("POST /api/admin/payments/{id}/resolve", h.withAdmin(h.resolve))
	mux.HandleFunc("GET /api/admin/reconciliations", h.withAdmin(h.reconciliations))
	mux.HandleFunc("POST /api/admin/reconciliations", h.withAdmin(h.reconcile))
	mux.HandleFunc("POST /webhooks/gateway", h.webhook)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("GET /readyz", h.readyz)
	return logRequests(mux)
}

type paymentResponse struct {
	ID             string           `json:"id"`
	OrderID        string           `json:"order_id"`
	Status         service.Status   `json:"status"`
	Amount         int64            `json:"amount"`
	RefundedAmount int64            `json:"refunded_amount"`
	Currency       string           `json:"currency"`
	CheckoutURL    *string          `json:"checkout_url"`
	FailureReason  *string          `json:"failure_reason"`
	Attempt        int              `json:"attempt"`
	AttemptsLeft   int              `json:"attempts_left"`
	NeedsReview    bool             `json:"needs_review"`
	Refunds        []refundResponse `json:"refunds"`
	ExpiresAt      time.Time        `json:"expires_at"`
	CreatedAt      time.Time        `json:"created_at"`
	UpdatedAt      time.Time        `json:"updated_at"`
}

type refundResponse struct {
	ID        string               `json:"id"`
	Amount    int64                `json:"amount"`
	Kind      service.RefundKind   `json:"kind"`
	Status    service.RefundStatus `json:"status"`
	CreatedAt time.Time            `json:"created_at"`
	UpdatedAt time.Time            `json:"updated_at"`
}

func toPayment(c *service.Case) paymentResponse {
	p := c.Payment
	out := paymentResponse{
		ID: p.ID, OrderID: p.OrderID, Status: p.Status, Amount: p.Amount, RefundedAmount: p.RefundedAmount,
		Currency: p.Currency, FailureReason: p.FailureReason, Attempt: len(c.Attempts), AttemptsLeft: c.AttemptsLeft(), NeedsReview: c.NeedsReview(),
		Refunds: []refundResponse{}, ExpiresAt: p.ExpiresAt.UTC(), CreatedAt: p.CreatedAt.UTC(), UpdatedAt: p.UpdatedAt.UTC(),
	}
	if a := c.Active(); a != nil && p.Status == service.StatusPending {
		out.CheckoutURL = a.CheckoutURL
	}
	for _, r := range c.Refunds {
		out.Refunds = append(out.Refunds, toRefund(*r))
	}
	return out
}

func toRefund(r service.Refund) refundResponse {
	return refundResponse{ID: r.ID, Amount: r.Amount, Kind: r.Kind, Status: r.Status, CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC()}
}

func (h *Handler) getPayment(w http.ResponseWriter, r *http.Request, user token.User) {
	orderID := r.URL.Query().Get("order_id")
	if !events.IsUUID(orderID) {
		invalid(w, "order_id", "a UUID is required")
		return
	}
	c, err := h.svc.PaymentByOrder(r.Context(), user.ID, orderID)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toPayment(c))
}

func (h *Handler) retry(w http.ResponseWriter, r *http.Request, user token.User) {
	id, ok := paymentID(w, r)
	if !ok {
		return
	}
	c, created, err := h.svc.Retry(r.Context(), user.ID, id)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, createdOrOK(created), toPayment(c))
}

// paymentID читает номер из адреса. Неверный номер это просто несуществующий платёж.
func paymentID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !events.IsUUID(id) {
		writeServiceError(w, r, service.ErrPaymentNotFound)
		return "", false
	}
	return id, true
}

func createdOrOK(created bool) int {
	if created {
		return http.StatusCreated
	}
	return http.StatusOK
}

func (h *Handler) webhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		invalid(w, "body", "the body is unreadable or too large")
		return
	}
	// Подпись считается от сырых байтов, поэтому проверяем её до разбора JSON.
	if !gateway.ValidSignature(h.webhookSecret, r.Header.Get("X-Signature"), body, time.Now()) {
		writeError(w, http.StatusUnauthorized, "invalid_signature", "The signature is wrong or outdated", nil)
		return
	}
	var in struct {
		Type      string  `json:"type"`
		SessionID string  `json:"session_id"`
		PaymentID string  `json:"payment_id"` // для шлюза платёж это наша попытка
		Captured  *int64  `json:"captured_amount"`
		Reason    *string `json:"reason"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		invalid(w, "body", "not the expected JSON")
		return
	}
	if !events.IsUUID(in.PaymentID) {
		invalid(w, "payment_id", "a UUID is required")
		return
	}
	session := service.Session{ID: in.SessionID}
	switch in.Type {
	case "session.processing":
		session.Status = service.SessionProcessing
	case "session.succeeded":
		if in.Captured == nil || *in.Captured < 0 {
			invalid(w, "captured_amount", "the captured amount is required")
			return
		}
		session.Status, session.Captured = service.SessionSucceeded, *in.Captured
	case "session.failed":
		if in.Reason == nil || !slices.Contains(declineReasons, *in.Reason) {
			invalid(w, "reason", "one of: "+strings.Join(declineReasons, ", "))
			return
		}
		session.Status, session.Reason = service.SessionFailed, *in.Reason
	default:
		invalid(w, "type", "session.processing, session.succeeded or session.failed")
		return
	}
	err = h.svc.ApplyWebhook(r.Context(), in.PaymentID, session)
	if errors.Is(err, service.ErrPaymentNotFound) {
		invalid(w, "payment_id", "no payment with this session")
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
		slog.WarnContext(r.Context(), "сервис не готов", "error", err)
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// withUser пускает дальше только с действующим токеном.
func (h *Handler) withUser(next func(http.ResponseWriter, *http.Request, token.User)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		scheme, raw, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		user, err := h.tokens.Verify(raw)
		if !strings.EqualFold(scheme, "Bearer") || err != nil {
			writeError(w, http.StatusUnauthorized, "unauthorized", "The token is missing, wrong or expired", nil)
			return
		}
		next(w, r, user)
	}
}

func (h *Handler) withAdmin(next http.HandlerFunc) http.HandlerFunc {
	return h.withUser(func(w http.ResponseWriter, r *http.Request, user token.User) {
		if !user.Admin {
			writeError(w, http.StatusForbidden, "forbidden", "The admin role is required", nil)
			return
		}
		next(w, r)
	})
}

// writeServiceError сопоставляет ошибку из service с кодом ответа из контракта.
func writeServiceError(w http.ResponseWriter, r *http.Request, err error) {
	var exceeds service.ExceedsPaidError
	switch {
	case errors.Is(err, service.ErrPaymentNotFound):
		writeError(w, http.StatusNotFound, "payment_not_found", "Payment not found", nil)
	case errors.Is(err, service.ErrNotRetryable):
		writeError(w, http.StatusConflict, "payment_not_retryable", "The payment is finished or its time is up", nil)
	case errors.Is(err, service.ErrNotRefundable):
		writeError(w, http.StatusConflict, "payment_not_refundable", "The payment is not paid", nil)
	case errors.As(err, &exceeds):
		writeError(w, http.StatusConflict, "refund_exceeds_paid", "The refund exceeds what is left", map[string]any{"refundable": exceeds.Refundable})
	case errors.Is(err, service.ErrKeyReused):
		writeError(w, http.StatusUnprocessableEntity, "idempotency_key_reused", "This Idempotency-Key was used with another amount", nil)
	case errors.Is(err, service.ErrNothingToResolve):
		writeError(w, http.StatusConflict, "nothing_to_resolve", "The payment does not need a decision", nil)
	case errors.Is(err, service.ErrGatewayDown):
		slog.WarnContext(r.Context(), "шлюз не ответил", "error", err)
		writeError(w, http.StatusBadGateway, "gateway_unavailable", "The gateway did not answer", nil)
	default:
		internal(w, r, err)
	}
}

func invalid(w http.ResponseWriter, field, reason string) {
	writeError(w, http.StatusUnprocessableEntity, "validation_error", "The request is not valid",
		map[string]any{"field": field, "reason": reason})
}

func internal(w http.ResponseWriter, r *http.Request, err error) {
	slog.ErrorContext(r.Context(), "внутренняя ошибка", "method", r.Method, "path", r.URL.Path, "error", err)
	writeError(w, http.StatusInternalServerError, "internal_error", "Internal error", nil)
}
