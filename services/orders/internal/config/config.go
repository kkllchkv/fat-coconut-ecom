// Package config читает настройки из переменных окружения.
package config

import (
	"fmt"
	"os"
	"strings"
	"time"
)

type Config struct {
	HTTPAddr       string
	DatabaseURL    string
	PublicKeyFile  string
	KafkaBrokers   []string
	RedisURL       string
	CatalogTTL     time.Duration // сколько живёт ответ каталога в Redis
	OutboxInterval time.Duration
}

// DatabaseURL нужен отдельно: миграциям остальные настройки не требуются.
func DatabaseURL() (string, error) {
	return required("DATABASE_URL")
}

func Load() (Config, error) {
	var cfg Config
	var err error

	if cfg.DatabaseURL, err = DatabaseURL(); err != nil {
		return cfg, err
	}
	if cfg.PublicKeyFile, err = required("JWT_PUBLIC_KEY_FILE"); err != nil {
		return cfg, err
	}
	brokers, err := required("KAFKA_BROKERS")
	if err != nil {
		return cfg, err
	}
	cfg.KafkaBrokers = strings.Split(brokers, ",")
	if cfg.OutboxInterval, err = time.ParseDuration(optional("OUTBOX_INTERVAL", "500ms")); err != nil {
		return cfg, fmt.Errorf("OUTBOX_INTERVAL: %w", err)
	}
	if cfg.OutboxInterval <= 0 {
		return cfg, fmt.Errorf("OUTBOX_INTERVAL должен быть больше нуля")
	}
	if cfg.RedisURL, err = required("REDIS_URL"); err != nil {
		return cfg, err
	}
	if cfg.CatalogTTL, err = time.ParseDuration(optional("CATALOG_CACHE_TTL", "30s")); err != nil || cfg.CatalogTTL <= 0 {
		return cfg, fmt.Errorf("CATALOG_CACHE_TTL: нужен срок больше нуля, например 30s")
	}
	cfg.HTTPAddr = optional("HTTP_ADDR", ":8082")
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
