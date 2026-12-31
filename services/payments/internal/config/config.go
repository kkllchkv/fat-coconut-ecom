// Package config читает настройки из переменных окружения.
package config

import (
	"fmt"
	"os"
	"strings"
	"time"
)

type Config struct {
	HTTPAddr      string
	DatabaseURL   string
	PublicKeyFile string
	KafkaBrokers  []string
	RedisURL      string

	GatewayURL    string
	GatewayAPIKey string
	WebhookSecret string
	WebhookURL    string // куда шлюз пришлёт итог
	ReturnURL     string // куда шлюз вернёт покупателя, {order_id} заменяется на номер заказа

	GatewayTimeout    time.Duration // сколько ждать ответа шлюза
	PaymentTTL        time.Duration // сколько времени есть на оплату
	RetryInterval     time.Duration // пауза перед повтором, если шлюз не ответил
	ReconcileInterval time.Duration // как часто сверять статус открытых сессий
	StuckAfter        time.Duration // через сколько зависшую операцию показывать администратору
	OutboxInterval    time.Duration
}

// DatabaseURL нужен отдельно: миграциям остальные настройки не требуются.
func DatabaseURL() (string, error) {
	return required("DATABASE_URL")
}

func Load() (Config, error) {
	cfg := Config{HTTPAddr: optional("HTTP_ADDR", ":8083")}
	var brokers string
	for _, s := range []struct {
		name string
		dst  *string
	}{
		{"DATABASE_URL", &cfg.DatabaseURL},
		{"JWT_PUBLIC_KEY_FILE", &cfg.PublicKeyFile},
		{"KAFKA_BROKERS", &brokers},
		{"REDIS_URL", &cfg.RedisURL},
		{"GATEWAY_URL", &cfg.GatewayURL},
		{"GATEWAY_API_KEY", &cfg.GatewayAPIKey},
		{"GATEWAY_WEBHOOK_SECRET", &cfg.WebhookSecret},
		{"WEBHOOK_URL", &cfg.WebhookURL},
		{"RETURN_URL", &cfg.ReturnURL},
	} {
		value, err := required(s.name)
		if err != nil {
			return cfg, err
		}
		*s.dst = value
	}
	cfg.KafkaBrokers = strings.Split(brokers, ",")

	for _, d := range []struct {
		name, fallback string
		dst            *time.Duration
	}{
		{"GATEWAY_TIMEOUT", "3s", &cfg.GatewayTimeout},
		{"PAYMENT_TTL", "15m", &cfg.PaymentTTL},
		{"RETRY_INTERVAL", "2s", &cfg.RetryInterval},
		{"RECONCILE_INTERVAL", "30s", &cfg.ReconcileInterval},
		{"STUCK_AFTER", "5m", &cfg.StuckAfter},
		{"OUTBOX_INTERVAL", "500ms", &cfg.OutboxInterval},
	} {
		value, err := time.ParseDuration(optional(d.name, d.fallback))
		if err != nil {
			return cfg, fmt.Errorf("%s: %w", d.name, err)
		}
		if value <= 0 {
			return cfg, fmt.Errorf("%s должен быть больше нуля", d.name)
		}
		*d.dst = value
	}
	return cfg, nil
}

func required(name string) (string, error) {
	value := os.Getenv(name)
	if value == "" {
		return "", fmt.Errorf("не задана переменная окружения %s", name)
	}
	return value, nil
}

func optional(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
