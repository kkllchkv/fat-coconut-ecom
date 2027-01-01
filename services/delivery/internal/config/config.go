// Package config читает настройки из переменных окружения.
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // в маленьком образе нет базы часовых поясов
)

type Config struct {
	HTTPAddr       string
	GRPCAddr       string
	DatabaseURL    string
	PublicKeyFile  string
	KafkaBrokers   []string
	RedisURL       string
	OutboxInterval time.Duration
	Zone           *time.Location // по этому времени работает магазин
	SlotCapacity   int
}

// DatabaseURL нужен отдельно: миграциям остальные настройки не требуются.
func DatabaseURL() (string, error) {
	return Required("DATABASE_URL")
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
		{"REDIS_URL", &cfg.RedisURL},
	} {
		value, err := Required(v.name)
		if err != nil {
			return cfg, err
		}
		*v.target = value
	}
	cfg.KafkaBrokers = strings.Split(brokers, ",")
	var err error
	if cfg.OutboxInterval, err = Duration("OUTBOX_INTERVAL", "500ms"); err != nil {
		return cfg, err
	}
	if cfg.Zone, err = time.LoadLocation(Optional("SHOP_TIMEZONE", "Asia/Ho_Chi_Minh")); err != nil {
		return cfg, fmt.Errorf("SHOP_TIMEZONE: %w", err)
	}
	if cfg.SlotCapacity, err = strconv.Atoi(Optional("SLOT_CAPACITY", "5")); err != nil || cfg.SlotCapacity < 1 {
		return cfg, fmt.Errorf("SLOT_CAPACITY: нужно целое число от 1")
	}
	cfg.HTTPAddr = Optional("HTTP_ADDR", ":8085")
	cfg.GRPCAddr = Optional("GRPC_ADDR", ":50051")
	return cfg, nil
}

func Duration(name, fallback string) (time.Duration, error) {
	value, err := time.ParseDuration(Optional(name, fallback))
	if err != nil || value <= 0 {
		return 0, fmt.Errorf("%s: нужен срок больше нуля, например %s", name, fallback)
	}
	return value, nil
}

func Required(name string) (string, error) {
	value := os.Getenv(name)
	if value == "" {
		return "", fmt.Errorf("не задана переменная окружения %s", name)
	}
	return value, nil
}

func Optional(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
