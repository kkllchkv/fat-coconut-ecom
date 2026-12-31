// Package handler принимает HTTP-запросы шлюза по контракту contracts/openapi/gateway.yaml.
package handler

import (
	"crypto/subtle"
	_ "embed"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/kkllchkv/fat-coconut-ecom/services/gateway/internal/gateway"
)

const maxBodyBytes = 1 << 20 // 1 МБ

//go:embed pay.html
var payHTML string

var payPage = template.Must(template.New("pay").Parse(payHTML))

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

type Config struct {
	PublicURL    string        // адрес шлюза для браузера
	APIKey       string        // ключ магазина
	ControlToken string        // ключ для тестов
	TimeoutDelay time.Duration // сколько молчать в сценарии timeout
}

type Handler struct {
	gw  *gateway.Gateway
	cfg Config
}

func New(gw *gateway.Gateway, cfg Config) *Handler {
	return &Handler{gw: gw, cfg: cfg}
}

func (h *Handler) Routes() http.Handler {
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/sessions", h.withKey(h.createSession))
	mux.HandleFunc("GET /v1/sessions/{id}", h.withKey(h.sessionBy(h.gw.Session)))
	mux.HandleFunc("POST /v1/sessions/{id}/expire", h.withKey(h.sessionBy(h.gw.Expire)))
	mux.HandleFunc("GET /pay/{id}", h.showPayPage)
	mux.HandleFunc("POST /pay/{id}", h.pay)
	mux.HandleFunc("PUT /control/scenarios/{user_id}", h.setScenario)
	mux.HandleFunc("GET /healthz", ok)
	mux.HandleFunc("GET /readyz", ok)
	return logRequests(mux)
}

type sessionResponse struct {
	ID          string         `json:"id"`
	PaymentID   string         `json:"payment_id"`
	Status      gateway.Status `json:"status"`
	CheckoutURL string         `json:"checkout_url"`
	Reason      *string        `json:"reason"`
}

func (h *Handler) toResponse(s gateway.Session) sessionResponse {
	out := sessionResponse{ID: s.ID, PaymentID: s.PaymentID, Status: s.Status, CheckoutURL: h.cfg.PublicURL + "/pay/" + s.ID}
	if s.Reason != "" {
		out.Reason = &s.Reason
	}
	return out
}

