// Точка входа тестового платёжного шлюза. Он играет роль внешней системы и к магазину не относится.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/kkllchkv/fat-coconut-ecom/services/gateway/internal/gateway"
	"github.com/kkllchkv/fat-coconut-ecom/services/gateway/internal/handler"
	"github.com/kkllchkv/fat-coconut-ecom/services/gateway/internal/tracing"
)

func main() {
	flush := tracing.Setup("gateway")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	err := run(ctx)
	if err != nil {
		slog.Error("сервис остановлен с ошибкой", "error", err)
	}
	flush()
	if err != nil {
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	for _, name := range []string{"GATEWAY_API_KEY", "GATEWAY_WEBHOOK_SECRET", "GATEWAY_CONTROL_TOKEN"} {
		if os.Getenv(name) == "" {
			return fmt.Errorf("не задана переменная окружения %s", name)
		}
	}
	webhookDelay, err := time.ParseDuration(optional("WEBHOOK_DELAY", "5s"))
	if err != nil {
		return fmt.Errorf("WEBHOOK_DELAY: %w", err)
	}
	lateDelay, err := time.ParseDuration(optional("LATE_SUCCESS_DELAY", "5s"))
	if err != nil {
		return fmt.Errorf("LATE_SUCCESS_DELAY: %w", err)
	}
	timeoutDelay, err := time.ParseDuration(optional("TIMEOUT_DELAY", "10s"))
	if err != nil {
		return fmt.Errorf("TIMEOUT_DELAY: %w", err)
	}

	sender := gateway.NewSender(ctx, os.Getenv("GATEWAY_WEBHOOK_SECRET"), webhookDelay)
	h := handler.New(gateway.New(lateDelay, sender.Send), handler.Config{
		PublicURL:    strings.TrimRight(optional("PUBLIC_URL", "http://localhost:8090"), "/"),
		APIKey:       os.Getenv("GATEWAY_API_KEY"),
		ControlToken: os.Getenv("GATEWAY_CONTROL_TOKEN"),
		TimeoutDelay: timeoutDelay,
	})

	server := &http.Server{Addr: optional("HTTP_ADDR", ":8090"), Handler: h.Routes(), ReadHeaderTimeout: 5 * time.Second}
	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	slog.Info("сервис запущен", "addr", server.Addr)

	select {
	case err := <-failed:
		return fmt.Errorf("HTTP-сервер: %w", err)
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("остановка: %w", err)
	}
	slog.Info("сервис остановлен")
	return nil
}

func optional(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
