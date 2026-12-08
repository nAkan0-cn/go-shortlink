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
}

const (
	baseTTL = 10 * time.Minute // 正常写回的过期时间
	jitter  = time.Minute      // 第 4 步：再加 0～1 分钟随机，防雪崩
	nullTTL = time.Minute      // 第 2 步：空值的过期时间，防穿透
)

type CachedStore struct {
	next   Store         // 底层存储（真实运行时是 *repository.Repo）
	rdb    *redis.Client // Redis 客户端
	prefix string        // key 前缀，真实运行用 "shortlink:s:"，测试用 "tutor:test:..."
}

func New(next Store, rdb *redis.Client, prefix string) *CachedStore {
	return &CachedStore{next: next, rdb: rdb, prefix: prefix}
}

// Insert：第 1 步。
func (c *CachedStore) Insert(ctx context.Context, code, url string) (int64, error) {
	return c.next.Insert(ctx, code, url)
}

// FindURL：第 1～4 步。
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
