package tracing

import (
	"fmt"
	"net/http"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

// Transport записывает исходящий HTTP-запрос как шаг и передаёт путь дальше.
type Transport struct{}

func (Transport) RoundTrip(r *http.Request) (resp *http.Response, err error) {
	ctx, span := Start(r.Context(), r.Method+" "+r.URL.Host, trace.SpanKindClient,
		attribute.String("http.request.method", r.Method), attribute.String("url.path", r.URL.Path))
	failure := error(nil)
	defer func() { End(span, failure) }()
	r = r.Clone(ctx)
	r.Header.Set(Header, Carry(ctx))
	if resp, err = http.DefaultTransport.RoundTrip(r); err != nil {
		failure = err
		return nil, err
	}
	span.SetAttributes(attribute.Int("http.response.status_code", resp.StatusCode))
	if resp.StatusCode >= 500 {
		failure = fmt.Errorf("ответ %d", resp.StatusCode)
	}
	return resp, nil
}
