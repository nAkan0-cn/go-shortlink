package repository

// 辅助测试（AI 编写，不要改）：repository 层，真实数据库。
// 需要环境变量 GO_LEARNING_DSN（只读取、不打印）；没设置会 SKIP，SKIP 不算通过。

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
		if _, err := db.ExecContext(ctx, "DELETE FROM links WHERE TRIM(code) = ?", code); err != nil {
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

func checkImports(t *testing.T, dir string, forbidden []string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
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
					t.Errorf("%s import 了 %q，这一层不该认识它（见 README 的表）", name, path)
				}
			}
		}
	}
	if files == 0 {
		t.Error("这个目录里还没有非测试的 .go 文件")
	}
}

func TestLayerImports(t *testing.T) {
	checkImports(t, ".", []string{"net/http", "github.com/nAkan0-cn/go-shortlink/internal/service", "github.com/nAkan0-cn/go-shortlink/internal/handler"})
}

func TestErrorsAreDistinct(t *testing.T) {
	if ErrDuplicate == nil || ErrNotFound == nil {
		t.Fatal("ErrDuplicate、ErrNotFound 不能是 nil")
	}
	if errors.Is(ErrDuplicate, ErrNotFound) || errors.Is(ErrNotFound, ErrDuplicate) {
		t.Error("ErrDuplicate 和 ErrNotFound 要是两个不同的错误")
	}
}

func TestInsertAndFind(t *testing.T) {
	db := testDB(t)
	r := New(db)
	if r == nil {
		t.Fatal("New 返回了 nil")
	}
	code := randomCode(t)
	cleanupCode(t, db, code)
	url := "https://example.com/" + code

	id, err := r.Insert(ctx5(t), code, url)
	if err != nil {
		t.Fatalf("Insert 失败: %v", err)
	}
	if id <= 0 {
		t.Errorf("Insert 返回的 id = %d，想要大于 0（LastInsertId）", id)
	}
	got, err := r.FindURL(ctx5(t), code)
	if err != nil || got != url {
		t.Fatalf("FindURL = (%q, %v)，想要 (%q, nil)", got, err, url)
	}
}

func TestInsertDuplicate(t *testing.T) {
	db := testDB(t)
	r := New(db)
	code := randomCode(t)
	cleanupCode(t, db, code)
	if _, err := r.Insert(ctx5(t), code, "https://a.example"); err != nil {
		t.Fatalf("第一次 Insert 失败: %v", err)
	}
	_, err := r.Insert(ctx5(t), code, "https://b.example")
	if !errors.Is(err, ErrDuplicate) {
		t.Fatalf("重复插入 err = %v，想要能被 errors.Is(err, ErrDuplicate) 认出来", err)
	}
	if errors.Is(err, ErrNotFound) {
		t.Error("重复插入的错误不该同时是 ErrNotFound")
	}
}

func TestFindNotFound(t *testing.T) {
	db := testDB(t)
	r := New(db)
	_, err := r.FindURL(ctx5(t), randomCode(t))
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("查不到 err = %v，想要能被 errors.Is(err, ErrNotFound) 认出来", err)
	}
	if errors.Is(err, sql.ErrNoRows) {
		t.Error("交给上层的错误里还带着 sql.ErrNoRows：应该翻译成自己的 ErrNotFound，不要把数据库的错误包进去")
	}
}

// 数据库已经关闭：两个方法都要返回错误，而且不能翻译成 ErrDuplicate / ErrNotFound。
func TestDBBroken(t *testing.T) {
	db := testDB(t)
	db.Close()
	r := New(db)
	if _, err := r.Insert(ctx5(t), randomCode(t), "https://x.example"); err == nil || errors.Is(err, ErrDuplicate) || errors.Is(err, ErrNotFound) {
		t.Errorf("数据库坏了时 Insert 的错误 = %v，想要一个普通错误（不能是 ErrDuplicate、ErrNotFound、nil）", err)
	}
	if _, err := r.FindURL(ctx5(t), randomCode(t)); err == nil || errors.Is(err, ErrNotFound) || errors.Is(err, ErrDuplicate) {
		t.Errorf("数据库坏了时 FindURL 的错误 = %v，想要一个普通错误（不能是 ErrDuplicate、ErrNotFound、nil）", err)
	}
}

// ctx 已经取消：要真的把 ctx 传给数据库，返回错误。
func TestCanceledContext(t *testing.T) {
	db := testDB(t)
	r := New(db)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	code := randomCode(t)
	cleanupCode(t, db, code)
	if _, err := r.Insert(ctx, code, "https://x.example"); err == nil {
		t.Error("ctx 已取消，Insert 却成功了：要用 ExecContext 把 ctx 传下去")
	}
	if _, err := r.FindURL(ctx, code); err == nil {
		t.Error("ctx 已取消，FindURL 却没有报错：要用 QueryRowContext 把 ctx 传下去")
	}
}
