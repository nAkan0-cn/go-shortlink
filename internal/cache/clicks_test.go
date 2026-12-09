package cache

// 点击计数：CachedStore 的 IncrClicks、FindClicks 直接交给底层，计数不进缓存。
// 用本机 Redis 第 15 号库检查"没有往 Redis 写东西"；Redis 没开就跳过。（测试由 AI 辅助编写）

import (
	"context"
	"errors"
	"testing"

	"github.com/nAkan0-cn/go-shortlink/internal/repository"
)

func TestClicksPassThrough(t *testing.T) {
	rdb, prefix := testRedis(t)
	f := newFake()
	c := New(f, rdb, prefix)
	ctx := context.Background()

	for i := 0; i < 2; i++ {
		if err := c.IncrClicks(ctx, "abc"); err != nil {
			t.Fatalf("第 %d 次 IncrClicks 返回错误 %v", i+1, err)
		}
	}
	if f.incrs != 2 {
		t.Errorf("IncrClicks 2 次，底层收到 %d 次，想要 2 次（直接交给 c.next）", f.incrs)
	}
	for i := 0; i < 2; i++ {
		n, err := c.FindClicks(ctx, "abc")
		if err != nil || n != 2 {
			t.Fatalf("第 %d 次 FindClicks = (%d, %v)，想要 (2, nil)", i+1, n, err)
		}
	}
	if f.findClicks != 2 {
		t.Errorf("FindClicks 2 次，底层收到 %d 次，想要 2 次（点击数一直在变，不能缓存）", f.findClicks)
	}
	keys, err := rdb.Keys(ctx, prefix+"*").Result()
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 0 {
		t.Errorf("计数操作往 Redis 写了 %v，想要什么都不写（计数不进缓存）", keys)
	}
}

func TestClicksErrorsPassThrough(t *testing.T) {
	rdb, prefix := testRedis(t)
	f := newFake()
	c := New(f, rdb, prefix)
	ctx := context.Background()

	if _, err := c.FindClicks(ctx, "nope"); !errors.Is(err, repository.ErrNotFound) {
		t.Errorf("底层说找不到时 FindClicks 错误 = %v，想要原样交出 ErrNotFound", err)
	}
	boom := errors.New("db is down")
	f.incrErr = boom
	if err := c.IncrClicks(ctx, "abc"); !errors.Is(err, boom) {
		t.Errorf("底层 IncrClicks 出错时错误 = %v，想要原样交出", err)
	}
}