func (h *Handler) createSession(w http.ResponseWriter, r *http.Request) {
	key := r.Header.Get("Idempotency-Key")
	if !uuidPattern.MatchString(key) {
		invalid(w, "Idempotency-Key", "нужен заголовок с UUID")
		return
	}
	var in struct {
		PaymentID  string `json:"payment_id"`
		UserID     string `json:"user_id"`
		Amount     *int64 `json:"amount"`
		Currency   string `json:"currency"`
		ReturnURL  string `json:"return_url"`
		WebhookURL string `json:"webhook_url"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	switch {
	case !uuidPattern.MatchString(in.PaymentID):
		invalid(w, "payment_id", "нужен UUID")
		return
	case !uuidPattern.MatchString(in.UserID):
		invalid(w, "user_id", "нужен UUID")
		return
	case in.Amount == nil || *in.Amount < 0:
		invalid(w, "amount", "нужна сумма в копейках")
		return
	case in.Currency != "RUB":
		invalid(w, "currency", "принимаются только RUB")
		return
	case !isHTTPURL(in.ReturnURL):
		invalid(w, "return_url", "нужен адрес http или https")
		return
	case !isHTTPURL(in.WebhookURL):
		invalid(w, "webhook_url", "нужен адрес http или https")
		return
	}

	scenario := h.gw.Scenario(in.UserID).CreateSession
	if scenario == "http_500" {
		writeError(w, http.StatusInternalServerError, "internal_error", "Сбой по сценарию http_500", nil)
		return
	}
	session, created := h.gw.Create(key, gateway.NewSession{
		PaymentID: in.PaymentID, UserID: in.UserID, Amount: *in.Amount, Currency: in.Currency,
		ReturnURL: in.ReturnURL, WebhookURL: in.WebhookURL,
	})
	if !created {
		writeJSON(w, http.StatusOK, h.toResponse(session))
		return
	}
	// Сессия уже создана, но магазин об этом не узнает, пока не повторит запрос.
	if scenario == "timeout" {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(h.cfg.TimeoutDelay):
		}
	}
	writeJSON(w, http.StatusCreated, h.toResponse(session))
}

// sessionBy подходит и для чтения, и для закрытия: отличается только действие.
func (h *Handler) sessionBy(action func(id string) (gateway.Session, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		session, err := action(r.PathValue("id"))
		if err != nil {
			writeError(w, http.StatusNotFound, "session_not_found", "Сессия не найдена", nil)
			return
		}
		writeJSON(w, http.StatusOK, h.toResponse(session))
	}
}

type pageData struct {
	Amount, Error, Message string
}

func (h *Handler) showPayPage(w http.ResponseWriter, r *http.Request) {
	session, err := h.gw.Session(r.PathValue("id"))
	switch {
	case err != nil:
		writePage(w, http.StatusNotFound, pageData{Message: "Такой оплаты нет."})
	case session.Status != gateway.StatusOpen:
		writePage(w, http.StatusOK, pageData{Message: closedMessage(session.Status)})
	default:
		writePage(w, http.StatusOK, pageData{Amount: rubles(session.Amount)})
	}
}

func (h *Handler) pay(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	card := r.PostFormValue("card_number")
	session, err := h.gw.Pay(r.PathValue("id"), card)
	switch {
	case errors.Is(err, gateway.ErrNotFound):
		writePage(w, http.StatusNotFound, pageData{Message: "Такой оплаты нет."})
	case errors.Is(err, gateway.ErrClosed):
		writePage(w, http.StatusConflict, pageData{Message: closedMessage(session.Status)})
	case err != nil:
		// Введённый номер не показываем обратно и не пишем в лог: вдруг карта настоящая.
		writePage(w, http.StatusUnprocessableEntity, pageData{
			Amount: rubles(session.Amount), Error: "Это не тестовая карта. Возьмите номер из списка ниже.",
		})
	default:
		http.Redirect(w, r, session.ReturnURL, http.StatusSeeOther)
	}
}

func closedMessage(s gateway.Status) string {
	switch s {
	case gateway.StatusSucceeded:
		return "Этот заказ уже оплачен."
	case gateway.StatusFailed:
		return "Оплата не прошла. Вернитесь в магазин."
	default:
		return "Время на оплату вышло. Вернитесь в магазин."
	}
}

func rubles(kopecks int64) string { return fmt.Sprintf("%d,%02d", kopecks/100, kopecks%100) }

func (h *Handler) setScenario(w http.ResponseWriter, r *http.Request) {
	if !same(r.Header.Get("X-Control-Token"), h.cfg.ControlToken) {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Неверный ключ", nil)
		return
	}
	userID := r.PathValue("user_id")
	if !uuidPattern.MatchString(userID) {
		invalid(w, "user_id", "нужен UUID")
		return
	}
	// Поля, которых нет в запросе, получают обычное поведение.
	in := struct {
		CreateSession string `json:"create_session"`
		Webhook       string `json:"webhook"`
	}{"ok", "normal"}
	if !readJSON(w, r, &in) {
		return
	}
	if !slices.Contains([]string{"ok", "timeout", "http_500"}, in.CreateSession) {
		invalid(w, "create_session", "ok, timeout или http_500")
		return
	}
	if !slices.Contains([]string{"normal", "duplicate", "delayed", "missing"}, in.Webhook) {
		invalid(w, "webhook", "normal, duplicate, delayed или missing")
		return
	}
	h.gw.SetScenario(userID, gateway.Scenario{CreateSession: in.CreateSession, Webhook: in.Webhook})
	writeJSON(w, http.StatusOK, in)
}

func (h *Handler) withKey(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		scheme, key, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		if !strings.EqualFold(scheme, "Bearer") || !same(key, h.cfg.APIKey) {
			writeError(w, http.StatusUnauthorized, "unauthorized", "Неверный ключ", nil)
			return
		}
		next(w, r)
	}
}

// same сравнивает за постоянное время: по скорости ответа ключ не подобрать.
func same(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

func isHTTPURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func invalid(w http.ResponseWriter, field, reason string) {
	writeError(w, http.StatusUnprocessableEntity, "validation_error", "Запрос не прошёл проверку",
		map[string]any{"field": field, "reason": reason})
}

func writePage(w http.ResponseWriter, status int, data pageData) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := payPage.Execute(w, data); err != nil {
		slog.Warn("страница не отправлена", "error", err)
	}
}
