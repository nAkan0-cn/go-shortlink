package repository

// 辅助测试（AI 编写，不要改）：第 1 步 repository 层，真实数据库。
// 需要环境变量 GO_LEARNING_DSN（只读取、不打印）；没设置会 SKIP，SKIP 不算通过。
// 运行（在仓库根目录）：go test -v -count=1 ./internal/repository

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"go/parser"
	"go/token"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	_ "github.com/go-sql-driver/mysql"
)

// ---------- 测试用的辅助函数 ----------

func testDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("GO_LEARNING_DSN")
	if dsn == "" {
		t.Skip("未设置 GO_LEARNING_DSN：跳过真实数据库测试（SKIP 不算通过）")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatalf("sql.Open 失败: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("连不上数据库: %v", err)
	}
	return db
}

// closedDB 返回一个已经关闭的 *sql.DB：用它做任何查询都会出错，而且不是 1062、也不是查不到。
func closedDB(t *testing.T) *sql.DB {
	t.Helper()
	db := testDB(t)
	db.Close()
	return db
}

func newRepo(t *testing.T) (*LinkRepo, *sql.DB) {
	t.Helper()
	db := testDB(t)
	r := NewLinkRepo(db)
	if r == nil {
		t.Fatal("NewLinkRepo 返回了 nil")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := r.CreateTable(ctx); err != nil {
		t.Fatalf("CreateTable 失败: %v", err)
	}
	return r, db
}

func randomCode(t *testing.T) string {
	t.Helper()
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return "t" + hex.EncodeToString(b)
}

func cleanupCode(t *testing.T, db *sql.DB, code string) {
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := db.ExecContext(ctx, "DELETE FROM links WHERE code = ?", code); err != nil {
			t.Logf("清理测试数据失败: %v", err)
		}
	})
}

func ctx5(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// ---------- 分层：这个包不能认识 HTTP ----------

func TestLayerImports(t *testing.T) {
	forbidden := []string{
		"net/http",
		"github.com/nAkan0-cn/go-shortlink/internal/service",
		"github.com/nAkan0-cn/go-shortlink/internal/handler",
	}
	checkImports(t, forbidden)
}

func checkImports(t *testing.T, forbidden []string) {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	files := 0
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		files++
		f, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("解析 %s 失败: %v", name, err)
		}
		for _, imp := range f.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			for _, bad := range forbidden {
				if path == bad {
					t.Errorf("%s import 了 %q：这一层不该认识它（见 README 的分层表）", name, path)
				}
			}
		}
	}
	if files == 0 {
		t.Error("这个目录里还没有非测试的 .go 文件")
	}
}

// ---------- CreateTable ----------

func TestCreateTable(t *testing.T) {
	r, db := newRepo(t)
	ctx := ctx5(t)
	if err := r.CreateTable(ctx); err != nil {
		t.Fatalf("第二次调用 CreateTable 失败: %v（要用 CREATE TABLE IF NOT EXISTS）", err)
	}

	rows, err := db.QueryContext(ctx, `SELECT COLUMN_NAME FROM information_schema.COLUMNS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'links'`)
	if err != nil {
		t.Fatalf("查表结构失败: %v", err)
	}
	cols := map[string]bool{}
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			t.Fatal(err)
		}
		cols[strings.ToLower(c)] = true
	}
	rows.Close()
	if len(cols) == 0 {
		t.Fatal("数据库里没有 links 表（表名要叫 links）")
	}
	for _, c := range []string{"id", "code", "url", "created_at"} {
		if !cols[c] {
			t.Errorf("links 缺少列 %s", c)
		}
	}

	var unique int
	err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.STATISTICS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'links'
		AND COLUMN_NAME = 'code' AND NON_UNIQUE = 0`).Scan(&unique)
	if err != nil {
		t.Fatalf("查索引失败: %v", err)
	}
	if unique == 0 {
		t.Error("code 列上没有唯一索引（要写 UNIQUE）：没有它，重复短码不会报 1062")
	}
}

// ---------- Insert / FindURL ----------

func TestInsertAndFindURL(t *testing.T) {
	r, db := newRepo(t)
	ctx := ctx5(t)
	code := randomCode(t)
	cleanupCode(t, db, code)

	t.Run("插入成功返回自增 id", func(t *testing.T) {
		id, err := r.Insert(ctx, code, "https://example.com/repo")
		if err != nil || id <= 0 {
			t.Fatalf("Insert = (%d, %v)，想要 (>0, nil)", id, err)
		}
	})
	t.Run("查得到", func(t *testing.T) {
		url, err := r.FindURL(ctx, code)
		if err != nil || url != "https://example.com/repo" {
			t.Errorf("FindURL = (%q, %v)，想要 (\"https://example.com/repo\", nil)", url, err)
		}
	})
	t.Run("重复短码 → ErrDuplicate", func(t *testing.T) {
		_, err := r.Insert(ctx, code, "https://example.com/other")
		if !errors.Is(err, ErrDuplicate) {
			t.Errorf("err = %v，想要能被 errors.Is(err, ErrDuplicate) 认出来", err)
		}
		if errors.Is(err, ErrNotFound) {
			t.Error("重复短码的错误不该是 ErrNotFound")
		}
	})
	t.Run("查不到 → ErrNotFound", func(t *testing.T) {
		url, err := r.FindURL(ctx, randomCode(t))
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("err = %v，想要能被 errors.Is(err, ErrNotFound) 认出来", err)
		}
		if url != "" {
			t.Errorf("查不到时 url = %q，想要空字符串", url)
		}
	})
	t.Run("两个哨兵错误不是同一个", func(t *testing.T) {
		if errors.Is(ErrDuplicate, ErrNotFound) || errors.Is(ErrNotFound, ErrDuplicate) {
			t.Error("ErrDuplicate 和 ErrNotFound 要是两个不同的 errors.New")
		}
	})
}

// ---------- 其他错误：不能被翻译成哨兵 ----------

func TestOtherErrors(t *testing.T) {
	r := NewLinkRepo(closedDB(t))
	ctx := ctx5(t)

	if err := r.CreateTable(ctx); err == nil {
		t.Error("数据库已关闭，CreateTable 却没返回错误")
	}
	_, err := r.Insert(ctx, "zzz", "https://example.com")
	if err == nil || errors.Is(err, ErrDuplicate) {
		t.Errorf("Insert err = %v，想要原样返回数据库错误（不是 ErrDuplicate）", err)
	}
	url, err := r.FindURL(ctx, "zzz")
	if err == nil || errors.Is(err, ErrNotFound) {
		t.Errorf("FindURL err = %v，想要原样返回数据库错误（不是 ErrNotFound）", err)
	}
	if url != "" {
		t.Errorf("出错时 url = %q，想要空字符串", url)
	}
}

// ---------- ctx 要一路传下去 ----------

func TestUsesContext(t *testing.T) {
	r, db := newRepo(t)
	code := randomCode(t)
	cleanupCode(t, db, code)

	canceled, cancel := context.WithCancel(context.Background())
	cancel() // 一个已经取消的 ctx：用了它的查询会立刻返回 context canceled

	if _, err := r.Insert(canceled, code, "https://example.com/ctx"); !errors.Is(err, context.Canceled) {
		t.Errorf("Insert(已取消的 ctx) err = %v，想要 context.Canceled（要用 ExecContext 并把 ctx 传进去）", err)
	}
	if _, err := r.FindURL(canceled, code); !errors.Is(err, context.Canceled) {
		t.Errorf("FindURL(已取消的 ctx) err = %v，想要 context.Canceled（要用 QueryRowContext 并把 ctx 传进去）", err)
	}
}
