package handler

import (
	"errors"
	"net/http"
	"time"

	"github.com/kkllchkv/fat-coconut-ecom/services/gateway/internal/gateway"
)

type refundResponse struct {
	ID        string               `json:"id"`
	SessionID string               `json:"session_id"`
	Amount    int64                `json:"amount"`
	Status    gateway.RefundStatus `json:"status"`
}

func toRefundResponse(r gateway.Refund) refundResponse {
	return refundResponse{ID: r.ID, SessionID: r.SessionID, Amount: r.Amount, Status: r.Status}
}

func (h *Handler) createRefund(w http.ResponseWriter, r *http.Request) {
	key := r.Header.Get("Idempotency-Key")
	if !uuidPattern.MatchString(key) {
		invalid(w, "Idempotency-Key", "a header with a UUID is required")
		return
	}
	var in struct {
		SessionID string `json:"session_id"`
		Amount    int64  `json:"amount"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Amount < 1 {
		invalid(w, "amount", "an amount in kopecks is required")
		return
	}
	session, err := h.gw.Session(in.SessionID)
	if err != nil {
		writeGatewayError(w, err)
		return
	}
	scenario := h.gw.Scenario(session.UserID).Refund
	if scenario == "http_500" {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failure from the http_500 scenario", nil)
		return
	}
	refund, created, err := h.gw.Refund(key, in.SessionID, in.Amount)
	if err != nil {
		writeGatewayError(w, err)
		return
	}
	if !created {
		writeJSON(w, http.StatusOK, toRefundResponse(refund))
		return
	}
	// Деньги уже вернулись, но магазин об этом не узнает, пока не повторит запрос.
	if scenario == "timeout" {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(h.cfg.TimeoutDelay):
		}
	}
	writeJSON(w, http.StatusCreated, toRefundResponse(refund))
}

func (h *Handler) getRefund(w http.ResponseWriter, r *http.Request) {
	refund, err := h.gw.RefundByID(r.PathValue("id"))
	if err != nil {
		writeGatewayError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toRefundResponse(refund))
}

func (h *Handler) registry(w http.ResponseWriter, r *http.Request) {
	var period [2]time.Time
	for i, name := range []string{"from", "to"} {
		value, err := time.Parse(time.RFC3339, r.URL.Query().Get(name))
		if err != nil {
			invalid(w, name, "a time in RFC 3339 format is required")
			return
		}
		period[i] = value
	}
	startedAt, items := h.gw.Registry(period[0], period[1])
	writeJSON(w, http.StatusOK, map[string]any{"started_at": startedAt, "items": items})
}

func writeGatewayError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, gateway.ErrRefundNotFound):
		writeError(w, http.StatusNotFound, "refund_not_found", "Refund not found", nil)
	case errors.Is(err, gateway.ErrExceedsCaptured):
		writeError(w, http.StatusConflict, "refund_exceeds_captured", "The session is not paid or the refunds exceed the captured amount", nil)
	case errors.Is(err, gateway.ErrNotProcessing):
		writeError(w, http.StatusConflict, "not_processing", "The operation is not waiting for the bank", nil)
	default:
		writeError(w, http.StatusNotFound, "session_not_found", "Session not found", nil)
	}
}
