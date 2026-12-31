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
	SMTPAddr      string
	MailFrom      string
	ShopURL       string
	SendInterval  time.Duration
	RetryDelay    time.Duration // пауза после первой неудачи, дальше она удваивается
}

// DatabaseURL нужен отдельно: миграциям остальные настройки не требуются.
func DatabaseURL() (string, error) {
	return required("DATABASE_URL")
}

func Load() (Config, error) {
	var cfg Config
	var brokers string
	for _, v := range []struct {
		name   string
		target *string
	}{
		{"DATABASE_URL", &cfg.DatabaseURL},
		{"JWT_PUBLIC_KEY_FILE", &cfg.PublicKeyFile},
		{"KAFKA_BROKERS", &brokers},
		{"SMTP_ADDR", &cfg.SMTPAddr},
		{"MAIL_FROM", &cfg.MailFrom},
		{"SHOP_URL", &cfg.ShopURL},
	} {
		value, err := required(v.name)
		if err != nil {
			return cfg, err
		}
		*v.target = value
	}
	cfg.KafkaBrokers = strings.Split(brokers, ",")
	cfg.ShopURL = strings.TrimRight(cfg.ShopURL, "/")
	for _, v := range []struct {
		name, fallback string
		target         *time.Duration
	}{
		{"SEND_INTERVAL", "500ms", &cfg.SendInterval},
		{"RETRY_DELAY", "2s", &cfg.RetryDelay},
	} {
		value, err := time.ParseDuration(optional(v.name, v.fallback))
		if err != nil || value <= 0 {
			return cfg, fmt.Errorf("%s: нужен срок больше нуля, например %s", v.name, v.fallback)
		}
		*v.target = value
	}
	cfg.HTTPAddr = optional("HTTP_ADDR", ":8084")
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
