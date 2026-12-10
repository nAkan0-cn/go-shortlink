package cache

// 点击计数：点击先攒在 Redis 里，不再每次都 UPDATE MySQL。
//   IncrClicks：INCR 计数 key（prefix+"clicks:"+code），再 SADD 把短码记进集合（prefix+"clicks:dirty"）。
//   FindClicks：MySQL 里的数 + Redis 里还没写回的数。
//   Redis 出错时降级：IncrClicks 改走底层（MySQL +1），FindClicks 只返回 MySQL 的数。
// 用本机 Redis 第 15 号库，key 带 "tutor:test:<测试名>:" 前缀，测完删掉；Redis 没开就跳过。（测试由 AI 辅助编写）

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/nAkan0-cn/go-shortlink/internal/repository"
)

func TestIncrClicksGoesToRedis(t *testing.T) {
	rdb, prefix := testRedis(t)
	f := newFake()
	c := New(f, rdb, prefix)
	ctx := context.Background()

	for i := 0; i < 3; i++ {
		if err := c.IncrClicks(ctx, "abc"); err != nil {
			t.Fatalf("第 %d 次 IncrClicks 返回错误 %v", i+1, err)
		}
	}
	if f.incrs != 0 {
		t.Errorf("IncrClicks 3 次，底层（MySQL）被调了 %d 次，想要 0 次：Redis 正常时点击先攒在 Redis 里", f.incrs)
	}
	got, err := rdb.Get(ctx, prefix+"clicks:abc").Result()
	if err != nil || got != "3" {
		t.Errorf("Redis 里 %q = %q（err=%v），想要 \"3\"（用 INCR，key 用 c.clickKey(code)）", prefix+"clicks:abc", got, err)
	}
	ok, err := rdb.SIsMember(ctx, prefix+"clicks:dirty", "abc").Result()
	if err != nil || !ok {
		t.Errorf("集合 %q 里没有 abc（err=%v）：INCR 之后要用 SADD 记下\"这个短码有还没写回的点击\"（key 用 c.dirtyKey()）", prefix+"clicks:dirty", err)
	}
}

func TestIncrClicksConcurrent(t *testing.T) {
	rdb, prefix := testRedis(t)
	c := New(newFake(), rdb, prefix)
	ctx := context.Background()

	const n = 50
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := c.IncrClicks(ctx, "abc"); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("并发 IncrClicks 返回错误 %v", err)
	}
	got, err := rdb.Get(ctx, prefix+"clicks:abc").Int64()
	if err != nil || got != n {
		t.Errorf("%d 个 goroutine 同时 IncrClicks，Redis 里的计数 = %d（err=%v），想要 %d（INCR 是原子的，不会丢）", n, got, err, n)
	}
}

func TestFindClicksAddsPending(t *testing.T) {
	rdb, prefix := testRedis(t)
	f := newFake()
	f.clicks["abc"] = 10 // 假装 MySQL 里已经有 10
	c := New(f, rdb, prefix)
	ctx := context.Background()

	n, err := c.FindClicks(ctx, "abc")
	if err != nil || n != 10 {
		t.Fatalf("Redis 里还没攒点击时 FindClicks = (%d, %v)，想要 (10, nil)：计数 key 不存在（redis.Nil）要当成 0", n, err)
	}
	for i := 0; i < 2; i++ {
		if err := c.IncrClicks(ctx, "abc"); err != nil {
			t.Fatalf("IncrClicks 返回错误 %v", err)
		}
	}
	n, err = c.FindClicks(ctx, "abc")
	if err != nil || n != 12 {
		t.Errorf("MySQL 里 10、Redis 里攒了 2，FindClicks = (%d, %v)，想要 (12, nil)", n, err)
	}
}

func TestFindClicksNotFound(t *testing.T) {
	rdb, prefix := testRedis(t)
	c := New(newFake(), rdb, prefix)
	if _, err := c.FindClicks(context.Background(), "nope"); !errors.Is(err, repository.ErrNotFound) {
		t.Errorf("底层说找不到时 FindClicks 错误 = %v，想要原样交出 ErrNotFound", err)
	}
}

func TestClicksRedisDown(t *testing.T) {
	// 端口 1 上没有 Redis：模拟 Redis 挂了。
	rdb := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", DialTimeout: 200 * time.Millisecond, MaxRetries: -1})
	defer rdb.Close()
	f := newFake()
	f.clicks["abc"] = 5
	c := New(f, rdb, "tutor:test:down:")
	ctx := context.Background()

	if err := c.IncrClicks(ctx, "abc"); err != nil {
		t.Fatalf("Redis 挂了时 IncrClicks 返回 %v，想要 nil：降级成底层的 IncrClicks（MySQL +1）", err)
	}
	if f.incrs != 1 {
		t.Fatalf("Redis 挂了时底层 IncrClicks 被调了 %d 次，想要 1 次（降级）", f.incrs)
	}
	n, err := c.FindClicks(ctx, "abc")
	if err != nil || n != 6 {
		t.Errorf("Redis 挂了时 FindClicks = (%d, %v)，想要 (6, nil)：只返回 MySQL 的数，别把 Redis 的错误交给上层", n, err)
	}
	boom := errors.New("db is down")
	f.incrErr = boom
	if err := c.IncrClicks(ctx, "abc"); !errors.Is(err, boom) {
		t.Errorf("Redis 挂了、降级到底层也出错时，IncrClicks 错误 = %v，想要把底层的错误交出去", err)
	}
}
