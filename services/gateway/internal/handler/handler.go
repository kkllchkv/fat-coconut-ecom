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

var (
	//go:embed pay.html
	payHTML string
	//go:embed code.html
	codeHTML string

	payPage  = template.Must(template.New("pay").Parse(payHTML))
	codePage = template.Must(template.New("code").Parse(codeHTML))
)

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
	mux.HandleFunc("POST /v1/refunds", h.withKey(h.createRefund))
	mux.HandleFunc("GET /v1/refunds/{id}", h.withKey(h.getRefund))
	mux.HandleFunc("GET /v1/registry", h.withKey(h.registry))
	mux.HandleFunc("GET /pay/{id}", h.showPayPage)
	mux.HandleFunc("POST /pay/{id}", h.pay)
	mux.HandleFunc("GET /3ds/{id}", h.showCodePage)
	mux.HandleFunc("POST /3ds/{id}", h.confirm)
	mux.HandleFunc("PUT /control/scenarios/{user_id}", h.withControl(h.setScenario))
	mux.HandleFunc("POST /control/sessions/{id}/complete", h.withControl(h.completeSession))
	mux.HandleFunc("POST /control/refunds/{id}/complete", h.withControl(h.completeRefund))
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
	Captured    *int64         `json:"captured_amount"`
}

