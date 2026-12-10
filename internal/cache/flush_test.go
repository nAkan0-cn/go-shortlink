package cache

// FlushClicks：把 Redis 里攒的点击写回 MySQL 一轮（RunFlusher 的测试在 runflusher_test.go）。
// 用本机 Redis 第 15 号库，key 带 "tutor:test:<测试名>:" 前缀，测完删掉；Redis 没开就跳过。（测试由 AI 辅助编写）

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

// clicksIn：Redis 里这个短码还攒着几次（key 不存在算 0）。
func clicksIn(t *testing.T, rdb *redis.Client, prefix, code string) int64 {
	t.Helper()
	n, err := rdb.Get(context.Background(), prefix+"clicks:"+code).Int64()
	if errors.Is(err, redis.Nil) {
		return 0
	}
	if err != nil {
		t.Fatalf("读 Redis 计数失败: %v", err)
	}
	return n
}

func dirtyHas(t *testing.T, rdb *redis.Client, prefix, code string) bool {
	t.Helper()
	ok, err := rdb.SIsMember(context.Background(), prefix+"clicks:dirty", code).Result()
	if err != nil {
		t.Fatalf("读 dirty 集合失败: %v", err)
	}
	return ok
}

// ───────── FlushClicks ─────────

func TestFlushMovesCounts(t *testing.T) {
	rdb, prefix := testRedis(t)
	f := newFake()
	f.urls["def"] = "https://example.com"
	c := New(f, rdb, prefix)
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		c.IncrClicks(ctx, "abc")
	}
	for i := 0; i < 2; i++ {
		c.IncrClicks(ctx, "def")
	}

	if err := c.FlushClicks(ctx); err != nil {
		t.Fatalf("FlushClicks 返回错误 %v", err)
	}
	if f.addedOf("abc") != 3 || f.addedOf("def") != 2 {
		t.Errorf("写回后底层 AddClicks 收到 abc=%d、def=%d，想要 abc=3、def=2", f.addedOf("abc"), f.addedOf("def"))
	}
	if n := clicksIn(t, rdb, prefix, "abc"); n != 0 {
		t.Errorf("写回后 Redis 里 abc 还攒着 %d，想要 0（取走的同时要清零：GETSET key 0）", n)
	}
	if dirtyHas(t, rdb, prefix, "abc") || dirtyHas(t, rdb, prefix, "def") {
		t.Error("写回后 dirty 集合里还有短码，想要被 SPOP 取走")
	}
	if n, err := c.FindClicks(ctx, "abc"); err != nil || n != 3 {
		t.Errorf("写回后 FindClicks(abc) = (%d, %v)，想要 (3, nil)：MySQL 3 + Redis 0", n, err)
	}
}

func TestFlushNoDoubleCount(t *testing.T) {
	rdb, prefix := testRedis(t)
	f := newFake()
	c := New(f, rdb, prefix)
	ctx := context.Background()

	c.IncrClicks(ctx, "abc")
	if err := c.FlushClicks(ctx); err != nil {
		t.Fatalf("第 1 次 FlushClicks 返回错误 %v", err)
	}
	if err := c.FlushClicks(ctx); err != nil {
		t.Fatalf("第 2 次 FlushClicks 返回错误 %v", err)
	}
	if got := f.addedOf("abc"); got != 1 {
		t.Fatalf("点了 1 次、连着写回 2 轮，底层一共加了 %d，想要 1（同一批点击不能写两次）", got)
	}
	c.IncrClicks(ctx, "abc")
	c.IncrClicks(ctx, "abc")
	if err := c.FlushClicks(ctx); err != nil {
		t.Fatalf("第 3 次 FlushClicks 返回错误 %v", err)
	}
	if got := f.addedOf("abc"); got != 3 {
		t.Errorf("一共点了 3 次，写回 3 轮后底层一共加了 %d，想要 3", got)
	}
}

func TestFlushNothing(t *testing.T) {
	rdb, prefix := testRedis(t)
	f := newFake()
	c := New(f, rdb, prefix)
	if err := c.FlushClicks(context.Background()); err != nil {
		t.Fatalf("没有攒着的点击时 FlushClicks 返回 %v，想要 nil", err)
	}
	if f.addCalls != 0 {
		t.Errorf("没有攒着的点击，底层 AddClicks 却被调了 %d 次，想要 0", f.addCalls)
	}
}

func TestFlushStoreErrorPutsBack(t *testing.T) {
	rdb, prefix := testRedis(t)
	f := newFake()
	c := New(f, rdb, prefix)
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		c.IncrClicks(ctx, "abc")
	}

	f.addErr = errors.New("db is down")
	c.FlushClicks(ctx) // 返回什么都行，关键是数不能丢
	if n := clicksIn(t, rdb, prefix, "abc"); n != 3 {
		t.Errorf("MySQL 写回失败后 Redis 里 abc = %d，想要 3：取走的数要用 INCRBY 加回去，不能丢", n)
	}
	if !dirtyHas(t, rdb, prefix, "abc") {
		t.Error("MySQL 写回失败后 dirty 集合里没有 abc：要 SADD 放回去，下一轮才会再试")
	}

	f.addErr = nil
	if err := c.FlushClicks(ctx); err != nil {
		t.Fatalf("MySQL 恢复后 FlushClicks 返回错误 %v", err)
	}
	if got := f.addedOf("abc"); got != 3 {
		t.Errorf("MySQL 恢复后再写回一轮，底层收到 %d，想要 3", got)
	}
}

func TestFlushCodeGone(t *testing.T) {
	rdb, prefix := testRedis(t)
	f := newFake()
	c := New(f, rdb, prefix)
	ctx := context.Background()
	// 模拟：攒着点击的短码在 MySQL 里已经没有了
	rdb.IncrBy(ctx, prefix+"clicks:gone", 4)
	rdb.SAdd(ctx, prefix+"clicks:dirty", "gone")

	if err := c.FlushClicks(ctx); err != nil {
		t.Fatalf("FlushClicks 返回错误 %v（某个短码找不到时记日志、跳过它，不算整轮失败）", err)
	}
	if dirtyHas(t, rdb, prefix, "gone") || clicksIn(t, rdb, prefix, "gone") != 0 {
		t.Error("MySQL 里已经没有这个短码（ErrNotFound），它的计数应该丢掉，不要放回去（放回去会每轮都失败一次）")
	}
}

func TestFlushMany(t *testing.T) {
	rdb, prefix := testRedis(t)
	f := newFake()
	c := New(f, rdb, prefix)
	ctx := context.Background()
	for i := 0; i < 150; i++ {
		code := fmt.Sprintf("m%d", i)
		f.urls[code] = "https://example.com"
		c.IncrClicks(ctx, code)
	}
	if err := c.FlushClicks(ctx); err != nil {
		t.Fatalf("FlushClicks 返回错误 %v", err)
	}
	for i := 0; i < 150; i++ {
		if got := f.addedOf(fmt.Sprintf("m%d", i)); got != 1 {
			t.Fatalf("150 个短码各点 1 次，写回一轮后 m%d 收到 %d，想要 1（SPOP 一次最多取 flushBatch = 1000 个）", i, got)
		}
	}
}

func TestFlushRedisDown(t *testing.T) {
	rdb := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", DialTimeout: 200 * time.Millisecond, MaxRetries: -1})
	defer rdb.Close()
	c := New(newFake(), rdb, "tutor:test:down:")
	if err := c.FlushClicks(context.Background()); err == nil {
		t.Error("Redis 挂了时 FlushClicks 返回 nil，想要把 SPOP 的错误返回（RunFlusher 会记日志）")
	}
}
