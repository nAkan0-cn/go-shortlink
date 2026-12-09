package repository

// 点击计数：clicks 列、IncrClicks、FindClicks。连真实数据库：需要环境变量 GO_LEARNING_DSN，没设置时跳过。
// 只动测试自己插入的随机短码（t 开头），测完删掉。（测试由 AI 辅助编写）

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync"
	"testing"
)

// ───────── links 表要有 clicks 列（BIGINT、NOT NULL、默认 0），CreateTable 能重复执行 ─────────

func TestCreateTableAddsClicks(t *testing.T) {
	db := testDB(t)
	r := New(db)
	for i := 1; i <= 2; i++ {
		if err := r.CreateTable(ctx5(t)); err != nil {
			t.Fatalf("第 %d 次调用 CreateTable 返回错误 %v（表和 clicks 列都已经有了的时候，要什么都不做、不报错）", i, err)
		}
	}
	var dataType, nullable string
	var def sql.NullString
	err := db.QueryRowContext(ctx5(t),
		"SELECT DATA_TYPE, IS_NULLABLE, COLUMN_DEFAULT FROM information_schema.COLUMNS "+
			"WHERE table_schema = DATABASE() AND table_name = 'links' AND column_name = 'clicks'").Scan(&dataType, &nullable, &def)
	if errors.Is(err, sql.ErrNoRows) {
		t.Fatal("links 表里没有 clicks 列：表早就建好了，CREATE TABLE IF NOT EXISTS 不会再改它，要另外用 ALTER TABLE 加列")
	}
	if err != nil {
		t.Fatalf("查列信息失败: %v", err)
	}
	if !strings.EqualFold(dataType, "bigint") {
		t.Errorf("clicks 的类型是 %s，想要 BIGINT", dataType)
	}
	if nullable != "NO" {
		t.Error("clicks 允许 NULL，想要 NOT NULL")
	}
	if !def.Valid || def.String != "0" {
		t.Errorf("clicks 的默认值是 %q（有没有：%v），想要 DEFAULT 0", def.String, def.Valid)
	}
}

func TestNewRowStartsAtZero(t *testing.T) {
	db := testDB(t)
	r := New(db)
	if err := r.CreateTable(ctx5(t)); err != nil {
		t.Fatalf("CreateTable 返回错误 %v", err)
	}
	code := randomCode(t)
	cleanupCode(t, db, code)
	if _, err := r.Insert(ctx5(t), code, "https://a.example"); err != nil {
		t.Fatalf("Insert 失败: %v", err)
	}
	var n int64
	if err := db.QueryRowContext(ctx5(t), "SELECT clicks FROM links WHERE code = ?", code).Scan(&n); err != nil {
		t.Fatalf("读 clicks 失败: %v", err)
	}
	if n != 0 {
		t.Errorf("新插入的链接 clicks = %d，想要 0", n)
	}
}

// ───────── IncrClicks（+1，没有这个 code 返回 ErrNotFound）、FindClicks ─────────

// newLink：建表、插一条随机短码，测完删掉。
func newLink(t *testing.T) (*Repo, *sql.DB, string) {
	t.Helper()
	db := testDB(t)
	r := New(db)
	if err := r.CreateTable(ctx5(t)); err != nil {
		t.Fatalf("CreateTable 返回错误 %v（建表要先成功）", err)
	}
	code := randomCode(t)
	cleanupCode(t, db, code)
	if _, err := r.Insert(ctx5(t), code, "https://a.example"); err != nil {
		t.Fatalf("Insert 失败: %v", err)
	}
	return r, db, code
}

func TestIncrThenFind(t *testing.T) {
	r, _, code := newLink(t)
	n, err := r.FindClicks(ctx5(t), code)
	if err != nil || n != 0 {
		t.Fatalf("刚插入时 FindClicks = (%d, %v)，想要 (0, nil)", n, err)
	}
	for i := 0; i < 3; i++ {
		if err := r.IncrClicks(ctx5(t), code); err != nil {
			t.Fatalf("第 %d 次 IncrClicks 返回错误 %v", i+1, err)
		}
	}
	n, err = r.FindClicks(ctx5(t), code)
	if err != nil || n != 3 {
		t.Errorf("IncrClicks 3 次后 FindClicks = (%d, %v)，想要 (3, nil)", n, err)
	}
}

func TestIncrNotFound(t *testing.T) {
	db := testDB(t)
	r := New(db)
	err := r.IncrClicks(ctx5(t), randomCode(t))
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("给不存在的短码 IncrClicks，错误 = %v，想要 ErrNotFound（UPDATE 没匹配到行并不会报错，要看改了几行）", err)
	}
}

func TestFindClicksNotFound(t *testing.T) {
	db := testDB(t)
	r := New(db)
	_, err := r.FindClicks(ctx5(t), randomCode(t))
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("查不存在的短码 FindClicks，错误 = %v，想要 ErrNotFound", err)
	}
}

func TestIncrConcurrent(t *testing.T) {
	r, _, code := newLink(t)
	const n = 50
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := r.IncrClicks(ctx5(t), code); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("并发 IncrClicks 返回错误 %v", err)
	}
	got, err := r.FindClicks(ctx5(t), code)
	if err != nil || got != n {
		t.Errorf("%d 个请求同时 IncrClicks 后 FindClicks = (%d, %v)，想要 (%d, nil)（先读再写回会丢更新，要一条 SQL 完成 +1）", n, got, err, n)
	}
}

// 数据库出错时（这里用已经取消的 ctx 模拟）要把错误原样交出，不能 panic。
func TestIncrDBError(t *testing.T) {
	r, _, code := newLink(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := r.IncrClicks(ctx, code)
	if err == nil || errors.Is(err, ErrNotFound) {
		t.Errorf("ctx 已取消时 IncrClicks 错误 = %v，想要把数据库的错误原样交出（不是 nil，也不是 ErrNotFound）", err)
	}
}