func (h *Handler) toResponse(s gateway.Session) sessionResponse {
	out := sessionResponse{ID: s.ID, PaymentID: s.PaymentID, Status: s.Status, CheckoutURL: h.cfg.PublicURL + "/pay/" + s.ID}
	if s.Reason != "" {
		out.Reason = &s.Reason
	}
	if s.Status == gateway.StatusSucceeded {
		out.Captured = &s.Captured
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
	CodeURL                string // адрес окна подтверждения, если оно нужно
}

func (h *Handler) showPayPage(w http.ResponseWriter, r *http.Request) {
	session, err := h.gw.Session(r.PathValue("id"))
	switch {
	case err != nil:
		writePage(w, http.StatusNotFound, payPage, pageData{Message: "Такой оплаты нет."})
	case session.Status != gateway.StatusOpen:
		writePage(w, http.StatusOK, payPage, pageData{Message: closedMessage(session.Status)})
	default:
		writePage(w, http.StatusOK, payPage, openPage(session))
	}
}

func openPage(s gateway.Session) pageData {
	data := pageData{Amount: rubles(s.Amount)}
	if s.ThreeDS {
		data.CodeURL = "/3ds/" + s.ID
	}
	return data
}

func (h *Handler) pay(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	card := r.PostFormValue("card_number")
	session, err := h.gw.Pay(r.PathValue("id"), card)
	switch {
	case errors.Is(err, gateway.ErrNotFound):
		writePage(w, http.StatusNotFound, payPage, pageData{Message: "Такой оплаты нет."})
	case errors.Is(err, gateway.ErrClosed):
		writePage(w, http.StatusConflict, payPage, pageData{Message: closedMessage(session.Status)})
	case err != nil:
		// Введённый номер не показываем обратно и не пишем в лог: вдруг карта настоящая.
		writePage(w, http.StatusUnprocessableEntity, payPage, pageData{
			Amount: rubles(session.Amount), Error: "Это не тестовая карта. Возьмите номер из списка ниже.",
		})
	case session.ThreeDS:
		writePage(w, http.StatusOK, payPage, openPage(session))
	default:
		http.Redirect(w, r, session.ReturnURL, http.StatusSeeOther)
	}
}

type codeData struct {
	Action, Error, ReturnURL, Message string
}

// showCodePage это окно банка. Страница оплаты открывает его в iframe.
func (h *Handler) showCodePage(w http.ResponseWriter, r *http.Request) {
	session, err := h.gw.Session(r.PathValue("id"))
	if err != nil || !session.ThreeDS {
		writePage(w, http.StatusNotFound, codePage, codeData{Message: "Подтверждение не требуется."})
		return
	}
	writePage(w, http.StatusOK, codePage, codeData{Action: r.URL.Path})
}

func (h *Handler) confirm(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	session, err := h.gw.Confirm(r.PathValue("id"), r.PostFormValue("code"))
	switch {
	case errors.Is(err, gateway.ErrWrongCode):
		writePage(w, http.StatusUnprocessableEntity, codePage, codeData{
			Action: r.URL.Path, Error: fmt.Sprintf("Код неверный. Осталось попыток: %d.", session.CodesLeft),
		})
	case err != nil:
		writePage(w, http.StatusNotFound, codePage, codeData{Message: "Подтверждение не требуется."})
	default:
		writePage(w, http.StatusOK, codePage, codeData{ReturnURL: session.ReturnURL})
	}
}

func closedMessage(s gateway.Status) string {
	switch s {
	case gateway.StatusSucceeded:
		return "Этот заказ уже оплачен."
	case gateway.StatusProcessing:
		return "Банк ещё обрабатывает оплату. Вернитесь в магазин."
	case gateway.StatusFailed:
		return "Оплата не прошла. Вернитесь в магазин."
	default:
		return "Время на оплату вышло. Вернитесь в магазин."
	}
}

func rubles(kopecks int64) string { return fmt.Sprintf("%d,%02d", kopecks/100, kopecks%100) }

func (h *Handler) setScenario(w http.ResponseWriter, r *http.Request) {
	userID := r.PathValue("user_id")
	if !uuidPattern.MatchString(userID) {
		invalid(w, "user_id", "нужен UUID")
		return
	}
	// Поля, которых нет в запросе, получают обычное поведение.
	d := gateway.DefaultScenario
	in := struct {
		CreateSession string `json:"create_session"`
		Webhook       string `json:"webhook"`
		Payment       string `json:"payment"`
		Refund        string `json:"refund"`
		Registry      string `json:"registry"`
	}{d.CreateSession, d.Webhook, d.Payment, d.Refund, d.Registry}
	if !readJSON(w, r, &in) {
		return
	}
	for _, f := range []struct {
		name, value string
		allowed     []string
	}{
		{"create_session", in.CreateSession, []string{"ok", "timeout", "http_500"}},
		{"webhook", in.Webhook, []string{"normal", "duplicate", "delayed", "missing", "out_of_order"}},
		{"payment", in.Payment, []string{"normal", "stuck", "late_success", "wrong_amount"}},
		{"refund", in.Refund, []string{"ok", "timeout", "http_500", "pending", "failed"}},
		{"registry", in.Registry, []string{"ok", "missing", "wrong_amount", "wrong_status", "extra"}},
	} {
		if !slices.Contains(f.allowed, f.value) {
			invalid(w, f.name, "одно из: "+strings.Join(f.allowed, ", "))
			return
		}
	}
	h.gw.SetScenario(userID, gateway.Scenario(in))
	writeJSON(w, http.StatusOK, in)
}

func (h *Handler) completeSession(w http.ResponseWriter, r *http.Request) {
	succeeded, ok := readResult(w, r, "card_declined")
	if !ok {
		return
	}
	session, err := h.gw.Complete(r.PathValue("id"), succeeded)
	if err != nil {
		writeGatewayError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h.toResponse(session))
}

func (h *Handler) completeRefund(w http.ResponseWriter, r *http.Request) {
	succeeded, ok := readResult(w, r, "failed")
	if !ok {
		return
	}
	refund, err := h.gw.CompleteRefund(r.PathValue("id"), succeeded)
	if err != nil {
		writeGatewayError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toRefundResponse(refund))
}

// readResult читает ответ банка: succeeded или слово, которым контракт называет отказ.
func readResult(w http.ResponseWriter, r *http.Request, failure string) (succeeded, ok bool) {
	var in struct {
		Result string `json:"result"`
	}
	if !readJSON(w, r, &in) {
		return false, false
	}
	if in.Result != "succeeded" && in.Result != failure {
		invalid(w, "result", "succeeded или "+failure)
		return false, false
	}
	return in.Result == "succeeded", true
}

func (h *Handler) withControl(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !same(r.Header.Get("X-Control-Token"), h.cfg.ControlToken) {
			writeError(w, http.StatusUnauthorized, "unauthorized", "Неверный ключ", nil)
			return
		}
		next(w, r)
	}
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

func writePage(w http.ResponseWriter, status int, page *template.Template, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := page.Execute(w, data); err != nil {
		slog.Warn("страница не отправлена", "error", err)
	}
}
