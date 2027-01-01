// Package tracing ведёт путь запроса через все сервисы и Kafka и добавляет его номер в каждую строку лога.
// Номер пути (trace_id) есть всегда. Отправляются пути и логи, только если заданы адреса получателей:
// OTEL_EXPORTER_OTLP_TRACES_ENDPOINT и OTEL_EXPORTER_OTLP_LOGS_ENDPOINT.
package tracing

import (
	"context"
	"log/slog"
	"os"
	"time"

	"go.opentelemetry.io/contrib/bridges/otelslog"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/log"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

// Header передаёт путь между сервисами, в HTTP, gRPC и Kafka одинаково: 00-<trace_id>-<span_id>-01.
const Header = "traceparent"

// Setup включает логи в JSON и трассировку. Функцию flush вызывают перед выходом:
// она досылает то, что ещё не отправлено.
func Setup(service string) (flush func()) {
	ctx := context.Background()
	stdout := slog.Handler(withTraceID{slog.NewJSONHandler(os.Stdout, nil)})
	slog.SetDefault(slog.New(stdout).With("service", service))
	about := resource.NewSchemaless(attribute.String("service.name", service))
	stop := []func(context.Context) error{}

	traces := []sdktrace.TracerProviderOption{sdktrace.WithResource(about), sdktrace.WithSampler(sdktrace.AlwaysSample())}
	if os.Getenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT") != "" {
		if exporter, err := otlptracehttp.New(ctx); err != nil {
			slog.Warn("трассировка не отправляется", "error", err)
		} else {
			traces = append(traces, sdktrace.WithBatcher(exporter, sdktrace.WithBatchTimeout(time.Second)))
		}
	}
	provider := sdktrace.NewTracerProvider(traces...)
	stop = append(stop, provider.Shutdown)
	otel.SetTracerProvider(provider)
	otel.SetTextMapPropagator(propagation.TraceContext{})

	if os.Getenv("OTEL_EXPORTER_OTLP_LOGS_ENDPOINT") != "" {
		if exporter, err := otlploghttp.New(ctx); err != nil {
			slog.Warn("логи не отправляются", "error", err)
		} else {
			logs := log.NewLoggerProvider(log.WithResource(about), log.WithProcessor(log.NewBatchProcessor(exporter)))
			stop = append(stop, logs.Shutdown)
			slog.SetDefault(slog.New(slog.NewMultiHandler(
				stdout.WithAttrs([]slog.Attr{slog.String("service", service)}),
				otelslog.NewHandler(service, otelslog.WithLoggerProvider(logs)),
			)))
		}
	}
	// Получатель может не отвечать: магазин от этого не страдает. Пишем только в stdout, иначе лог
	// о неудачной отправке снова пошёл бы на отправку.
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) {
		slog.New(stdout).Warn("трассировка или логи не отправлены", "service", service, "error", err)
	}))

	return func() {
		ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		for _, f := range stop {
			if err := f(ctx); err != nil {
				slog.Warn("последние данные трассировки не отправлены", "error", err)
			}
		}
	}
}

// withTraceID добавляет в строку лога номер пути из контекста.
type withTraceID struct{ slog.Handler }

func (h withTraceID) Handle(ctx context.Context, record slog.Record) error {
	if id := ID(ctx); id != "" {
		record.AddAttrs(slog.String("trace_id", id))
	}
	return h.Handler.Handle(ctx, record)
}

func (h withTraceID) WithAttrs(attrs []slog.Attr) slog.Handler {
	return withTraceID{h.Handler.WithAttrs(attrs)}
}
func (h withTraceID) WithGroup(name string) slog.Handler {
	return withTraceID{h.Handler.WithGroup(name)}
}

// ID возвращает номер пути или пустую строку, если пути нет.
func ID(ctx context.Context) string {
	if span := trace.SpanContextFromContext(ctx); span.IsValid() {
		return span.TraceID().String()
	}
	return ""
}

// Carry превращает путь в строку: её можно сохранить в базе и продолжить путь позже, в другом процессе.
func Carry(ctx context.Context) string {
	carrier := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, carrier)
	return carrier[Header]
}

// Continue продолжает сохранённый путь. Из пустой или неверной строки начнётся новый.
func Continue(ctx context.Context, carried string) context.Context {
	return otel.GetTextMapPropagator().Extract(ctx, propagation.MapCarrier{Header: carried})
}

// Start начинает шаг пути. Закончить его надо через End.
func Start(ctx context.Context, name string, kind trace.SpanKind, attrs ...attribute.KeyValue) (context.Context, trace.Span) {
	return otel.Tracer("fatcoconut").Start(ctx, name, trace.WithSpanKind(kind), trace.WithAttributes(attrs...))
}

func End(span trace.Span, err error) {
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
	}
	span.End()
}
