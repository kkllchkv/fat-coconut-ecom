// Точка входа сервиса auth. Здесь только сборка частей вместе, без правил и SQL.
//
//	auth          запустить HTTP-сервер
//	auth migrate  применить миграции и завершиться
//	auth make-admin buyer@example.com    дать пользователю роль администратора
//	auth make-courier rider@example.com  дать пользователю роль курьера
//
// Если задана COURIER_PASSWORD, make-courier сначала создаст аккаунт: так появляется тестовый курьер.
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

	"github.com/kkllchkv/fat-coconut-ecom/services/auth/internal/config"
	"github.com/kkllchkv/fat-coconut-ecom/services/auth/internal/events"
	"github.com/kkllchkv/fat-coconut-ecom/services/auth/internal/handler"
	"github.com/kkllchkv/fat-coconut-ecom/services/auth/internal/repository"
	"github.com/kkllchkv/fat-coconut-ecom/services/auth/internal/service"
	"github.com/kkllchkv/fat-coconut-ecom/services/auth/internal/store"
	"github.com/kkllchkv/fat-coconut-ecom/services/auth/internal/token"
	"github.com/kkllchkv/fat-coconut-ecom/services/auth/internal/tracing"
	"github.com/kkllchkv/fat-coconut-ecom/services/auth/migrations"
)

func main() {
	flush := tracing.Setup("auth")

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
		databaseURL, err := config.DatabaseURL()
		if err != nil {
			return err
		}
		switch {
		case args[0] == "migrate":
			return migrations.Up(ctx, databaseURL)
		case args[0] == "make-admin" && len(args) == 2:
			return setRole(ctx, databaseURL, args[1], service.RoleAdmin, "")
		case args[0] == "make-courier" && len(args) == 2:
			return setRole(ctx, databaseURL, args[1], service.RoleCourier, os.Getenv("COURIER_PASSWORD"))
		}
		return fmt.Errorf("неизвестная команда %q", args)
	}
	return serve(ctx)
}

func setRole(ctx context.Context, databaseURL, email, role, password string) error {
	db, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return fmt.Errorf("подключение к базе: %w", err)
	}
	defer db.Close()
	svc := service.New(repository.New(db), nil, nil, service.Config{})
	if password != "" {
		if _, err := svc.Register(ctx, email, password, "en"); err != nil && !errors.Is(err, service.ErrEmailTaken) {
			return fmt.Errorf("%s: %w", email, err)
		}
	}
	if err := svc.SetRole(ctx, email, role); err != nil {
		return fmt.Errorf("%s: %w", email, err)
	}
	slog.Info("роль выдана", "email", email, "role", role)
	return nil
}

func serve(ctx context.Context) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	db, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("подключение к базе: %w", err)
	}
	defer db.Close()

	tokens, err := token.NewManager(cfg.PrivateKeyFile, cfg.AccessTokenTTL)
	if err != nil {
		return err
	}

	// Короткие ожидания: если Redis завис, покупатель не должен ждать вместе с ним.
	options, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		return fmt.Errorf("REDIS_URL: %w", err)
	}
	options.DialTimeout, options.ReadTimeout, options.WriteTimeout = 500*time.Millisecond, 500*time.Millisecond, 500*time.Millisecond
	options.MaxRetries = 1
	redisClient := redis.NewClient(options)
	defer redisClient.Close()

	// Клиент подключится сам, когда появится что отправить. Без Kafka вход работает, письма ждут.
	kafka, err := kgo.NewClient(kgo.SeedBrokers(cfg.KafkaBrokers...))
	if err != nil {
		return fmt.Errorf("подключение к Kafka: %w", err)
	}
	defer kafka.Close()
	var background sync.WaitGroup
	background.Go(func() { events.NewOutbox(db, kafka, cfg.OutboxInterval).Run(ctx) })

	// Слои собираются снизу вверх: база → правила → HTTP.
	repo := repository.New(db)
	svc := service.New(repo, store.New(redisClient), tokens, service.Config{
		RefreshTTL: cfg.RefreshTokenTTL, ResetTTL: cfg.ResetTTL,
		LoginAttempts: cfg.LoginAttempts, LoginWindow: cfg.LoginWindow,
	})
	// Redis здесь не проверяем: без него вход работает.
	ready := func(ctx context.Context) error { return errors.Join(db.Ping(ctx), kafka.Ping(ctx)) }
	h := handler.New(svc, cfg.CookieSecure, ready)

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
