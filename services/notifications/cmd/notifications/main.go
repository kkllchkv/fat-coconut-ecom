// Точка входа сервиса notifications. Здесь только сборка частей вместе, без правил и SQL.
//
//	notifications          запустить HTTP-сервер
//	notifications migrate  применить миграции и завершиться
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/mail"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/kkllchkv/fat-coconut-ecom/services/notifications/internal/config"
	"github.com/kkllchkv/fat-coconut-ecom/services/notifications/internal/events"
	"github.com/kkllchkv/fat-coconut-ecom/services/notifications/internal/handler"
	smtp "github.com/kkllchkv/fat-coconut-ecom/services/notifications/internal/mail"
	"github.com/kkllchkv/fat-coconut-ecom/services/notifications/internal/repository"
	"github.com/kkllchkv/fat-coconut-ecom/services/notifications/internal/service"
	"github.com/kkllchkv/fat-coconut-ecom/services/notifications/internal/token"
	"github.com/kkllchkv/fat-coconut-ecom/services/notifications/internal/tracing"
	"github.com/kkllchkv/fat-coconut-ecom/services/notifications/migrations"
)

func main() {
	flush := tracing.Setup("notifications")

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
		kgo.ConsumeTopics(events.UsersTopic, events.PaymentsTopic, events.DeliveryTopic),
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

	from, err := mail.ParseAddress(cfg.MailFrom)
	if err != nil {
		return fmt.Errorf("MAIL_FROM: %w", err)
	}
	svc := service.New(repository.New(db), smtp.New(cfg.SMTPAddr, *from), service.Config{ShopURL: cfg.ShopURL, RetryDelay: cfg.RetryDelay})
	// Почту здесь не проверяем: пока она не отвечает, письма ждут в базе.
	ready := func(ctx context.Context) error { return errors.Join(db.Ping(ctx), kafka.Ping(ctx)) }
	h := handler.New(svc, tokens, ready)

	// Рядом с HTTP работают два фоновых процесса: чтение событий и отправка писем.
	var background sync.WaitGroup
	background.Go(func() { events.NewConsumer(kafka, svc.Accept).Run(ctx) })
	background.Go(func() { svc.SendLoop(ctx, cfg.SendInterval) })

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
