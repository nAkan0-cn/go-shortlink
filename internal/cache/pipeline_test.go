package cache

// 点击计数合并发送：INCR 和 SADD 要放进一个 Pipeline，一次发给 Redis，不再来回两趟。
// 用本机 Redis 第 15 号库，连不上就跳过。（测试由 AI 辅助编写）

import (
	"context"
	"net"
	"sync/atomic"
	"testing"

	"github.com/redis/go-redis/v9"
)

// tripCounter 数一共发了几趟：单独的一条命令算一趟，一个 Pipeline 不管装几条都算一趟。
type tripCounter struct{ single, pipe, inPipe atomic.Int64 }

func (c *tripCounter) DialHook(next redis.DialHook) redis.DialHook {
	return func(ctx context.Context, network, addr string) (net.Conn, error) { return next(ctx, network, addr) }
}

func (c *tripCounter) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		c.single.Add(1)
		return next(ctx, cmd)
	}
}

func (c *tripCounter) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return func(ctx context.Context, cmds []redis.Cmder) error {
		c.pipe.Add(1)
		c.inPipe.Add(int64(len(cmds)))
		return next(ctx, cmds)
	}
}

func TestIncrClicksOneTrip(t *testing.T) {
	rdb, prefix := testRedis(t)
	c := New(newFake(), rdb, prefix)
	ctx := context.Background()

	// 先调一次，把建连接时自动发的命令排除在外。
	if err := c.IncrClicks(ctx, "abc"); err != nil {
		t.Fatal(err)
	}
	cnt := &tripCounter{}
	rdb.AddHook(cnt)
	if err := c.IncrClicks(ctx, "abc"); err != nil {
		t.Fatalf("IncrClicks 返回错误 %v", err)
	}
	if s, p := cnt.single.Load(), cnt.pipe.Load(); s != 0 || p != 1 {
		t.Errorf("点击一次：单独发了 %d 条命令，用 Pipeline 发了 %d 趟；想要单独发 0 条、Pipeline 1 趟", s, p)
	}
	if n := cnt.inPipe.Load(); n != 2 {
		t.Errorf("Pipeline 里有 %d 条命令，想要 2 条（INCR 和 SADD）", n)
	}
	if got, err := rdb.Get(ctx, prefix+"clicks:abc").Int64(); err != nil || got != 2 {
		t.Errorf("点了 2 次，Redis 里的计数 = %d（err=%v），想要 2", got, err)
	}
	if ok, err := rdb.SIsMember(ctx, prefix+"clicks:dirty", "abc").Result(); err != nil || !ok {
		t.Errorf("clicks:dirty 集合里没有 abc（err=%v）", err)
	}
}
