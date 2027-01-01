// Точка входа сервиса delivery. Здесь только сборка частей вместе, без правил и SQL.
//
//	delivery          запустить HTTP и gRPC
//	delivery migrate  применить миграции и завершиться
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/twmb/franz-go/pkg/kgo"
	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"

	"github.com/kkllchkv/fat-coconut-ecom/services/delivery/gen/courierv1"
	"github.com/kkllchkv/fat-coconut-ecom/services/delivery/internal/config"
	"github.com/kkllchkv/fat-coconut-ecom/services/delivery/internal/events"
	"github.com/kkllchkv/fat-coconut-ecom/services/delivery/internal/handler"
	"github.com/kkllchkv/fat-coconut-ecom/services/delivery/internal/live"
	"github.com/kkllchkv/fat-coconut-ecom/services/delivery/internal/repository"
	"github.com/kkllchkv/fat-coconut-ecom/services/delivery/internal/rpc"
	"github.com/kkllchkv/fat-coconut-ecom/services/delivery/internal/service"
	"github.com/kkllchkv/fat-coconut-ecom/services/delivery/internal/token"
	"github.com/kkllchkv/fat-coconut-ecom/services/delivery/internal/tracing"
	"github.com/kkllchkv/fat-coconut-ecom/services/delivery/migrations"
)

func main() {
	flush := tracing.Setup("delivery")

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

	// Короткие ожидания: если Redis завис, курьер и покупатель не должны ждать вместе с ним.
	options, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		return fmt.Errorf("REDIS_URL: %w", err)
	}
	options.DialTimeout, options.ReadTimeout, options.WriteTimeout = 500*time.Millisecond, 500*time.Millisecond, 500*time.Millisecond
	options.MaxRetries = 1
	redisClient := redis.NewClient(options)
	defer redisClient.Close()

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

	bus := live.NewBus(redisClient)
	svc := service.New(repository.New(db), bus, service.Calendar{Zone: cfg.Zone, Capacity: cfg.SlotCapacity})
	// Redis здесь не проверяем: без него доставка работает, а страница переходит на опрос.
	ready := func(ctx context.Context) error { return errors.Join(db.Ping(ctx), kafka.Ping(ctx)) }
	h := handler.New(svc, tokens, bus, ready, ctx.Done())

	// Рядом с HTTP и gRPC работают два фоновых процесса: отправка событий и чтение оплат.
	var background sync.WaitGroup
	background.Go(func() { events.NewOutbox(db, kafka, cfg.OutboxInterval).Run(ctx) })
	background.Go(func() {
		events.NewConsumer(kafka, func(ctx context.Context, p events.Payment) (bool, error) {
			if p.Refunded {
				return svc.Refunded(ctx, p.EventID, p.OrderID)
			}
			return svc.Paid(ctx, p.EventID, p.OrderID, p.UserID)
		}).Run(ctx)
	})

	rpcServer := grpc.NewServer(rpc.Auth(tokens)...)
	courierv1.RegisterCourierServiceServer(rpcServer, rpc.New(svc, ctx.Done()))
	reflection.Register(rpcServer) // Postman и grpcurl узнают методы без .proto файла
	listener, err := net.Listen("tcp", cfg.GRPCAddr)
	if err != nil {
		return fmt.Errorf("gRPC: %w", err)
	}
	server := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           h.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	// Серверы работают в отдельных горутинах, а эта функция ждёт ошибку или сигнал остановки.
	failed := make(chan error, 2)
	go func() { failed <- server.ListenAndServe() }()
	go func() { failed <- rpcServer.Serve(listener) }()
	slog.Info("сервис запущен", "addr", cfg.HTTPAddr, "grpc_addr", cfg.GRPCAddr)

	select {
	case err := <-failed:
		return fmt.Errorf("сервер: %w", err)
	case <-ctx.Done():
	}

	// Даём начатым запросам до 10 секунд, чтобы закончиться.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	timer := time.AfterFunc(5*time.Second, rpcServer.Stop) // поток координат сам не закончится
	rpcServer.GracefulStop()
	timer.Stop()
	if err := server.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("остановка: %w", err)
	}
	background.Wait()
	slog.Info("сервис остановлен")
	return nil
}
