// Package cache 给底层存储加一层 Redis 缓存（cache-aside）：先查 Redis，没有再查底层，查到写回。
// CachedStore 和 repository.Repo 一样有 Insert、FindURL，所以也满足 service.LinkStore，service 不用改。
package cache

import (
	"context"
	"errors"
	"github.com/nAkan0-cn/go-shortlink/internal/repository"
	"github.com/redis/go-redis/v9"
	"hash/fnv"
	"log"
	"math/rand"
	"sync"
	"time"
)

// Store 是被包在里面的底层存储
type Store interface {
	Insert(ctx context.Context, code, url string) (int64, error)
	FindURL(ctx context.Context, code string) (string, error)
	IncrClicks(ctx context.Context, code string) error
	FindClicks(ctx context.Context, code string) (int64, error)
	AddClicks(ctx context.Context, code string, n int64) error
}

const (
	baseTTL    = 10 * time.Minute // 正常写回的过期时间
	jitter     = time.Minute      // 写回时再加 0～1 分钟随机，避免大量 key 同时过期（雪崩）
	nullTTL    = time.Minute      // 查不到的短码写空值，空值的过期时间（防缓存穿透）
	flushBatch = 1000             // 一轮最多取多少个短码
)

type CachedStore struct {
	next   Store          // 底层存储（真实运行时是 *repository.Repo）
	rdb    *redis.Client  // Redis 客户端
	prefix string         // key 前缀，运行时用 "shortlink:s:"，测试用单独的前缀
	locks  [64]sync.Mutex // 防击穿：每个短码按哈希用其中一把，不同短码偶尔会共用
}

// lockFor 算出这个短码用哪一把锁。必须返回指针，锁复制出来就是另一把了。
func (c *CachedStore) lockFor(code string) *sync.Mutex {
	h := fnv.New32a()
	h.Write([]byte(code))
	n := h.Sum32()
	return &c.locks[n%64]
}

func New(next Store, rdb *redis.Client, prefix string) *CachedStore {
	return &CachedStore{next: next, rdb: rdb, prefix: prefix}
}
func (c *CachedStore) clickKey(code string) string {
	return c.prefix + "clicks:" + code
}
func (c *CachedStore) dirtyKey() string {
	return c.prefix + "clicks:dirty"
}

// Insert 不经过缓存，直接交给底层存储。
func (c *CachedStore) Insert(ctx context.Context, code, url string) (int64, error) {
	return c.next.Insert(ctx, code, url)
}

// FindURL：先查 Redis，命中直接返回（空值表示短码不存在），命中的请求不拿锁。
// 没命中：同一个短码只放一个请求去查底层（防击穿），其他人等它写回缓存。
// Redis 出错：只记日志，不拿锁，直接查底层（降级）。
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
		return c.loadAndSave(ctx, code)
	}

	lock := c.lockFor(code)
	lock.Lock()
	defer lock.Unlock()

	// 排队的时候，前一个请求可能已经写好缓存了，所以拿到锁要再查一次。
	urlRedis, err1 := c.rdb.Get(ctx, key).Result()
	if err1 == nil {
		if urlRedis == "" {
			return "", repository.ErrNotFound
		}
		return urlRedis, nil
	}
	if !errors.Is(err1, redis.Nil) {
		log.Println("redis get:", err1)
	}

	return c.loadAndSave(ctx, code)
}

// loadAndSave 查底层存储，并把结果写回 Redis；短码不存在就写空值。写 Redis 失败只记日志。
func (c *CachedStore) loadAndSave(ctx context.Context, code string) (string, error) {
	key := c.prefix + code

	urlSql, err := c.next.FindURL(ctx, code)
	if errors.Is(err, repository.ErrNotFound) {
		if err1 := c.rdb.Set(ctx, key, "", nullTTL).Err(); err1 != nil {
			log.Println("redis set:", err1)
		}
		return "", err
	}
	if err != nil {
		return "", err
	}

	if err1 := c.rdb.Set(ctx, key, urlSql, baseTTL+time.Duration(rand.Int63n(int64(jitter)))).Err(); err1 != nil {
		log.Println("redis set:", err1)
	}
	return urlSql, nil
}

// IncrClicks 先在 Redis 里攒，后台定时写回 MySQL；FindClicks 返回 MySQL 的数加上 Redis 里攒着的数

func (c *CachedStore) IncrClicks(ctx context.Context, code string) error {

	pipe := c.rdb.Pipeline()
	incr := pipe.Incr(ctx, c.clickKey(code))
	sadd := pipe.SAdd(ctx, c.dirtyKey(), code)
	pipe.Exec(ctx)
	if incr.Err() != nil {
		log.Println("redis incr:", incr.Err())
		return c.next.IncrClicks(ctx, code)
	}
	if sadd.Err() != nil {
		log.Println(sadd.Err())
	}
	return nil
}

func (c *CachedStore) FindClicks(ctx context.Context, code string) (int64, error) {

	count, err := c.next.FindClicks(ctx, code)
	if err != nil {
		return 0, err
	}
	pending, err := c.rdb.Get(ctx, c.clickKey(code)).Int64()

	if errors.Is(err, redis.Nil) {
		return count, nil
	}
	if err != nil {
		log.Println("redis get clicks:", err)
		return count, nil
	}

	return count + pending, nil
}

// 把Redis中积攒的点击量写入到MySQL一轮，然后清空Redis中存储的原点击量
func (c *CachedStore) FlushClicks(ctx context.Context) error {
	codes, err := c.rdb.SPopN(ctx, c.dirtyKey(), flushBatch).Result()

	if err != nil {
		return err
	}

	for i := range codes {
		n, err1 := c.rdb.GetSet(ctx, c.clickKey(codes[i]), 0).Int64()
		if errors.Is(err1, redis.Nil) {
			continue
		}
		if err1 != nil {
			log.Println("redis getset:", err1)
			c.rdb.SAdd(ctx, c.dirtyKey(), codes[i])
			continue
		}

		err2 := c.next.AddClicks(ctx, codes[i], n)
		if errors.Is(err2, repository.ErrNotFound) {
			log.Println("flush clicks:", err2)
			continue
		}
		if err2 != nil {
			log.Println("flush clicks:", err2)
			c.rdb.IncrBy(ctx, c.clickKey(codes[i]), n)
			c.rdb.SAdd(ctx, c.dirtyKey(), codes[i])
			continue
		}
	}
	return nil
}

// 每隔interval写入MySQL一次，ctx取消后返回
func (c *CachedStore) RunFlusher(ctx context.Context, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			err := c.FlushClicks(ctx)
			if err != nil {
				log.Println(err)
			}
		}
	}
}
