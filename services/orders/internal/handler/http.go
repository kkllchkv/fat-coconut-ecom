package handler

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/kkllchkv/fat-coconut-ecom/services/orders/internal/tracing"
)

// Вспомогательные функции: JSON, ошибки и лог запросов.

func readJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "The body is not the expected JSON", nil)
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Warn("ответ не отправлен", "error", err)
	}
}

func writeError(w http.ResponseWriter, status int, code, message string, details map[string]any) {
	if details == nil {
		details = map[string]any{}
	}
	writeJSON(w, status, map[string]any{
		"error": map[string]any{"code": code, "message": message, "details": details},
	})
}

// statusRecorder запоминает код ответа, чтобы записать его в лог.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

// Unwrap даёт стандартной библиотеке доступ к настоящему ответу, например для Flush.
func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func (s *statusRecorder) WriteHeader(status int) {
	s.status = status
	s.ResponseWriter.WriteHeader(status)
}

// logRequests начинает шаг пути на каждый запрос и пишет запрос в лог. Если клиент прислал
// traceparent, путь продолжается. Номер пути возвращается в X-Trace-Id: по нему ищут логи.
func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" {
			next.ServeHTTP(rec, r) // Docker спрашивает постоянно, в пути и логи это не пишем
			return
		}
		ctx, span := tracing.Start(tracing.Continue(r.Context(), r.Header.Get(tracing.Header)), r.Method, trace.SpanKindServer,
			attribute.String("http.request.method", r.Method), attribute.String("url.path", r.URL.Path))
		w.Header().Set("X-Trace-Id", tracing.ID(ctx))
		r = r.WithContext(ctx)
		defer func() {
			if r.Pattern != "" {
				span.SetName(r.Pattern) // например, GET /api/orders/{id}
			}
			span.SetAttributes(attribute.Int("http.response.status_code", rec.status))
			var failure error
			if rec.status >= 500 {
				failure = fmt.Errorf("ответ %d", rec.status)
			}
			slog.InfoContext(ctx, "запрос", "method", r.Method, "path", r.URL.Path,
				"status", rec.status, "duration_ms", time.Since(started).Milliseconds())
			tracing.End(span, failure)
		}()
		next.ServeHTTP(rec, r)
	})
}
