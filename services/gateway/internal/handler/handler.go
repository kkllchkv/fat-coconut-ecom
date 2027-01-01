// Package handler принимает HTTP-запросы шлюза по контракту contracts/openapi/gateway.yaml.
package handler

import (
	"crypto/subtle"
	_ "embed"
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/kkllchkv/fat-coconut-ecom/services/gateway/internal/gateway"
	"github.com/kkllchkv/fat-coconut-ecom/services/gateway/internal/tracing"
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
		invalid(w, "Idempotency-Key", "a header with a UUID is required")
		return
	}
	request := struct {
		PaymentID  string `json:"payment_id"`
		UserID     string `json:"user_id"`
		Amount     *int64 `json:"amount"`
		Currency   string `json:"currency"`
		Language   string `json:"language"`
		ReturnURL  string `json:"return_url"`
		WebhookURL string `json:"webhook_url"`
	}{Language: "en"}
	if !readJSON(w, r, &request) {
		return
	}
	switch {
	case !uuidPattern.MatchString(request.PaymentID):
		invalid(w, "payment_id", "a UUID is required")
		return
	case !uuidPattern.MatchString(request.UserID):
		invalid(w, "user_id", "a UUID is required")
		return
	case request.Amount == nil || *request.Amount < 0:
		invalid(w, "amount", "an amount in kopecks is required")
		return
	case request.Currency != "RUB":
		invalid(w, "currency", "only RUB is accepted")
		return
	case request.Language != "en" && request.Language != "vi":
		invalid(w, "language", "en or vi")
		return
	case !isHTTPURL(request.ReturnURL):
		invalid(w, "return_url", "an http or https URL is required")
		return
	case !isHTTPURL(request.WebhookURL):
		invalid(w, "webhook_url", "an http or https URL is required")
		return
	}

	scenario := h.gw.Scenario(request.UserID).CreateSession
	if scenario == "http_500" {
		writeError(w, http.StatusInternalServerError, "internal_error", "Failure from the http_500 scenario", nil)
		return
	}
	session, created := h.gw.Create(key, gateway.NewSession{
		PaymentID: request.PaymentID, UserID: request.UserID, Amount: *request.Amount, Currency: request.Currency,
		ReturnURL: request.ReturnURL, WebhookURL: request.WebhookURL, Language: request.Language, Trace: tracing.Carry(r.Context()),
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
			writeError(w, http.StatusNotFound, "session_not_found", "Session not found", nil)
			return
		}
		writeJSON(w, http.StatusOK, h.toResponse(session))
	}
}

type pageData struct {
	texts
	Amount, Error, Message string
	CodeURL                string // адрес окна подтверждения, если оно нужно
}

func (h *Handler) showPayPage(w http.ResponseWriter, r *http.Request) {
	session, err := h.gw.Session(r.PathValue("id"))
	t := in(session.Language)
	switch {
	case err != nil:
		writePage(w, http.StatusNotFound, payPage, pageData{texts: t, Message: t.NotFound})
	case session.Status != gateway.StatusOpen:
		writePage(w, http.StatusOK, payPage, pageData{texts: t, Message: t.closed(session.Status)})
	default:
		writePage(w, http.StatusOK, payPage, openPage(session))
	}
}

func openPage(s gateway.Session) pageData {
	t := in(s.Language)
	data := pageData{texts: t, Amount: t.money(s.Amount)}
	if s.ThreeDS {
		data.CodeURL = "/3ds/" + s.ID
	}
	return data
}

func (h *Handler) pay(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	card := r.PostFormValue("card_number")
	session, err := h.gw.Pay(r.PathValue("id"), card)
	t := in(session.Language)
	switch {
	case errors.Is(err, gateway.ErrNotFound):
		writePage(w, http.StatusNotFound, payPage, pageData{texts: t, Message: t.NotFound})
	case errors.Is(err, gateway.ErrClosed):
		writePage(w, http.StatusConflict, payPage, pageData{texts: t, Message: t.closed(session.Status)})
	case err != nil:
		// Введённый номер не показываем обратно и не пишем в лог: вдруг карта настоящая.
		writePage(w, http.StatusUnprocessableEntity, payPage, pageData{texts: t, Amount: t.money(session.Amount), Error: t.NotTestCard})
	case session.ThreeDS:
		writePage(w, http.StatusOK, payPage, openPage(session))
	default:
		http.Redirect(w, r, session.ReturnURL, http.StatusSeeOther)
	}
}

type codeData struct {
	texts
	Action, Error, ReturnURL, Message string
}

// showCodePage это окно банка. Страница оплаты открывает его в iframe.
func (h *Handler) showCodePage(w http.ResponseWriter, r *http.Request) {
	session, err := h.gw.Session(r.PathValue("id"))
	t := in(session.Language)
	if err != nil || !session.ThreeDS {
		writePage(w, http.StatusNotFound, codePage, codeData{texts: t, Message: t.NoCodeNeeded})
		return
	}
	writePage(w, http.StatusOK, codePage, codeData{texts: t, Action: r.URL.Path})
}

func (h *Handler) confirm(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	session, err := h.gw.Confirm(r.PathValue("id"), r.PostFormValue("code"))
	t := in(session.Language)
	switch {
	case errors.Is(err, gateway.ErrWrongCode):
		writePage(w, http.StatusUnprocessableEntity, codePage, codeData{texts: t, Action: r.URL.Path, Error: t.leftAttempts(session.CodesLeft)})
	case err != nil:
		writePage(w, http.StatusNotFound, codePage, codeData{texts: t, Message: t.NoCodeNeeded})
	default:
		writePage(w, http.StatusOK, codePage, codeData{texts: t, ReturnURL: session.ReturnURL})
	}
}

func (h *Handler) setScenario(w http.ResponseWriter, r *http.Request) {
	userID := r.PathValue("user_id")
	if !uuidPattern.MatchString(userID) {
		invalid(w, "user_id", "a UUID is required")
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
			invalid(w, f.name, "one of: "+strings.Join(f.allowed, ", "))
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
		invalid(w, "result", "succeeded or "+failure)
		return false, false
	}
	return in.Result == "succeeded", true
}

func (h *Handler) withControl(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !same(r.Header.Get("X-Control-Token"), h.cfg.ControlToken) {
			writeError(w, http.StatusUnauthorized, "unauthorized", "Wrong key", nil)
			return
		}
		next(w, r)
	}
}

func (h *Handler) withKey(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		scheme, key, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		if !strings.EqualFold(scheme, "Bearer") || !same(key, h.cfg.APIKey) {
			writeError(w, http.StatusUnauthorized, "unauthorized", "Wrong key", nil)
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
	writeError(w, http.StatusUnprocessableEntity, "validation_error", "The request is not valid",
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
