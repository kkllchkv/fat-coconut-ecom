// Package handler отвечает покупателю и администратору по контракту contracts/openapi/delivery.yaml.
package handler

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kkllchkv/fat-coconut-ecom/services/delivery/internal/events"
	"github.com/kkllchkv/fat-coconut-ecom/services/delivery/internal/live"
	"github.com/kkllchkv/fat-coconut-ecom/services/delivery/internal/service"
	"github.com/kkllchkv/fat-coconut-ecom/services/delivery/internal/token"
)

const maxBodyBytes = 1 << 20 // 1 МБ

type TokenVerifier interface {
	Verify(raw string) (token.User, error)
}

type Live interface {
	Subscribe(ctx context.Context, deliveryID string) (<-chan live.Message, error)
}

type Handler struct {
	svc      *service.Service
	tokens   TokenVerifier
	live     Live
	ready    func(ctx context.Context) error
	stopping <-chan struct{}
}

func New(svc *service.Service, tokens TokenVerifier, live Live, ready func(ctx context.Context) error, stopping <-chan struct{}) *Handler {
	return &Handler{svc: svc, tokens: tokens, live: live, ready: ready, stopping: stopping}
}

func (h *Handler) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/deliveries/slots", h.slots)
	mux.HandleFunc("GET /api/deliveries", h.withUser(h.byOrder))
	mux.HandleFunc("PUT /api/deliveries/{id}/plan", h.withUser(h.plan))
	mux.HandleFunc("GET /api/deliveries/{id}/live", h.watch) // WebSocket, токен приходит первым сообщением
	mux.HandleFunc("GET /api/admin/deliveries", h.withAdmin(h.list))
	mux.HandleFunc("POST /api/admin/deliveries/{id}/release", h.withAdmin(h.release))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("GET /readyz", h.readyz)
	return logRequests(mux)
}

type addressBody struct {
	X    *int   `json:"x"`
	Y    *int   `json:"y"`
	Text string `json:"text"`
}

type courierResponse struct {
	X          int       `json:"x"`
	Y          int       `json:"y"`
	RecordedAt time.Time `json:"recorded_at"`
}

type deliveryResponse struct {
	ID             string           `json:"id"`
	OrderID        string           `json:"order_id"`
	Status         service.Status   `json:"status"`
	SlotStartsAt   *time.Time       `json:"slot_starts_at"`
	SlotEndsAt     *time.Time       `json:"slot_ends_at"`
	Address        *addressBody     `json:"address"`
	Comment        string           `json:"comment"`
	Courier        *courierResponse `json:"courier"`
	Late           bool             `json:"late"`
	FailedAttempts int              `json:"failed_attempts"`
	FailureReason  *string          `json:"failure_reason"`
	DeliveredAt    *time.Time       `json:"delivered_at"`
	CreatedAt      time.Time        `json:"created_at"`
	UpdatedAt      time.Time        `json:"updated_at"`
}

type adminDeliveryResponse struct {
	deliveryResponse
	UserID    string  `json:"user_id"`
	CourierID *string `json:"courier_id"`
}

func toResponse(d service.Delivery) deliveryResponse {
	out := deliveryResponse{
		ID: d.ID, OrderID: d.OrderID, Status: d.Status, Comment: d.Comment, Late: d.Late(time.Now()),
		FailedAttempts: d.FailedAttempts, FailureReason: d.FailureReason, DeliveredAt: utc(d.DeliveredAt),
		SlotStartsAt: utc(d.Slot), CreatedAt: d.CreatedAt.UTC(), UpdatedAt: d.UpdatedAt.UTC(),
	}
	if d.Slot != nil {
		ends := d.Slot.Add(service.SlotLength).UTC()
		out.SlotEndsAt = &ends
	}
	if d.To != nil {
		out.Address = &addressBody{X: &d.To.X, Y: &d.To.Y, Text: d.Address}
	}
	if d.Location != nil {
		out.Courier = toCourier(*d.Location)
	}
	return out
}

func toCourier(l service.Location) *courierResponse {
	return &courierResponse{X: l.X, Y: l.Y, RecordedAt: l.At.UTC()}
}

func toAdminResponse(d service.Delivery) adminDeliveryResponse {
	return adminDeliveryResponse{deliveryResponse: toResponse(d), UserID: d.UserID, CourierID: d.CourierID}
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	out := t.UTC()
	return &out
}

func (h *Handler) slots(w http.ResponseWriter, r *http.Request) {
	slots, err := h.svc.Slots(r.Context())
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	type slot struct {
		StartsAt  time.Time `json:"starts_at"`
		EndsAt    time.Time `json:"ends_at"`
		Available int       `json:"available"`
	}
	items := make([]slot, len(slots))
	for i, s := range slots {
		items[i] = slot{s.StartsAt, s.StartsAt.Add(service.SlotLength), s.Available}
	}
	writeJSON(w, http.StatusOK, map[string]any{"timezone": h.svc.Zone(), "items": items})
}

