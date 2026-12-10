package repository

// AddClicks(ctx, code, n)：一次给某个短码的点击数加 n（后台把 Redis 里攒的点击数批量写回 MySQL 时用）。
// 连真实数据库：需要环境变量 GO_LEARNING_DSN，没设置时跳过。只动测试自己插入的随机短码，测完删掉。（测试由 AI 辅助编写）

import (
	"errors"
	"testing"
)

func TestAddClicks(t *testing.T) {
	r, _, code := newLink(t)
	if err := r.AddClicks(ctx5(t), code, 5); err != nil {
		t.Fatalf("AddClicks(5) 返回错误 %v", err)
	}
	if err := r.AddClicks(ctx5(t), code, 3); err != nil {
		t.Fatalf("AddClicks(3) 返回错误 %v", err)
	}
	n, err := r.FindClicks(ctx5(t), code)
	if err != nil || n != 8 {
		t.Errorf("先加 5 再加 3，FindClicks = (%d, %v)，想要 (8, nil)", n, err)
	}
}

func TestAddClicksNotFound(t *testing.T) {
	db := testDB(t)
	r := New(db)
	err := r.AddClicks(ctx5(t), randomCode(t), 4)
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("给不存在的短码 AddClicks，错误 = %v，想要 ErrNotFound", err)
	}
}

func TestAddClicksZero(t *testing.T) {
	r, _, code := newLink(t)
	if err := r.AddClicks(ctx5(t), code, 2); err != nil {
		t.Fatalf("AddClicks(2) 返回错误 %v", err)
	}
	if err := r.AddClicks(ctx5(t), code, 0); err != nil {
		t.Errorf("短码存在、n = 0 时 AddClicks 返回 %v，想要 nil。"+
			"提示：UPDATE 把值改成和原来一样时，MySQL 报告的\"改了几行\"是 0，会被误当成找不到；n <= 0 时什么都不用做", err)
	}
	n, err := r.FindClicks(ctx5(t), code)
	if err != nil || n != 2 {
		t.Errorf("加 2 再加 0，FindClicks = (%d, %v)，想要 (2, nil)", n, err)
	}
}
