package cache

// 测试 CachedStore（cache-aside）：用一个会数调用次数的假存储代替 MySQL，Redis 用本机 127.0.0.1:6379 的第 15 号库。
// 每个测试的 key 都带 "tutor:test:<测试名>:" 前缀，测完只删自己的 key；本机 Redis 没开就跳过。（测试由 AI 辅助编写）

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/nAkan0-cn/go-shortlink/internal/repository"
)

// fakeStore：假的底层存储，记下 FindURL、Insert 各被调了几次。
type fakeStore struct {
	urls    map[string]string
	errs    map[string]error // 查这些 code 时返回指定的错误（模拟数据库出错）
	finds   int
	inserts int
	// 点击计数（mu 保护下面这几个字段：并发测试里多个 goroutine 可能同时调）
	mu         sync.Mutex
	clicks     map[string]int64
	incrErr    error // 不为 nil 时 IncrClicks 一律返回它
	incrs      int
	findClicks int
	added      map[string]int64 // AddClicks 每个短码一共被加了多少
	addCalls   int
	addErr     error // 不为 nil 时 AddClicks 一律返回它
}

func newFake() *fakeStore {
	return &fakeStore{urls: map[string]string{"abc": "https://go.dev"}, errs: map[string]error{}, clicks: map[string]int64{}, added: map[string]int64{}}
}

func (f *fakeStore) IncrClicks(ctx context.Context, code string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.incrs++
	if f.incrErr != nil {
		return f.incrErr
	}
	if _, ok := f.urls[code]; !ok {
		return repository.ErrNotFound
	}
	f.clicks[code]++
	return nil
}

func (f *fakeStore) FindClicks(ctx context.Context, code string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.findClicks++
	if _, ok := f.urls[code]; !ok {
		return 0, repository.ErrNotFound
	}
	return f.clicks[code], nil
}

func (f *fakeStore) AddClicks(ctx context.Context, code string, n int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.addCalls++
	if f.addErr != nil {
		return f.addErr
	}
	if _, ok := f.urls[code]; !ok {
		return repository.ErrNotFound
	}
	f.added[code] += n
	f.clicks[code] += n
	return nil
}

// addedOf：加锁读 added（RunFlusher 在另一个 goroutine 里写）。
func (f *fakeStore) addedOf(code string) int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.added[code]
}

func (f *fakeStore) Insert(ctx context.Context, code, url string) (int64, error) {
	f.inserts++
	f.urls[code] = url
	return 42, nil
}

func (f *fakeStore) FindURL(ctx context.Context, code string) (string, error) {
	f.finds++
	if err, ok := f.errs[code]; ok {
		return "", err
	}
	u, ok := f.urls[code]
	if !ok {
		return "", repository.ErrNotFound
	}
	return u, nil
}

// testRedis：连本机 Redis 第 15 号库；连不上就跳过这个测试。测完删掉本测试前缀下的所有 key。
func testRedis(t *testing.T) (*redis.Client, string) {
	t.Helper()
	rdb := redis.NewClient(&redis.Options{Addr: "127.0.0.1:6379", DB: 15, DialTimeout: 300 * time.Millisecond, MaxRetries: -1})
	ctx := context.Background()
	if err := rdb.Ping(ctx).Err(); err != nil {
		rdb.Close()
		t.Skip("本机 Redis（127.0.0.1:6379）连不上，跳过：", err)
	}
	prefix := "tutor:test:" + t.Name() + ":"
	clean := func() {
		iter := rdb.Scan(ctx, 0, prefix+"*", 100).Iterator()
		for iter.Next(ctx) {
			rdb.Del(ctx, iter.Val())
		}
	}
	clean()
	t.Cleanup(func() { clean(); rdb.Close() })
	return rdb, prefix
}

// ───────── 没命中查库并写回、命中不查库、Insert 交给底层 ─────────

func TestMissThenHit(t *testing.T) {
	rdb, prefix := testRedis(t)
	f := newFake()
	c := New(f, rdb, prefix)
	ctx := context.Background()

	url, err := c.FindURL(ctx, "abc")
	if err != nil || url != "https://go.dev" {
		t.Fatalf("第一次 FindURL(abc) = %q, %v；想要 \"https://go.dev\", nil", url, err)
	}
	if f.finds != 1 {
		t.Fatalf("第一次查（Redis 里还没有）应该查底层 1 次，实际 %d 次", f.finds)
	}
	got, err := rdb.Get(ctx, prefix+"abc").Result()
	if err != nil || got != "https://go.dev" {
		t.Fatalf("查完以后 Redis 里 %q 应该是 \"https://go.dev\"，实际 %q（err=%v）——没写回？key 要用 prefix+code", prefix+"abc", got, err)
	}

	url, err = c.FindURL(ctx, "abc")
	if err != nil || url != "https://go.dev" {
		t.Fatalf("第二次 FindURL(abc) = %q, %v；想要 \"https://go.dev\", nil", url, err)
	}
	if f.finds != 1 {
		t.Fatalf("第二次应该在 Redis 命中、不再查底层，但底层一共被查了 %d 次", f.finds)
	}
}

func TestInsertPassThrough(t *testing.T) {
	rdb, prefix := testRedis(t)
	f := newFake()
	c := New(f, rdb, prefix)

	id, err := c.Insert(context.Background(), "xyz", "https://example.com")
	if err != nil || id != 42 {
		t.Fatalf("Insert = %d, %v；想要底层返回的 42, nil", id, err)
	}
	if f.inserts != 1 || f.urls["xyz"] != "https://example.com" {
		t.Fatalf("Insert 应该原样交给底层存储（底层 Insert 调用 %d 次）", f.inserts)
	}
}

