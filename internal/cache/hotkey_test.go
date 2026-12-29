package cache

// 测试缓存击穿保护：热门短码刚过期时，很多请求同时来，只应该有一个去查数据库。
// 用一个很慢、会数次数的假数据库；Redis 用本机第 15 号库。（测试由 AI 辅助编写）
// 运行：go test -count=1 -timeout 60s -run HotKey ./internal/cache/

import (
	"context"
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/nAkan0-cn/go-shortlink/internal/repository"
)

// slowStore：查一次要等 delay，并记下一共被查了几次。
type slowStore struct {
	*fakeStore
	delay   time.Duration
	err     error // 不为 nil 时一律返回它（模拟数据库出错）
	queries atomic.Int64
}

func (s *slowStore) FindURL(ctx context.Context, code string) (string, error) {
	s.queries.Add(1)
	time.Sleep(s.delay)
	if s.err != nil {
		return "", s.err
	}
	if code == "none" {
		return "", repository.ErrNotFound
	}
	return "https://example.com/" + code, nil
}

// together：n 个 goroutine 一起开始，全部结束才返回，返回总共用了多久。
func together(n int, f func(i int)) time.Duration {
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			f(i)
		}()
	}
	begin := time.Now()
	close(start)
	wg.Wait()
	return time.Since(begin)
}

func TestHotKeyOneQuery(t *testing.T) {
	rdb, prefix := testRedis(t)
	s := &slowStore{fakeStore: newFake(), delay: 20 * time.Millisecond}
	c := New(s, rdb, prefix)

	var bad atomic.Int64
	d := together(500, func(int) {
		if u, err := c.FindURL(context.Background(), "hot"); err != nil || u != "https://example.com/hot" {
			bad.Add(1)
		}
	})
	t.Logf("500 个请求同时查同一个短码：数据库被查了 %d 次，一共用了 %v", s.queries.Load(), d.Round(time.Millisecond))
	if n := bad.Load(); n != 0 {
		t.Errorf("有 %d 个请求没拿到正确的长链接", n)
	}
	if n := s.queries.Load(); n != 1 {
		t.Errorf("数据库被查了 %d 次，应该只有 1 次", n)
	}
}

func TestHotKeyNotExist(t *testing.T) {
	rdb, prefix := testRedis(t)
	s := &slowStore{fakeStore: newFake(), delay: 20 * time.Millisecond}
	c := New(s, rdb, prefix)

	var bad atomic.Int64
	together(200, func(int) {
		if _, err := c.FindURL(context.Background(), "none"); !errors.Is(err, repository.ErrNotFound) {
			bad.Add(1)
		}
	})
	if n := bad.Load(); n != 0 {
		t.Errorf("短码不存在，有 %d 个请求返回的不是 ErrNotFound", n)
	}
	if n := s.queries.Load(); n != 1 {
		t.Errorf("200 个请求同时查一个不存在的短码：数据库被查了 %d 次，应该只有 1 次", n)
	}
}

func TestHotKeyDifferentCodes(t *testing.T) {
	rdb, prefix := testRedis(t)
	s := &slowStore{fakeStore: newFake(), delay: 200 * time.Millisecond}
	c := New(s, rdb, prefix)

	codes := []string{"aB3xYz", "Qw9rTy", "zXc8Vb", "m4NkLp", "7hGfDs", "PoIu2t", "k5JhGg", "VbN6mQ"}
	d := together(len(codes), func(i int) {
		if u, err := c.FindURL(context.Background(), codes[i]); err != nil || u != "https://example.com/"+codes[i] {
			t.Errorf("FindURL(%q) = %q, %v", codes[i], u, err)
		}
	})
	if d > 900*time.Millisecond {
		t.Errorf("8 个不同的短码，每个查 200ms，一共用了 %v：不同的短码之间不该互相排队", d.Round(time.Millisecond))
	}
}

func TestHotKeyStoreErrorThenOK(t *testing.T) {
	rdb, prefix := testRedis(t)
	boom := errors.New("数据库坏了")
	s := &slowStore{fakeStore: newFake(), err: boom}
	c := New(s, rdb, prefix)

	for i := 1; i <= 2; i++ {
		done := make(chan error, 1)
		go func() {
			_, err := c.FindURL(context.Background(), "hot")
			done <- err
		}()
		select {
		case err := <-done:
			if !errors.Is(err, boom) {
				t.Fatalf("数据库出错时，第 %d 次查返回 %v，应该把数据库的错误交出去", i, err)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("数据库出错以后，第 %d 次查 2 秒都没返回", i)
		}
	}

	s.err = nil
	if u, err := c.FindURL(context.Background(), "hot"); err != nil || u != "https://example.com/hot" {
		t.Errorf("数据库恢复以后 = %q, %v，应该能查到", u, err)
	}
}

func TestHotKeyRedisBroken(t *testing.T) {
	rdb := redis.NewClient(&redis.Options{Addr: "127.0.0.1:6379"})
	rdb.Close() // 关掉以后，每条命令都马上报错，用来模拟 Redis 坏了
	s := &slowStore{fakeStore: newFake(), delay: 100 * time.Millisecond}
	c := New(s, rdb, "tutor:test:broken:")

	d := together(50, func(int) {
		if u, err := c.FindURL(context.Background(), "hot"); err != nil || u != "https://example.com/hot" {
			t.Errorf("Redis 坏了应该直接查数据库，得到 %q, %v", u, err)
		}
	})
	if d > 2*time.Second {
		t.Errorf("Redis 坏了，50 个请求一共用了 %v：这时缓存写不进去，排队只会更慢，应该各查各的", d.Round(time.Millisecond))
	}
}

// slowRedis：让每条 Redis 命令都多等一会儿，模拟 Redis 在另一台机器上。
type slowRedis struct{ delay time.Duration }

func (s slowRedis) DialHook(next redis.DialHook) redis.DialHook {
	return func(ctx context.Context, network, addr string) (net.Conn, error) { return next(ctx, network, addr) }
}

func (s slowRedis) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		time.Sleep(s.delay)
		return next(ctx, cmd)
	}
}

func (s slowRedis) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return next
}

func TestHotKeyHitNoQueue(t *testing.T) {
	rdb, prefix := testRedis(t)
	s := &slowStore{fakeStore: newFake()}
	c := New(s, rdb, prefix)
	if _, err := c.FindURL(context.Background(), "hot"); err != nil { // 先查一次，让缓存里有它
		t.Fatal(err)
	}

	rdb.AddHook(slowRedis{delay: 20 * time.Millisecond})
	d := together(50, func(int) {
		if u, err := c.FindURL(context.Background(), "hot"); err != nil || u != "https://example.com/hot" {
			t.Errorf("FindURL(hot) = %q, %v", u, err)
		}
	})
	t.Logf("缓存里已经有了，50 个请求同时来读，查一次 Redis 要 20ms：一共用了 %v", d.Round(time.Millisecond))
	if d > 300*time.Millisecond {
		t.Errorf("一共用了 %v，太久了：缓存命中的请求不该排队", d.Round(time.Millisecond))
	}
}
