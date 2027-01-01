package handler

import (
	"net/http"
	"time"

	"github.com/kkllchkv/fat-coconut-ecom/services/payments/internal/events"
	"github.com/kkllchkv/fat-coconut-ecom/services/payments/internal/service"
)

type adminPaymentResponse struct {
	paymentResponse
	UserID       string            `json:"user_id"`
	ReviewReason *string           `json:"review_reason"`
	ReviewSince  *time.Time        `json:"review_since"`
	Refundable   int64             `json:"refundable"`
	Attempts     []attemptResponse `json:"attempts"`
	Ledger       []ledgerResponse  `json:"ledger"`
}

type attemptResponse struct {
	ID            string                `json:"id"`
	Number        int                   `json:"number"`
	Status        service.AttemptStatus `json:"status"`
	SessionID     *string               `json:"session_id"`
	Captured      *int64                `json:"captured_amount"`
	FailureReason *string               `json:"failure_reason"`
	CreatedAt     time.Time             `json:"created_at"`
	UpdatedAt     time.Time             `json:"updated_at"`
}

type ledgerResponse struct {
	OperationID string    `json:"operation_id"`
	Kind        string    `json:"kind"`
	Account     string    `json:"account"`
	Amount      int64     `json:"amount"`
	CreatedAt   time.Time `json:"created_at"`
}

type stuckResponse struct {
	PaymentID string    `json:"payment_id"`
	OrderID   string    `json:"order_id"`
	RefundID  *string   `json:"refund_id"`
	Reason    string    `json:"reason"`
	Amount    int64     `json:"amount"`
	Since     time.Time `json:"since"`
}

type reconciliationResponse struct {
	ID            string                `json:"id"`
	From          time.Time             `json:"from"`
	To            time.Time             `json:"to"`
	Checked       int                   `json:"checked"`
	Discrepancies []service.Discrepancy `json:"discrepancies"`
	CreatedAt     time.Time             `json:"created_at"`
}

type list[T any] struct {
	Items []T `json:"items"`
}

// convert применяет функцию к каждому элементу. Пустой список остаётся [], а не null.
func convert[A, B any](in []A, f func(A) B) []B {
	out := make([]B, len(in))
	for i, v := range in {
		out[i] = f(v)
	}
	return out
}

func (h *Handler) adminPayment(w http.ResponseWriter, r *http.Request) {
	orderID := r.URL.Query().Get("order_id")
	if !events.IsUUID(orderID) {
		invalid(w, "order_id", "a UUID is required")
		return
	}
	h.writeAdminPayment(w, r, service.ByOrder(orderID))
}

func (h *Handler) writeAdminPayment(w http.ResponseWriter, r *http.Request, key service.Key) {
	c, ledger, err := h.svc.AdminPayment(r.Context(), key)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, adminPaymentResponse{
		paymentResponse: toPayment(c), UserID: c.Payment.UserID,
		ReviewReason: c.Payment.ReviewReason, ReviewSince: c.Payment.ReviewSince,
		Refundable: c.Refundable(),
		Attempts: convert(c.Attempts, func(a *service.Attempt) attemptResponse {
			return attemptResponse{
				ID: a.ID, Number: a.Number, Status: a.Status, SessionID: a.SessionID, Captured: a.Captured,
				FailureReason: a.FailureReason, CreatedAt: a.CreatedAt.UTC(), UpdatedAt: a.UpdatedAt.UTC(),
			}
		}),
		Ledger: convert(ledger, func(e service.LedgerEntry) ledgerResponse { return ledgerResponse(e) }),
	})
}

func (h *Handler) stuck(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.Stuck(r.Context())
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list[stuckResponse]{convert(items, func(i service.StuckItem) stuckResponse { return stuckResponse(i) })})
}

func (h *Handler) createRefund(w http.ResponseWriter, r *http.Request) {
	id, ok := paymentID(w, r)
	if !ok {
		return
	}
	key := r.Header.Get("Idempotency-Key")
	if !events.IsUUID(key) {
		invalid(w, "Idempotency-Key", "a header with a UUID is required")
		return
	}
	var in struct {
		Amount int64 `json:"amount"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Amount < 1 {
		invalid(w, "amount", "an amount in kopecks above zero is required")
		return
	}
	refund, created, err := h.svc.Refund(r.Context(), id, key, in.Amount)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, createdOrOK(created), toRefund(refund))
}

func (h *Handler) recheck(w http.ResponseWriter, r *http.Request) {
	id, ok := paymentID(w, r)
	if !ok {
		return
	}
	if err := h.svc.Recheck(r.Context(), id); err != nil {
		writeServiceError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (h *Handler) resolve(w http.ResponseWriter, r *http.Request) {
	id, ok := paymentID(w, r)
	if !ok {
		return
	}
	var in struct {
		Action string `json:"action"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Action != "accept" && in.Action != "refund" {
		invalid(w, "action", "accept or refund")
		return
	}
	if err := h.svc.Resolve(r.Context(), id, in.Action == "accept"); err != nil {
		writeServiceError(w, r, err)
		return
	}
	h.writeAdminPayment(w, r, service.ByID(id))
}

func (h *Handler) reconcile(w http.ResponseWriter, r *http.Request) {
	to := time.Now().UTC().Add(-time.Minute)
	in := struct {
		From *time.Time `json:"from"`
		To   *time.Time `json:"to"`
	}{}
	if !readJSON(w, r, &in) {
		return
	}
	if in.To != nil {
		to = in.To.UTC()
	}
	from := to.Add(-24 * time.Hour)
	if in.From != nil {
		from = in.From.UTC()
	}
	if !from.Before(to) || to.Sub(from) > 31*24*time.Hour {
		invalid(w, "from", "the period must be above zero and at most 31 days")
		return
	}
	report, err := h.svc.Reconcile(r.Context(), from, to)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toReconciliation(report))
}

func (h *Handler) reconciliations(w http.ResponseWriter, r *http.Request) {
	reports, err := h.svc.Reconciliations(r.Context())
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list[reconciliationResponse]{convert(reports, toReconciliation)})
}

func toReconciliation(r service.Reconciliation) reconciliationResponse {
	return reconciliationResponse{
		ID: r.ID, From: r.From.UTC(), To: r.To.UTC(), Checked: r.Checked, Discrepancies: r.Discrepancies, CreatedAt: r.CreatedAt.UTC(),
	}
}
