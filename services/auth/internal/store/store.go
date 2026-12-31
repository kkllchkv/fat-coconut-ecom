// Package store хранит в Redis то, что живёт недолго: счётчики входа и ссылки для нового пароля.
package store

import (
	"context"
	"encoding/hex"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/kkllchkv/fat-coconut-ecom/services/auth/internal/service"
)

type Store struct {
	redis *redis.Client
}

func New(client *redis.Client) *Store { return &Store{redis: client} }

// Счётчик и срок ставятся одной командой: если сервис упадёт между ними,
// счётчик без срока закрыл бы вход навсегда.
var hit = redis.NewScript(`
	local n = redis.call('INCR', KEYS[1])
	if n == 1 then redis.call('PEXPIRE', KEYS[1], ARGV[1]) end
	return {n, redis.call('PTTL', KEYS[1])}`)

func counterKey(counter string) string { return "auth:" + counter }

// Hit считает попытку и возвращает её номер и время до сброса счётчика.
func (s *Store) Hit(ctx context.Context, counter string, window time.Duration) (int, time.Duration, error) {
	out, err := hit.Run(ctx, s.redis, []string{counterKey(counter)}, window.Milliseconds()).Int64Slice()
	if err != nil {
		return 0, 0, err
	}
	return int(out[0]), time.Duration(out[1]) * time.Millisecond, nil
}

func (s *Store) Forget(ctx context.Context, counter string) error {
	return s.redis.Del(ctx, counterKey(counter)).Err()
}

func resetKey(tokenHash []byte) string { return "auth:reset:" + hex.EncodeToString(tokenHash) }

func (s *Store) SaveReset(ctx context.Context, tokenHash []byte, userID string, ttl time.Duration) error {
	return s.redis.Set(ctx, resetKey(tokenHash), userID, ttl).Err()
}

// TakeReset читает и удаляет ссылку одной командой: из двух одновременных запросов сработает один.
func (s *Store) TakeReset(ctx context.Context, tokenHash []byte) (string, error) {
	userID, err := s.redis.GetDel(ctx, resetKey(tokenHash)).Result()
	if errors.Is(err, redis.Nil) {
		return "", service.ErrNotFound
	}
	return userID, err
}
