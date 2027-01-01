// Package handler отвечает администратору по контракту contracts/openapi/notifications.yaml.
package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kkllchkv/fat-coconut-ecom/services/notifications/internal/events"
	"github.com/kkllchkv/fat-coconut-ecom/services/notifications/internal/service"
	"github.com/kkllchkv/fat-coconut-ecom/services/notifications/internal/token"
)

type TokenVerifier interface {
	Verify(raw string) (token.User, error)
}

type Handler struct {
	svc    *service.Service
	tokens TokenVerifier
	ready  func(ctx context.Context) error
}

func New(svc *service.Service, tokens TokenVerifier, ready func(ctx context.Context) error) *Handler {
	return &Handler{svc: svc, tokens: tokens, ready: ready}
}

func (h *Handler) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/admin/letters", h.withAdmin(h.list))
	mux.HandleFunc("POST /api/admin/letters/{id}/retry", h.withAdmin(h.retry))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("GET /readyz", h.readyz)
	return logRequests(mux)
}

type letterResponse struct {
	ID        string         `json:"id"`
	EventID   string         `json:"event_id"`
	UserID    string         `json:"user_id"`
	Kind      service.Kind   `json:"kind"`
	Email     *string        `json:"email"`
	Status    service.Status `json:"status"`
	Attempts  int            `json:"attempts"`
	LastError *string        `json:"last_error"`
	NextAt    *time.Time     `json:"next_attempt_at"`
	CreatedAt time.Time      `json:"created_at"`
	SentAt    *time.Time     `json:"sent_at"`
}

func toResponse(l service.Letter) letterResponse {
	return letterResponse{
		ID: l.ID, EventID: l.EventID, UserID: l.UserID, Kind: l.Kind, Email: l.Email, Status: l.Status, Attempts: l.Attempts,
		LastError: l.LastError, NextAt: l.NextAt, CreatedAt: l.CreatedAt, SentAt: l.SentAt,
	}
}

var statuses = []service.Status{service.Pending, service.Sent, service.Failed, service.Expired}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	filter := service.Filter{Status: query.Get("status"), UserID: query.Get("user_id")}
	if filter.Status != "" && !slices.Contains(statuses, service.Status(filter.Status)) {
		invalid(w, "status", "no such status")
		return
	}
	if filter.UserID != "" && !events.IsUUID(filter.UserID) {
		invalid(w, "user_id", "a UUID is required")
		return
	}
	var ok bool
	if filter.Limit, ok = intParam(w, r, "limit", 20, 1, 100); !ok {
		return
	}
	if filter.Offset, ok = intParam(w, r, "offset", 0, 0, 1_000_000); !ok {
		return
	}
	letters, total, err := h.svc.Letters(r.Context(), filter)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	items := make([]letterResponse, len(letters))
	for i, l := range letters {
		items[i] = toResponse(l)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

func (h *Handler) retry(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !events.IsUUID(id) {
		writeServiceError(w, r, service.ErrNotFound)
		return
	}
	letter, err := h.svc.Retry(r.Context(), id)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toResponse(letter))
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

// withAdmin пускает только администратора. Роль записана в токене.
func (h *Handler) withAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		scheme, raw, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		user, err := h.tokens.Verify(raw)
		if !strings.EqualFold(scheme, "Bearer") || err != nil {
			writeError(w, http.StatusUnauthorized, "unauthorized", "The token is missing, wrong or expired", nil)
			return
		}
		if !user.Admin {
			writeError(w, http.StatusForbidden, "forbidden", "The admin role is required", nil)
			return
		}
		next(w, r)
	}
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
	switch {
	case errors.Is(err, service.ErrNotFound):
		writeError(w, http.StatusNotFound, "letter_not_found", "Letter not found", nil)
	case errors.Is(err, service.ErrNotFailed):
		writeError(w, http.StatusConflict, "letter_not_failed", "Only a FAILED letter can be sent again", nil)
	default:
		slog.ErrorContext(r.Context(), "внутренняя ошибка", "method", r.Method, "path", r.URL.Path, "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Internal error", nil)
	}
}