func (h *Handler) byOrder(w http.ResponseWriter, r *http.Request, userID string) {
	orderID := r.URL.Query().Get("order_id")
	if !events.IsUUID(orderID) {
		invalid(w, "order_id", "a UUID is required")
		return
	}
	d, err := h.svc.ByOrder(r.Context(), userID, orderID)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toResponse(d))
}

func (h *Handler) plan(w http.ResponseWriter, r *http.Request, userID string) {
	id, ok := deliveryID(w, r)
	if !ok {
		return
	}
	var in struct {
		Slot    *time.Time  `json:"slot_starts_at"`
		Address addressBody `json:"address"`
		Comment string      `json:"comment"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&in); err != nil {
		invalid(w, "body", "a JSON object is required")
		return
	}
	switch {
	case in.Slot == nil:
		invalid(w, "slot_starts_at", "a time in RFC 3339 format is required")
		return
	case in.Address.X == nil || in.Address.Y == nil:
		invalid(w, "address", "x and y are required")
		return
	}
	d, err := h.svc.Plan(r.Context(), userID, id, service.Plan{
		Slot: *in.Slot, To: service.Point{X: *in.Address.X, Y: *in.Address.Y}, Address: in.Address.Text, Comment: in.Comment,
	})
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toResponse(d))
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	filter := service.Filter{Status: query.Get("status")}
	if filter.Status != "" && !slices.Contains(service.Statuses, service.Status(filter.Status)) {
		invalid(w, "status", "no such status")
		return
	}
	switch query.Get("late") {
	case "", "false":
	case "true":
		filter.LateOnly = true
	default:
		invalid(w, "late", "true or false")
		return
	}
	var ok bool
	if filter.Limit, ok = intParam(w, r, "limit", 20, 1, 100); !ok {
		return
	}
	if filter.Offset, ok = intParam(w, r, "offset", 0, 0, 1_000_000); !ok {
		return
	}
	found, total, err := h.svc.All(r.Context(), filter)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	items := make([]adminDeliveryResponse, len(found))
	for i, d := range found {
		items[i] = toAdminResponse(d)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

func (h *Handler) release(w http.ResponseWriter, r *http.Request) {
	id, ok := deliveryID(w, r)
	if !ok {
		return
	}
	d, err := h.svc.Release(r.Context(), id)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toAdminResponse(d))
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

func (h *Handler) withUser(next func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
	return h.withToken(func(w http.ResponseWriter, r *http.Request, user token.User) { next(w, r, user.ID) })
}

func (h *Handler) withAdmin(next http.HandlerFunc) http.HandlerFunc {
	return h.withToken(func(w http.ResponseWriter, r *http.Request, user token.User) {
		if !user.Admin {
			writeError(w, http.StatusForbidden, "forbidden", "The admin role is required", nil)
			return
		}
		next(w, r)
	})
}

func (h *Handler) withToken(next func(http.ResponseWriter, *http.Request, token.User)) http.HandlerFunc {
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

func deliveryID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !events.IsUUID(id) {
		writeServiceError(w, r, service.ErrNotFound)
		return "", false
	}
	return id, true
}

func intParam(w http.ResponseWriter, r *http.Request, name string, fallback, low, high int) (int, bool) {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return fallback, true
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < low || value > high {
		invalid(w, name, "a number from "+strconv.Itoa(low)+" to "+strconv.Itoa(high))
		return 0, false
	}
	return value, true
}

func invalid(w http.ResponseWriter, field, reason string) {
	writeError(w, http.StatusUnprocessableEntity, "validation_error", "The request is not valid", map[string]any{"field": field, "reason": reason})
}

func writeServiceError(w http.ResponseWriter, r *http.Request, err error) {
	if bad, ok := errors.AsType[service.ValidationError](err); ok {
		invalid(w, bad.Field, bad.Reason)
		return
	}
	switch {
	case errors.Is(err, service.ErrNotFound):
		writeError(w, http.StatusNotFound, "delivery_not_found", "Delivery not found", nil)
	case errors.Is(err, service.ErrOutsideZone):
		writeError(w, http.StatusUnprocessableEntity, "outside_delivery_zone", "We do not deliver that far", nil)
	case errors.Is(err, service.ErrSlotFull):
		writeError(w, http.StatusConflict, "slot_full", "No places left at this time", nil)
	case errors.Is(err, service.ErrSlotClosed):
		writeError(w, http.StatusConflict, "slot_closed", "This time has already started", nil)
	case errors.Is(err, service.ErrNotPlannable):
		writeError(w, http.StatusConflict, "delivery_not_plannable", "A courier already has the order, or it is closed", nil)
	case errors.Is(err, service.ErrNotReleasable):
		writeError(w, http.StatusConflict, "delivery_not_releasable", "No courier has this delivery", nil)
	default:
		slog.ErrorContext(r.Context(), "внутренняя ошибка", "method", r.Method, "path", r.URL.Path, "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Internal error", nil)
	}
}
