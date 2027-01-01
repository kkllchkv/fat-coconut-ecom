package events

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/kkllchkv/fat-coconut-ecom/services/notifications/internal/service"
	"github.com/kkllchkv/fat-coconut-ecom/services/notifications/internal/tracing"
)

// ConsumerGroup своя, поэтому notifications получает все события независимо от orders.
// Копии сервиса делят партиции между собой и запоминают, где остановились.
const ConsumerGroup = "notifications-service"

// Accept обрабатывает одно событие. Возвращает false, если это повтор.
type Accept func(ctx context.Context, e service.Event) (bool, error)

// Consumer читает users.events, payments.events и delivery.events.
type Consumer struct {
	kafka  *kgo.Client
	accept Accept
}

func NewConsumer(kafka *kgo.Client, accept Accept) *Consumer {
	return &Consumer{kafka: kafka, accept: accept}
}

// Run читает события, пока сервис не остановят. Offset сохраняется после обработки пачки:
// после падения сервис прочитает её ещё раз, а повторы отсечёт таблица processed_events.
func (c *Consumer) Run(ctx context.Context) {
	for {
		fetches := c.kafka.PollFetches(ctx)
		if ctx.Err() != nil || fetches.IsClientClosed() {
			return
		}
		fetches.EachError(func(topic string, partition int32, err error) {
			slog.ErrorContext(ctx, "kafka: ошибка чтения", "topic", topic, "partition", partition, "error", err)
		})
		for _, record := range fetches.Records() {
			if !c.handleWithRetry(ctx, record) {
				return // сервис останавливают, offset не сохраняем
			}
		}
		if err := c.kafka.CommitUncommittedOffsets(ctx); err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "kafka: offset не сохранён", "error", err)
		}
		c.kafka.AllowRebalance()
	}
}

// handleWithRetry повторяет обработку, пока база или Kafka недоступны: терять событие нельзя.
func (c *Consumer) handleWithRetry(ctx context.Context, record *kgo.Record) bool {
	ctx, span := tracing.Start(tracing.Continue(ctx, carried(record)), "process "+record.Topic, trace.SpanKindConsumer,
		attribute.String("messaging.system", "kafka"), attribute.String("messaging.destination.name", record.Topic),
		attribute.String("messaging.kafka.message.key", string(record.Key)),
		attribute.Int("messaging.destination.partition.id", int(record.Partition)), attribute.Int64("messaging.kafka.offset", record.Offset))
	defer span.End()
	delay := 200 * time.Millisecond
	for {
		err := c.handle(ctx, record)
		if err == nil {
			return true
		}
		slog.ErrorContext(ctx, "событие не обработано, попробуем снова",
			"partition", record.Partition, "offset", record.Offset, "error", err)
		span.RecordError(err)
		select {
		case <-ctx.Done():
			return false
		case <-time.After(delay):
		}
		delay = min(delay*2, 5*time.Second)
	}
}

// carried достаёт из сообщения путь запроса, из-за которого оно появилось.
func carried(record *kgo.Record) string {
	for _, h := range record.Headers {
		if h.Key == tracing.Header {
			return string(h.Value)
		}
	}
	return ""
}

func (c *Consumer) handle(ctx context.Context, record *kgo.Record) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	event, err := Parse(record.Value)
	if errors.Is(err, ErrSkip) {
		return nil
	}
	if err != nil {
		return c.toDLQ(ctx, record, err)
	}
	applied, err := c.accept(ctx, event)
	if err != nil {
		return err
	}
	slog.InfoContext(ctx, "событие обработано", "event_id", event.ID, "kind", string(event.Kind), "applied", applied)
	return nil
}

// toDLQ откладывает сообщение, которое не удалось разобрать, чтобы оно не остановило очередь.
func (c *Consumer) toDLQ(ctx context.Context, record *kgo.Record, reason error) error {
	slog.WarnContext(ctx, "событие отправлено в DLQ", "partition", record.Partition, "offset", record.Offset, "reason", reason)
	return c.kafka.ProduceSync(ctx, &kgo.Record{
		Topic: DLQTopic,
		Key:   record.Key,
		Value: record.Value,
		Headers: []kgo.RecordHeader{
			{Key: "error", Value: []byte(reason.Error())},
			{Key: "source", Value: fmt.Appendf(nil, "%s/%d/%d", record.Topic, record.Partition, record.Offset)},
			{Key: tracing.Header, Value: []byte(tracing.Carry(ctx))},
		},
	}).FirstErr()
}
