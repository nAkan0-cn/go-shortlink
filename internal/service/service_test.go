package service

// 辅助测试（AI 编写，不要改）：service 层，真实数据库（经过 repository）。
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

	"github.com/nAkan0-cn/go-shortlink/internal/repository"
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

// noBlankRows 在测试结束时检查：空字段的请求没有在表里留下行（有就报错并清理）。
func noBlankRows(t *testing.T, db *sql.DB) {
	t.Helper()
	count := func() int {
		var n int
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM links WHERE TRIM(code) = ''").Scan(&n); err != nil {
			t.Fatalf("查询 links 失败: %v", err)
		}
		return n
	}
	before := count()
	t.Cleanup(func() {
		if n := count(); n > before {
			t.Errorf("空 code 的请求在表里留下了 %d 行：检查要在写数据库之前", n-before)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if before == 0 {
			db.ExecContext(ctx, "DELETE FROM links WHERE TRIM(code) = ''")
		}
	})
}

func TestLayerImports(t *testing.T) {
	forbidden := []string{"net/http", "database/sql", "github.com/go-sql-driver/mysql", "github.com/nAkan0-cn/go-shortlink/internal/handler"}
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
					t.Errorf("%s import 了 %q，service 不该认识它（见 README 的表）", name, path)
				}
			}
		}
	}
	if files == 0 {
		t.Error("这个目录里还没有非测试的 .go 文件")
	}
}

func TestErrorsAreDistinct(t *testing.T) {
	all := []error{ErrEmptyField, ErrCodeExists, ErrNotFound}
	for i, e := range all {
		if e == nil {
			t.Fatalf("第 %d 个哨兵错误是 nil", i+1)
		}
		for j, o := range all {
			if i != j && errors.Is(e, o) {
				t.Errorf("第 %d 个和第 %d 个哨兵错误要是不同的错误", i+1, j+1)
			}
		}
	}
	for _, e := range all {
		if errors.Is(e, repository.ErrDuplicate) || errors.Is(e, repository.ErrNotFound) {
			t.Error("service 的错误要自己声明，不能直接用 repository 的错误当自己的")
		}
	}
}

func TestCreateEmptyField(t *testing.T) {
	db := testDB(t)
	s := New(repository.New(db))
	if s == nil {
		t.Fatal("New 返回了 nil")
	}
	noBlankRows(t, db)
	code := randomCode(t)
	cleanupCode(t, db, code)
	for _, c := range []struct{ code, url string }{
		{"", "https://a.example"},
		{code, ""},
		{"   ", "https://a.example"},
		{code, " \t "},
		{"", ""},
	} {
		if _, err := s.Create(ctx5(t), c.code, c.url); !errors.Is(err, ErrEmptyField) {
			t.Errorf("Create(%q, %q) err = %v，想要 ErrEmptyField", c.code, c.url, err)
		}
	}
}

// 空字段不该碰数据库：数据库已经关闭，照样返回 ErrEmptyField。
func TestEmptyFieldBeforeDB(t *testing.T) {
	db := testDB(t)
	db.Close()
	s := New(repository.New(db))
	if _, err := s.Create(ctx5(t), "  ", "https://a.example"); !errors.Is(err, ErrEmptyField) {
		t.Errorf("数据库关闭时空 code：err = %v，想要 ErrEmptyField（检查要在查库之前）", err)
	}
}

func TestCreateAndResolve(t *testing.T) {
	db := testDB(t)
	s := New(repository.New(db))
	code := randomCode(t)
	cleanupCode(t, db, code)
	url := "https://example.com/" + code

	link, err := s.Create(ctx5(t), "  "+code+" ", " "+url+"  ")
	if err != nil {
		t.Fatalf("Create 失败: %v", err)
	}
	if link.ID <= 0 || link.Code != code || link.URL != url {
		t.Errorf("Create 返回 %+v，想要 Code=%q URL=%q（去掉首尾空格）且 ID > 0", link, code, url)
	}
	got, err := s.Resolve(ctx5(t), code)
	if err != nil || got != url {
		t.Fatalf("Resolve = (%q, %v)，想要 (%q, nil)", got, err, url)
	}
}

func TestCreateDuplicate(t *testing.T) {
	db := testDB(t)
	s := New(repository.New(db))
	code := randomCode(t)
	cleanupCode(t, db, code)
	if _, err := s.Create(ctx5(t), code, "https://a.example"); err != nil {
		t.Fatalf("第一次 Create 失败: %v", err)
	}
	_, err := s.Create(ctx5(t), code, "https://b.example")
	if !errors.Is(err, ErrCodeExists) {
		t.Fatalf("重复 err = %v，想要 ErrCodeExists", err)
	}
	if errors.Is(err, repository.ErrDuplicate) {
		t.Error("交给上层的错误里还带着 repository.ErrDuplicate：应该翻译成 service 自己的错误")
	}
}

func TestResolveNotFound(t *testing.T) {
	db := testDB(t)
	s := New(repository.New(db))
	_, err := s.Resolve(ctx5(t), randomCode(t))
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("查不到 err = %v，想要 service.ErrNotFound", err)
	}
	if errors.Is(err, repository.ErrNotFound) {
		t.Error("交给上层的错误里还带着 repository.ErrNotFound：应该翻译成 service 自己的错误")
	}
}

// 数据库坏了：要返回普通错误，不能翻译成上面三个。
func TestDBBroken(t *testing.T) {
	db := testDB(t)
	db.Close()
	s := New(repository.New(db))
	for _, f := range []struct {
		name string
		call func() error
	}{
		{"Create", func() error { _, err := s.Create(ctx5(t), randomCode(t), "https://x.example"); return err }},
		{"Resolve", func() error { _, err := s.Resolve(ctx5(t), randomCode(t)); return err }},
	} {
		err := f.call()
		if err == nil || errors.Is(err, ErrCodeExists) || errors.Is(err, ErrNotFound) || errors.Is(err, ErrEmptyField) {
			t.Errorf("数据库坏了时 %s 的错误 = %v，想要一个普通错误", f.name, err)
		}
	}
}

func TestCanceledContext(t *testing.T) {
	db := testDB(t)
	s := New(repository.New(db))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	code := randomCode(t)
	cleanupCode(t, db, code)
	if _, err := s.Create(ctx, code, "https://x.example"); err == nil {
		t.Error("ctx 已取消，Create 却成功了：ctx 要一路传下去")
	}
	if _, err := s.Resolve(ctx, code); err == nil {
		t.Error("ctx 已取消，Resolve 却没有报错：ctx 要一路传下去")
	}
}
