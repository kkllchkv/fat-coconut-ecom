// Точка входа сервиса orders. Здесь только сборка частей вместе, без правил и SQL.
//
//	orders          запустить HTTP-сервер
//	orders migrate  применить миграции и завершиться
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

	"github.com/kkllchkv/fat-coconut-ecom/services/orders/internal/cache"
	"github.com/kkllchkv/fat-coconut-ecom/services/orders/internal/config"
	"github.com/kkllchkv/fat-coconut-ecom/services/orders/internal/events"
	"github.com/kkllchkv/fat-coconut-ecom/services/orders/internal/handler"
	"github.com/kkllchkv/fat-coconut-ecom/services/orders/internal/live"
	"github.com/kkllchkv/fat-coconut-ecom/services/orders/internal/photo"
	"github.com/kkllchkv/fat-coconut-ecom/services/orders/internal/repository"
	"github.com/kkllchkv/fat-coconut-ecom/services/orders/internal/service"
	"github.com/kkllchkv/fat-coconut-ecom/services/orders/internal/token"
	"github.com/kkllchkv/fat-coconut-ecom/services/orders/internal/tracing"
	"github.com/kkllchkv/fat-coconut-ecom/services/orders/migrations"
)

func main() {
	flush := tracing.Setup("orders")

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
		kgo.ConsumeTopics(events.PaymentsTopic),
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

	bus := live.NewBus(redisClient)
	svc := service.New(cache.New(repository.New(db), redisClient, cfg.CatalogTTL), bus, photo.Normalize)
	// Redis здесь не проверяем: без него магазин продолжает продавать.
	ready := func(ctx context.Context) error { return errors.Join(db.Ping(ctx), kafka.Ping(ctx)) }
	h := handler.New(svc, tokens, bus, ready, ctx.Done())

	// Рядом с HTTP работают два фоновых процесса: отправка событий и чтение итогов оплаты.
	outbox := events.NewOutbox(db, kafka, cfg.OutboxInterval)
	consumer := events.NewConsumer(kafka, func(ctx context.Context, p events.Payment) (bool, error) {
		if p.Type == events.PaymentRefunded {
			return svc.ApplyRefund(ctx, service.RefundResult{
				EventID: p.EventID, OrderID: p.OrderID, Total: p.RefundedTotal, Full: p.FullyRefunded,
			})
		}
		return svc.ApplyPayment(ctx, service.PaymentResult{
			EventID: p.EventID, OrderID: p.OrderID, Paid: p.Type == events.PaymentSucceeded,
		})
	})
	var background sync.WaitGroup
	background.Go(func() { outbox.Run(ctx) })
	background.Go(func() { consumer.Run(ctx) })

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
