// Package config читает настройки из переменных окружения.
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	HTTPAddr        string
	DatabaseURL     string
	PrivateKeyFile  string
	AccessTokenTTL  time.Duration
	RefreshTokenTTL time.Duration
	CookieSecure    bool
	RedisURL        string
	KafkaBrokers    []string
	OutboxInterval  time.Duration
	ResetTTL        time.Duration
	LoginAttempts   int
	LoginWindow     time.Duration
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
	if cfg.PrivateKeyFile, err = required("JWT_PRIVATE_KEY_FILE"); err != nil {
		return cfg, err
	}
	if cfg.AccessTokenTTL, err = time.ParseDuration(optional("ACCESS_TOKEN_TTL", "15m")); err != nil {
		return cfg, fmt.Errorf("ACCESS_TOKEN_TTL: %w", err)
	}
	if cfg.RefreshTokenTTL, err = time.ParseDuration(optional("REFRESH_TOKEN_TTL", "720h")); err != nil {
		return cfg, fmt.Errorf("REFRESH_TOKEN_TTL: %w", err)
	}
	if cfg.CookieSecure, err = strconv.ParseBool(optional("COOKIE_SECURE", "false")); err != nil {
		return cfg, fmt.Errorf("COOKIE_SECURE: %w", err)
	}
	if cfg.RedisURL, err = required("REDIS_URL"); err != nil {
		return cfg, err
	}
	brokers, err := required("KAFKA_BROKERS")
	if err != nil {
		return cfg, err
	}
	cfg.KafkaBrokers = strings.Split(brokers, ",")
	if cfg.OutboxInterval, err = time.ParseDuration(optional("OUTBOX_INTERVAL", "500ms")); err != nil || cfg.OutboxInterval <= 0 {
		return cfg, fmt.Errorf("OUTBOX_INTERVAL: нужен срок больше нуля, например 500ms")
	}
	if cfg.ResetTTL, err = time.ParseDuration(optional("RESET_TTL", "15m")); err != nil {
		return cfg, fmt.Errorf("RESET_TTL: %w", err)
	}
	if cfg.LoginAttempts, err = strconv.Atoi(optional("LOGIN_ATTEMPTS", "5")); err != nil {
		return cfg, fmt.Errorf("LOGIN_ATTEMPTS: %w", err)
	}
	if cfg.LoginWindow, err = time.ParseDuration(optional("LOGIN_WINDOW", "1m")); err != nil {
		return cfg, fmt.Errorf("LOGIN_WINDOW: %w", err)
	}
	cfg.HTTPAddr = optional("HTTP_ADDR", ":8081")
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
