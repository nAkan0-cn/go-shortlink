// Package cache 给底层存储加一层 Redis 缓存（cache-aside）：先查 Redis，没有再查底层，查到写回。
// CachedStore 和 repository.Repo 一样有 Insert、FindURL，所以也满足 service.LinkStore，service 不用改。
package cache

import (
	"context"
	"errors"
	"github.com/nAkan0-cn/go-shortlink/internal/repository"
	"github.com/redis/go-redis/v9"
	"log"
	"math/rand"
	"time"
)

// Store 是被包在里面的底层存储（方法和 service.LinkStore 一样）。
type Store interface {
	Insert(ctx context.Context, code, url string) (int64, error)
	FindURL(ctx context.Context, code string) (string, error)
	IncrClicks(ctx context.Context, code string) error
	FindClicks(ctx context.Context, code string) (int64, error)
}

const (
	baseTTL = 10 * time.Minute // 正常写回的过期时间
	jitter  = time.Minute      // 写回时再加 0～1 分钟随机，避免大量 key 同时过期（雪崩）
	nullTTL = time.Minute      // 查不到的短码写空值，空值的过期时间（防缓存穿透）
)

type CachedStore struct {
	next   Store         // 底层存储（真实运行时是 *repository.Repo）
	rdb    *redis.Client // Redis 客户端
	prefix string        // key 前缀，运行时用 "shortlink:s:"，测试用单独的前缀
}

func New(next Store, rdb *redis.Client, prefix string) *CachedStore {
	return &CachedStore{next: next, rdb: rdb, prefix: prefix}
}

// Insert 不经过缓存，直接交给底层存储。
func (c *CachedStore) Insert(ctx context.Context, code, url string) (int64, error) {
	return c.next.Insert(ctx, code, url)
}

// FindURL：先查 Redis，命中直接返回（空值表示短码不存在）；没命中查底层存储并写回。Redis 出错时只记日志、降级查底层。
func (c *CachedStore) FindURL(ctx context.Context, code string) (string, error) {

	key := c.prefix + code //存进 Redis 的 key 要在前面加上前缀
	urlRedis, err := c.rdb.Get(ctx, key).Result()

	if err == nil {

		if urlRedis == "" {
			return "", repository.ErrNotFound
		}

		return urlRedis, nil
	}

	if !errors.Is(err, redis.Nil) {
		log.Println("redis get:", err)
	}

	urlSql, err1 := c.next.FindURL(ctx, code)

	if errors.Is(err1, repository.ErrNotFound) {
		if err2 := c.rdb.Set(ctx, key, "", nullTTL).Err(); err2 != nil {
			log.Println("redis set:", err2)
		}
		return "", err1
	}
	if err1 != nil {
		return "", err1
	}

	if err2 := c.rdb.Set(ctx, key, urlSql, baseTTL+time.Duration(rand.Int63n(int64(jitter)))).Err(); err2 != nil {
		log.Println("redis set:", err2)
	}
	return urlSql, nil

}

// IncrClicks、FindClicks 不经过缓存（点击数一直在变），直接交给底层存储。

func (c *CachedStore) IncrClicks(ctx context.Context, code string) error {
	err := c.next.IncrClicks(ctx, code)
	return err
}

func (c *CachedStore) FindClicks(ctx context.Context, code string) (int64, error) {
	count, err := c.next.FindClicks(ctx, code)

	if err != nil {
		return 0, err
	}
	return count, nil
}
