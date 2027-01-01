// Package handler принимает HTTP-запросы: разбирает JSON, вызывает service
// и превращает результат в ответ по контракту contracts/openapi/auth.yaml.
package handler

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/kkllchkv/fat-coconut-ecom/services/auth/internal/service"
)

const (
	refreshCookie = "refresh_token"
	cookiePath    = "/api/auth"
	maxBodyBytes  = 1 << 20 // 1 МБ
)

type Handler struct {
	svc          *service.Service
	cookieSecure bool
	ready        func(context.Context) error // проверяет базу и Kafka
}

func New(svc *service.Service, cookieSecure bool, ready func(context.Context) error) *Handler {
	return &Handler{svc: svc, cookieSecure: cookieSecure, ready: ready}
}

// Routes связывает метод и путь с функцией. Отсюда удобно начинать чтение.
func (h *Handler) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/auth/register", h.register)
	mux.HandleFunc("POST /api/auth/login", h.login)
	mux.HandleFunc("POST /api/auth/refresh", h.refresh)
	mux.HandleFunc("POST /api/auth/logout", h.logout)
	mux.HandleFunc("GET /api/auth/me", h.me)
	mux.HandleFunc("PATCH /api/auth/me", h.updateMe)
	mux.HandleFunc("POST /api/auth/password-reset", h.requestReset)
	mux.HandleFunc("POST /api/auth/password-reset/confirm", h.confirmReset)
	mux.HandleFunc("GET /healthz", h.healthz)
	mux.HandleFunc("GET /readyz", h.readyz)
	return logRequests(mux)
}

type credentials struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type userResponse struct {
	ID        string    `json:"id"`
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	Language  string    `json:"language"`
	CreatedAt time.Time `json:"created_at"`
}

type tokenResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int    `json:"expires_in"`
}

func (h *Handler) register(w http.ResponseWriter, r *http.Request) {
	in := struct {
		credentials
		Language string `json:"language"`
	}{Language: "en"}
	if !readJSON(w, r, &in) {
		return
	}
	user, err := h.svc.Register(r.Context(), in.Email, in.Password, in.Language)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toUserResponse(user))
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	var in credentials
	if !readJSON(w, r, &in) {
		return
	}
	session, err := h.svc.Login(r.Context(), in.Email, in.Password)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	h.writeSession(w, session)
}

func (h *Handler) refresh(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(refreshCookie)
	if err != nil {
		writeServiceError(w, r, service.ErrUnauthorized)
		return
	}
	session, err := h.svc.Refresh(r.Context(), cookie.Value)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	h.writeSession(w, session)
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	// Нет cookie значит, что выходить не из чего. Это тоже успех.
	if cookie, err := r.Cookie(refreshCookie); err == nil {
		if err := h.svc.Logout(r.Context(), cookie.Value); err != nil {
			writeServiceError(w, r, err)
			return
		}
	}
	h.setRefreshCookie(w, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) me(w http.ResponseWriter, r *http.Request) {
	user, err := h.svc.CurrentUser(r.Context(), bearer(r))
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toUserResponse(user))
}

func (h *Handler) updateMe(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Language string `json:"language"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	user, err := h.svc.SetLanguage(r.Context(), bearer(r), in.Language)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toUserResponse(user))
}

// bearer достаёт токен из заголовка. Пустая строка не пройдёт проверку подписи.
func bearer(r *http.Request) string {
	scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return token
}

func (h *Handler) requestReset(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email string `json:"email"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if err := h.svc.RequestReset(r.Context(), in.Email); err != nil {
		writeServiceError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (h *Handler) confirmReset(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if err := h.svc.ConfirmReset(r.Context(), in.Token, in.Password); err != nil {
		writeServiceError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// healthz отвечает, пока жив процесс. readyz отвечает, только если доступны база и Kafka.
func (h *Handler) healthz(w http.ResponseWriter, _ *http.Request) {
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

func (h *Handler) writeSession(w http.ResponseWriter, s service.Session) {
	h.setRefreshCookie(w, s.RefreshToken, int(s.RefreshTTL.Seconds()))
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, tokenResponse{
		AccessToken: s.AccessToken,
		TokenType:   "Bearer",
		ExpiresIn:   int(s.ExpiresIn.Seconds()),
	})
}

// setRefreshCookie: HttpOnly прячет токен от JavaScript, Path ограничивает cookie путями auth.
func (h *Handler) setRefreshCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     refreshCookie,
		Value:    value,
		Path:     cookiePath,
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   h.cookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

func toUserResponse(u service.User) userResponse {
	return userResponse{ID: u.ID, Email: u.Email, Role: u.Role, Language: u.Language, CreatedAt: u.CreatedAt.UTC()}
}

// writeServiceError сопоставляет ошибку из service с кодом ответа из контракта.
func writeServiceError(w http.ResponseWriter, r *http.Request, err error) {
	var invalid service.ValidationError
	var tooMany service.TooManyAttemptsError
	switch {
	case errors.As(err, &tooMany):
		seconds := int(math.Ceil(tooMany.RetryAfter.Seconds()))
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
		writeError(w, http.StatusTooManyRequests, "too_many_attempts", "Too many sign-in attempts",
			map[string]any{"retry_after": seconds})
	case errors.Is(err, service.ErrResetExpired):
		writeError(w, http.StatusGone, "reset_link_expired", "The link has been used or has expired", nil)
	case errors.Is(err, service.ErrUnavailable):
		slog.WarnContext(r.Context(), "redis недоступен", "error", err)
		writeError(w, http.StatusServiceUnavailable, "temporarily_unavailable", "Try again in a minute", nil)
	case errors.As(err, &invalid):
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "The request is not valid",
			map[string]any{"field": invalid.Field, "reason": invalid.Reason})
	case errors.Is(err, service.ErrEmailTaken):
		writeError(w, http.StatusConflict, "email_taken", "The email is taken", nil)
	case errors.Is(err, service.ErrInvalidCredentials):
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "Wrong email or password", nil)
	case errors.Is(err, service.ErrUnauthorized):
		writeError(w, http.StatusUnauthorized, "unauthorized", "The token is missing, wrong or expired", nil)
	default:
		// Подробности идут в лог, клиенту их не показываем.
		slog.ErrorContext(r.Context(), "внутренняя ошибка", "method", r.Method, "path", r.URL.Path, "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Internal error", nil)
	}
}
