package cache

// RunFlusher：定时调 FlushClicks，ctx 取消后返回。
// 用本机 Redis 第 15 号库，key 带 "tutor:test:<测试名>:" 前缀，测完删掉；Redis 没开就跳过。（测试由 AI 辅助编写）

import (
	"context"
	"testing"
	"time"
)

// ───────── RunFlusher ─────────

func TestRunFlusher(t *testing.T) {
	rdb, prefix := testRedis(t)
	f := newFake()
	c := New(f, rdb, prefix)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		c.RunFlusher(ctx, 50*time.Millisecond)
		close(done)
	}()

	for i := 0; i < 3; i++ {
		c.IncrClicks(context.Background(), "abc")
	}
	deadline := time.Now().Add(2 * time.Second)
	for f.addedOf("abc") != 3 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if got := f.addedOf("abc"); got != 3 {
		t.Errorf("RunFlusher 每 50ms 写回一次，等了 2 秒底层只收到 %d，想要 3（用 time.NewTicker，每次 tick 调 FlushClicks）", got)
	}

	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("ctx 取消后 1 秒 RunFlusher 还没返回：select 里要有 case <-ctx.Done(): return")
	}
}