func TestTTL(t *testing.T) {
	rdb, prefix := testRedis(t)
	c := New(newFake(), rdb, prefix)
	ctx := context.Background()

	if _, err := c.FindURL(ctx, "abc"); err != nil {
		t.Fatalf("FindURL(abc) 出错：%v", err)
	}
	ttl, err := rdb.PTTL(ctx, prefix+"abc").Result()
	if err != nil {
		t.Fatalf("读过期时间出错：%v", err)
	}
	if ttl <= 0 {
		t.Fatalf("写回的 key 没有过期时间（PTTL=%v）——Set 的第 4 个参数要传过期时间", ttl)
	}
	if ttl > baseTTL+jitter {
		t.Fatalf("过期时间 %v 太长，应该不超过 baseTTL+jitter=%v", ttl, baseTTL+jitter)
	}
}

// ───────── 查不到的写空值（防穿透）；数据库别的错误不缓存 ─────────

func TestNotFoundCached(t *testing.T) {
	rdb, prefix := testRedis(t)
	f := newFake()
	c := New(f, rdb, prefix)
	ctx := context.Background()

	_, err := c.FindURL(ctx, "zzz")
	if !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("查不存在的 zzz 应该返回 repository.ErrNotFound（service 靠它回 404），实际 %v", err)
	}
	v, err := rdb.Get(ctx, prefix+"zzz").Result()
	if err != nil || v != "" {
		t.Fatalf("查不到时应该往 Redis 写一个空值 \"\"，实际 Get 得到 %q, %v", v, err)
	}
	ttl, _ := rdb.PTTL(ctx, prefix+"zzz").Result()
	if ttl <= 0 || ttl > nullTTL {
		t.Fatalf("空值的过期时间应该在 0～nullTTL(%v) 之间，实际 %v", nullTTL, ttl)
	}

	_, err = c.FindURL(ctx, "zzz")
	if !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("第二次查 zzz（命中空值）也应该返回 repository.ErrNotFound，实际 %v", err)
	}
	if f.finds != 1 {
		t.Fatalf("第二次应该命中空值、不再查底层，但底层一共被查了 %d 次", f.finds)
	}
}

func TestOtherErrorNotCached(t *testing.T) {
	rdb, prefix := testRedis(t)
	f := newFake()
	errBoom := errors.New("db boom")
	f.errs["boom"] = errBoom
	c := New(f, rdb, prefix)
	ctx := context.Background()

	_, err := c.FindURL(ctx, "boom")
	if !errors.Is(err, errBoom) {
		t.Fatalf("底层返回别的错误时要原样往上交，实际 %v", err)
	}
	if n, _ := rdb.Exists(ctx, prefix+"boom").Result(); n != 0 {
		t.Fatalf("数据库出错（不是查不到）时不能往 Redis 写东西，否则数据库恢复后还会一直 404")
	}
	c.FindURL(ctx, "boom")
	if f.finds != 2 {
		t.Fatalf("出错的结果没缓存，第二次应该再查底层，底层一共被查 %d 次（想要 2）", f.finds)
	}
}

// ───────── Redis 出故障时降级查库，请求照样成功 ─────────

func TestRedisDown(t *testing.T) {
	// 端口 1 上没有 Redis：模拟 Redis 挂了。
	rdb := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", DialTimeout: 200 * time.Millisecond, MaxRetries: -1})
	defer rdb.Close()
	f := newFake()
	c := New(f, rdb, "tutor:test:down:")
	ctx := context.Background()

	url, err := c.FindURL(ctx, "abc")
	if err != nil || url != "https://go.dev" {
		t.Fatalf("Redis 挂了时 FindURL(abc) = %q, %v；想要照样从底层查到 \"https://go.dev\", nil（缓存挂了不能让请求失败）", url, err)
	}
	if f.finds != 1 {
		t.Fatalf("Redis 挂了应该直接查底层 1 次，实际 %d 次", f.finds)
	}
	_, err = c.FindURL(ctx, "zzz")
	if !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("Redis 挂了时查不存在的 zzz 应该返回 repository.ErrNotFound，实际 %v（别把 Redis 的错误交给上层）", err)
	}
}

// ───────── 过期时间加随机值（防雪崩） ─────────

func TestTTLJitter(t *testing.T) {
	rdb, prefix := testRedis(t)
	f := newFake()
	codes := []string{"j1", "j2", "j3", "j4", "j5", "j6"}
	for _, code := range codes {
		f.urls[code] = "https://go.dev/" + code
	}
	c := New(f, rdb, prefix)
	ctx := context.Background()

	seen := map[time.Duration]bool{}
	for _, code := range codes {
		if _, err := c.FindURL(ctx, code); err != nil {
			t.Fatalf("FindURL(%s) 出错：%v", code, err)
		}
		ttl, _ := rdb.PTTL(ctx, prefix+code).Result()
		if ttl < baseTTL-5*time.Second || ttl > baseTTL+jitter {
			t.Fatalf("%s 的过期时间 %v 不在 baseTTL～baseTTL+jitter（%v～%v）之间", code, ttl, baseTTL, baseTTL+jitter)
		}
		seen[ttl.Round(100*time.Millisecond)] = true
	}
	if len(seen) < 2 {
		t.Fatalf("6 个 key 的过期时间全都一样（%v）——要在 baseTTL 上再加 0～jitter 的随机值，让它们分散过期", seen)
	}
}
