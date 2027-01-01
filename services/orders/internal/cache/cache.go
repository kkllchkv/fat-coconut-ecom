// Package cache держит ответы каталога в Redis перед базой.
//
// Ключ содержит номер версии каталога. Когда меняется цена или остаток, версия растёт,
// и старые ответы больше никто не прочитает. Номер берётся до чтения базы, поэтому
// медленный запрос не положит устаревший ответ в новую версию.
package cache

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/kkllchkv/fat-coconut-ecom/services/orders/internal/service"
)

const versionKey = "catalog:version"

// Catalog добавляет кеш к хранилищу. Остальные методы хранилища работают как раньше.
type Catalog struct {
	service.Repository
	redis *redis.Client
	ttl   time.Duration
}

func New(repo service.Repository, client *redis.Client, ttl time.Duration) *Catalog {
	return &Catalog{Repository: repo, redis: client, ttl: ttl}
}

func (c *Catalog) Products(ctx context.Context, f service.ProductFilter) (service.ProductPage, error) {
	name, err := json.Marshal(f)
	if err != nil {
		return service.ProductPage{}, err
	}
	page, source, err := cached(ctx, c, "list:"+string(name), func() (service.ProductPage, error) {
		return c.Repository.Products(ctx, f)
	})
	page.Source = source
	return page, err
}

func (c *Catalog) Product(ctx context.Context, id int, language string) (service.Product, error) {
	product, source, err := cached(ctx, c, "item:"+language+":"+strconv.Itoa(id), func() (service.Product, error) {
		return c.Repository.Product(ctx, id, language)
	})
	product.Source = source
	return product, err
}

func (c *Catalog) CreateOrder(ctx context.Context, order service.NewOrder) (service.Order, bool, error) {
	result, created, err := c.Repository.CreateOrder(ctx, order)
	if created {
		c.invalidate(ctx)
	}
	return result, created, err
}

func (c *Catalog) CancelOrder(ctx context.Context, userID, orderID string) (service.Order, error) {
	order, err := c.Repository.CancelOrder(ctx, userID, orderID)
	if err == nil {
		c.invalidate(ctx)
	}
	return order, err
}

func (c *Catalog) ApplyPayment(ctx context.Context, result service.PaymentResult) (bool, error) {
	applied, err := c.Repository.ApplyPayment(ctx, result)
	if applied && !result.Paid {
		c.invalidate(ctx) // резерв вернулся
	}
	return applied, err
}

func (c *Catalog) UpdateProduct(ctx context.Context, change service.ProductChange) (service.AdminProduct, error) {
	product, err := c.Repository.UpdateProduct(ctx, change)
	if err == nil {
		c.invalidate(ctx)
	}
	return product, err
}

func (c *Catalog) CreateReview(ctx context.Context, in service.NewReview) (service.Review, error) {
	review, err := c.Repository.CreateReview(ctx, in)
	if err == nil {
		c.invalidate(ctx) // изменилась средняя оценка
	}
	return review, err
}

func (c *Catalog) DeleteReview(ctx context.Context, id, userID string, anyOwner bool) error {
	err := c.Repository.DeleteReview(ctx, id, userID, anyOwner)
	if err == nil {
		c.invalidate(ctx)
	}
	return err
}

// invalidate вызывается после сохранения в базе. Если Redis в этот момент недоступен,
// старые ответы проживут не дольше ttl.
func (c *Catalog) invalidate(ctx context.Context) {
	if err := c.redis.Incr(context.WithoutCancel(ctx), versionKey).Err(); err != nil {
		slog.WarnContext(ctx, "redis: кеш каталога не сброшен", "error", err)
	}
}

// cached ищет ответ в Redis, а если его там нет, читает базу. Ошибка Redis не мешает ответить.
func cached[T any](ctx context.Context, c *Catalog, name string, load func() (T, error)) (T, service.Source, error) {
	var value T
	version, err := c.redis.Get(ctx, versionKey).Result()
	if errors.Is(err, redis.Nil) {
		version, err = "0", nil
	}
	if err != nil {
		slog.WarnContext(ctx, "redis: каталог читаем из базы", "error", err)
		value, err = load()
		return value, service.SourceBypass, err
	}
	sum := sha256.Sum256([]byte(name))
	key := "catalog:v" + version + ":" + hex.EncodeToString(sum[:12])
	if raw, err := c.redis.Get(ctx, key).Bytes(); err == nil && json.Unmarshal(raw, &value) == nil {
		return value, service.SourceHit, nil
	}
	if value, err = load(); err != nil {
		return value, service.SourceMiss, err
	}
	if raw, err := json.Marshal(value); err == nil {
		if err := c.redis.Set(ctx, key, raw, c.ttl).Err(); err != nil {
			slog.WarnContext(ctx, "redis: ответ каталога не сохранён", "error", err)
		}
	}
	return value, service.SourceMiss, nil
}
