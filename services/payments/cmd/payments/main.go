// Точка входа сервиса payments. Здесь только сборка частей вместе, без правил и SQL.
//
//	payments          запустить HTTP-сервер
//	payments migrate  применить миграции и завершиться
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/kkllchkv/fat-coconut-ecom/services/payments/internal/config"
	"github.com/kkllchkv/fat-coconut-ecom/services/payments/internal/events"
	"github.com/kkllchkv/fat-coconut-ecom/services/payments/internal/gateway"
	"github.com/kkllchkv/fat-coconut-ecom/services/payments/internal/handler"
	"github.com/kkllchkv/fat-coconut-ecom/services/payments/internal/live"
	"github.com/kkllchkv/fat-coconut-ecom/services/payments/internal/repository"
	"github.com/kkllchkv/fat-coconut-ecom/services/payments/internal/service"
	"github.com/kkllchkv/fat-coconut-ecom/services/payments/internal/token"
	"github.com/kkllchkv/fat-coconut-ecom/services/payments/internal/tracing"
	"github.com/kkllchkv/fat-coconut-ecom/services/payments/migrations"
)

func main() {
	flush := tracing.Setup("payments")

	// Docker при остановке присылает SIGTERM. Тогда ctx отменяется, и сервис завершается аккуратно.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	err := run(ctx, os.Args[1:])
	if err != nil {
		slog.Error("сервис остановлен с ошибкой", "error", err)
	}
	flush()
	if err != nil {
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) > 0 {
		if args[0] != "migrate" {
			return fmt.Errorf("неизвестная команда %q", args[0])
		}
		databaseURL, err := config.DatabaseURL()
		if err != nil {
			return err
		}
		return migrations.Up(ctx, databaseURL)
	}
	return serve(ctx)
}

func serve(ctx context.Context) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	tokens, err := token.NewVerifier(cfg.PublicKeyFile)
	if err != nil {
		return err
	}
	db, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("подключение к базе: %w", err)
	}
	defer db.Close()

	kafka, err := kgo.NewClient(
		kgo.SeedBrokers(cfg.KafkaBrokers...),
		kgo.ConsumerGroup(events.ConsumerGroup),
		kgo.ConsumeTopics(events.OrdersTopic),
		// Новая группа начинает с самого начала топика, чтобы не пропустить событие.
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()),
		kgo.DisableAutoCommit(),
		// Партицию не отберут, пока мы не закончили обрабатывать полученную пачку.
		kgo.BlockRebalanceOnPoll(),
	)
	if err != nil {
		return fmt.Errorf("подключение к Kafka: %w", err)
	}
	defer kafka.CloseAllowingRebalance()

	// Короткие ожидания: если Redis завис, покупатель не должен ждать вместе с ним.
	options, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		return fmt.Errorf("REDIS_URL: %w", err)
	}
	options.DialTimeout, options.ReadTimeout, options.WriteTimeout = 500*time.Millisecond, 500*time.Millisecond, 500*time.Millisecond
	options.MaxRetries = 1
	redisClient := redis.NewClient(options)
	defer redisClient.Close()

	client := gateway.NewClient(cfg.GatewayURL, cfg.GatewayAPIKey, cfg.WebhookURL, cfg.GatewayTimeout)
	svc := service.New(repository.New(db), client, live.NewBus(redisClient), service.Config{
		ReturnURL: cfg.ReturnURL, PaymentTTL: cfg.PaymentTTL, GatewayTimeout: cfg.GatewayTimeout,
		Timing: service.Timing{
			RetryInterval: cfg.RetryInterval, ReconcileInterval: cfg.ReconcileInterval, StuckAfter: cfg.StuckAfter,
		},
	})
	// Redis здесь не проверяем: без него платежи продолжают работать.
	ready := func(ctx context.Context) error { return errors.Join(db.Ping(ctx), kafka.Ping(ctx)) }
	h := handler.New(svc, tokens, cfg.WebhookSecret, ready)

	// Рядом с HTTP работают три фоновых процесса: отправка событий, чтение заказов
	// и ведение платежей и возвратов.
	outbox := events.NewOutbox(db, kafka, cfg.OutboxInterval)
	consumer := events.NewConsumer(kafka, func(ctx context.Context, o events.Order) (bool, error) {
		if o.Type == events.OrderCancelled {
			return svc.CancelOrder(ctx, o.EventID, o.OrderID)
		}
		return svc.CreatePayment(ctx, service.NewPayment{
			EventID: o.EventID, OrderID: o.OrderID, UserID: o.UserID, Amount: *o.Amount, Currency: o.Currency, Language: o.Language,
		})
	})
	var background sync.WaitGroup
	background.Go(func() { outbox.Run(ctx) })
	background.Go(func() { consumer.Run(ctx) })
	background.Go(func() { svc.Run(ctx) })

	server := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           h.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	// Сервер работает в отдельной горутине, а эта функция ждёт ошибку или сигнал остановки.
	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	slog.Info("сервис запущен", "addr", cfg.HTTPAddr)

	select {
	case err := <-failed:
		return fmt.Errorf("HTTP-сервер: %w", err)
	case <-ctx.Done():
	}

	// Даём начатым запросам до 10 секунд, чтобы закончиться.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("остановка: %w", err)
	}
	background.Wait()
	slog.Info("сервис остановлен")
	return nil
}
