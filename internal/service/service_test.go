package service

// 辅助测试（AI 编写，不要改）：第 2 步 service 层，真实数据库（经过 repository）。
// 需要环境变量 GO_LEARNING_DSN（只读取、不打印）；没设置会 SKIP，SKIP 不算通过。
// 测试文件也在 package service 里，所以能直接用小写的 gen、maxTry、repo、generateCode、codeChars。
// 运行（在仓库根目录）：go test -v -count=1 ./internal/service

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

// newService 连真实数据库，建表，返回一个用默认设置（NewLinkService）创建的 service。
func newService(t *testing.T) (*LinkService, *sql.DB) {
	t.Helper()
	db := testDB(t)
	repo := repository.NewLinkRepo(db)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := repo.CreateTable(ctx); err != nil {
		t.Fatalf("CreateTable 失败: %v", err)
	}
	s := NewLinkService(repo)
	if s == nil {
		t.Fatal("NewLinkService 返回了 nil")
	}
	return s, db
}

// closedService 底下是一个已经关闭的数据库：只要碰数据库就出错（不是 1062、也不是查不到）。
func closedService(t *testing.T) *LinkService {
	t.Helper()
	db := testDB(t)
	db.Close()
	s := NewLinkService(repository.NewLinkRepo(db))
	if s == nil {
		t.Fatal("NewLinkService 返回了 nil")
	}
	return s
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

func ctx10(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// fakeGen 按顺序返回给定的短码，记录被调用了几次；用完后一直返回最后一个。
func fakeGen(codes ...string) (func() (string, error), *int) {
	calls := 0
	return func() (string, error) {
		c := codes[min(calls, len(codes)-1)]
		calls++
		return c, nil
	}, &calls
}

var sentinels = []error{ErrEmptyField, ErrEmptyURL, ErrCodeExists, ErrNotFound, ErrNoFreeCode}

// isSentinel 报告 err 是不是本包的某个哨兵错误。
func isSentinel(err error) bool {
	for _, s := range sentinels {
		if errors.Is(err, s) {
			return true
		}
	}
	return false
}

// ---------- 分层：这个包不认识 HTTP，也不直接碰数据库 ----------

func TestLayerImports(t *testing.T) {
	forbidden := []string{
		"net/http",
		"database/sql",
		"github.com/go-sql-driver/mysql",
		"github.com/nAkan0-cn/go-shortlink/internal/handler",
	}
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
					t.Errorf("%s import 了 %q：service 层不该认识它（见 README 的分层表）", name, path)
				}
			}
		}
	}
	if files == 0 {
		t.Error("这个目录里还没有非测试的 .go 文件")
	}
}

// ---------- 哨兵错误各不相同 ----------

func TestSentinelsDistinct(t *testing.T) {
	for i, a := range sentinels {
		if a == nil {
			t.Fatalf("第 %d 个哨兵错误是 nil", i+1)
		}
		for j, b := range sentinels {
			if i != j && errors.Is(a, b) {
				t.Errorf("%q 和 %q 被认成同一个错误：每个都要单独 errors.New", a, b)
			}
		}
	}
}

// ---------- generateCode（不需要数据库） ----------

func TestGenerateCode(t *testing.T) {
	if len(codeChars) != 62 {
		t.Errorf("codeChars 有 %d 个字符，想要 62 个（a-z、A-Z、0-9）", len(codeChars))
	}
	seen := map[string]bool{}
	for i := 0; i < 1000; i++ {
		c, err := generateCode(6)
		if err != nil {
			t.Fatalf("generateCode 返回错误: %v", err)
		}
		if len(c) != 6 {
			t.Fatalf("长度 = %d（%q），想要 6", len(c), c)
		}
		for _, ch := range c {
			if !strings.ContainsRune(codeChars, ch) {
				t.Fatalf("%q 里有 codeChars 之外的字符 %q", c, ch)
			}
		}
		seen[c] = true
	}
	if len(seen) < 990 {
		t.Errorf("1000 个短码里只有 %d 个不同，不像随机生成的", len(seen))
	}
	if c, err := generateCode(10); err != nil || len(c) != 10 {
		t.Errorf("generateCode(10) = (%q, %v)，想要长度 10", c, err)
	}
}

// ---------- NewLinkService 的默认设置 ----------

func TestNewLinkServiceDefaults(t *testing.T) {
	s, _ := newService(t)
	if s.repo == nil {
		t.Error("s.repo 是 nil：NewLinkService 要把传进来的 repo 存进去")
	}
	if s.maxTry != 5 {
		t.Errorf("s.maxTry = %d，想要 5", s.maxTry)
	}
	if s.gen == nil {
		t.Fatal("s.gen 是 nil：NewLinkService 要设置一个生成 6 位随机码的函数")
	}
	c, err := s.gen()
	if err != nil || len(c) != 6 {
		t.Errorf("s.gen() = (%q, %v)，想要 6 位短码", c, err)
	}
}

// ---------- Create ----------

func TestCreate(t *testing.T) {
	s, db := newService(t)
	ctx := ctx10(t)
	code := randomCode(t)
	cleanupCode(t, db, code)

	t.Run("空字段 → ErrEmptyField，而且先判断、不碰数据库", func(t *testing.T) {
		cs := closedService(t) // 数据库已关闭：如果先碰数据库，拿到的会是数据库错误
		cases := [][2]string{{"", "https://a.com"}, {"abc", "   "}, {"  ", ""}}
		for _, c := range cases {
			_, err := cs.Create(ctx, c[0], c[1])
			if !errors.Is(err, ErrEmptyField) {
				t.Errorf("Create(%q, %q) err = %v，想要 ErrEmptyField", c[0], c[1], err)
			}
		}
	})
	t.Run("成功：去掉首尾空格", func(t *testing.T) {
		link, err := s.Create(ctx, "  "+code+" ", " https://example.com/svc ")
		if err != nil {
			t.Fatalf("Create 失败: %v", err)
		}
		if link.ID <= 0 || link.Code != code || link.URL != "https://example.com/svc" {
			t.Errorf("Create = %+v，想要 ID>0、Code=%q、URL=\"https://example.com/svc\"", link, code)
		}
		url, err := s.Resolve(ctx, code)
		if err != nil || url != "https://example.com/svc" {
			t.Errorf("Resolve 查到 (%q, %v)，想要数据库里存的是去掉空格的网址", url, err)
		}
	})
	t.Run("重复短码 → ErrCodeExists", func(t *testing.T) {
		_, err := s.Create(ctx, code, "https://example.com/again")
		if !errors.Is(err, ErrCodeExists) {
			t.Errorf("err = %v，想要能被 errors.Is(err, ErrCodeExists) 认出来", err)
		}
		if errors.Is(err, repository.ErrDuplicate) {
			t.Error("返回的错误还能被认成 repository.ErrDuplicate：要换成本包的 ErrCodeExists，不要用 %w 把下层的哨兵包进来")
		}
	})
	t.Run("其他数据库错误原样返回", func(t *testing.T) {
		_, err := closedService(t).Create(ctx, "zzz", "https://a.com")
		if err == nil || isSentinel(err) {
			t.Errorf("err = %v，想要原样返回数据库错误（不能变成哨兵错误）", err)
		}
	})
}

// ---------- Shorten ----------

func TestShorten(t *testing.T) {
	ctx := ctx10(t)
	base, db := newService(t)
	taken := randomCode(t)
	cleanupCode(t, db, taken)
	if _, err := base.Create(ctx, taken, "https://example.com/taken"); err != nil {
		t.Fatalf("准备数据失败: %v", err)
	}

	t.Run("url 为空 → ErrEmptyURL，而且先判断、不碰数据库", func(t *testing.T) {
		cs := closedService(t)
		gen, calls := fakeGen(randomCode(t))
		cs.gen = gen
		for _, u := range []string{"", "   "} {
			if _, err := cs.Shorten(ctx, u); !errors.Is(err, ErrEmptyURL) {
				t.Errorf("Shorten(%q) err = %v，想要 ErrEmptyURL", u, err)
			}
		}
		if *calls != 0 {
			t.Errorf("url 为空时 gen 被调用了 %d 次，想要 0 次", *calls)
		}
	})
	t.Run("第一次就成功", func(t *testing.T) {
		s, _ := newService(t)
		fresh := randomCode(t)
		cleanupCode(t, db, fresh)
		gen, calls := fakeGen(fresh)
		s.gen = gen
		link, err := s.Shorten(ctx, "  https://example.com/a  ")
		if err != nil || link.Code != fresh || link.ID <= 0 || link.URL != "https://example.com/a" {
			t.Fatalf("Shorten = (%+v, %v)，想要 Code=%q、ID>0、URL 去掉空格", link, err, fresh)
		}
		if *calls != 1 {
			t.Errorf("gen 调用了 %d 次，想要 1 次", *calls)
		}
		if url, err := s.Resolve(ctx, fresh); err != nil || url != "https://example.com/a" {
			t.Errorf("Resolve 查到 (%q, %v)，想要这条记录已经插入、网址去掉了空格", url, err)
		}
	})
	t.Run("第一个重复，换一个成功", func(t *testing.T) {
		s, _ := newService(t)
		fresh := randomCode(t)
		cleanupCode(t, db, fresh)
		gen, calls := fakeGen(taken, fresh)
		s.gen = gen
		link, err := s.Shorten(ctx, "https://example.com/b")
		if err != nil || link.Code != fresh || link.ID <= 0 {
			t.Fatalf("Shorten = (%+v, %v)，想要 Code=%q：遇到重复要换一个再试", link, err, fresh)
		}
		if *calls != 2 {
			t.Errorf("gen 调用了 %d 次，想要 2 次", *calls)
		}
	})
	t.Run("一直重复，试满 maxTry 次后 ErrNoFreeCode", func(t *testing.T) {
		s, _ := newService(t)
		gen, calls := fakeGen(taken)
		s.gen = gen
		s.maxTry = 3
		_, err := s.Shorten(ctx, "https://example.com/c")
		if !errors.Is(err, ErrNoFreeCode) {
			t.Fatalf("err = %v，想要能被 errors.Is(err, ErrNoFreeCode) 认出来", err)
		}
		if *calls != 3 {
			t.Errorf("gen 调用了 %d 次，想要正好 s.maxTry = 3 次（要用 s.maxTry，不要写死 5）", *calls)
		}
	})
	t.Run("gen 出错立刻返回", func(t *testing.T) {
		s, _ := newService(t)
		boom := errors.New("random source broken")
		calls := 0
		s.gen = func() (string, error) { calls++; return "", boom }
		_, err := s.Shorten(ctx, "https://example.com/d")
		if !errors.Is(err, boom) {
			t.Errorf("err = %v，想要把 gen 的错误返回出去", err)
		}
		if calls != 1 {
			t.Errorf("gen 调用了 %d 次，想要 1 次（出错不该重试）", calls)
		}
	})
	t.Run("其他数据库错误不重试", func(t *testing.T) {
		cs := closedService(t)
		gen, calls := fakeGen(randomCode(t))
		cs.gen = gen
		_, err := cs.Shorten(ctx, "https://example.com/e")
		if err == nil || isSentinel(err) {
			t.Errorf("err = %v，想要原样返回数据库错误（不能变成哨兵错误，也不是 ErrNoFreeCode）", err)
		}
		if *calls != 1 {
			t.Errorf("gen 调用了 %d 次，想要 1 次（只有重复短码才重试）", *calls)
		}
	})
}

// ---------- Resolve ----------

func TestResolve(t *testing.T) {
	s, db := newService(t)
	ctx := ctx10(t)
	code := randomCode(t)
	cleanupCode(t, db, code)
	if _, err := s.Create(ctx, code, "https://example.com/resolve"); err != nil {
		t.Fatalf("准备数据失败: %v", err)
	}

	t.Run("查得到", func(t *testing.T) {
		url, err := s.Resolve(ctx, code)
		if err != nil || url != "https://example.com/resolve" {
			t.Errorf("Resolve = (%q, %v)，想要 (\"https://example.com/resolve\", nil)", url, err)
		}
	})
	t.Run("查不到 → ErrNotFound", func(t *testing.T) {
		url, err := s.Resolve(ctx, randomCode(t))
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("err = %v，想要 service.ErrNotFound（要把 repository.ErrNotFound 翻译过来）", err)
		}
		if errors.Is(err, repository.ErrNotFound) {
			t.Error("返回的错误还能被认成 repository.ErrNotFound：要换成本包的 ErrNotFound，不要用 %w 把下层的哨兵包进来")
		}
		if url != "" {
			t.Errorf("查不到时 url = %q，想要空字符串", url)
		}
	})
	t.Run("其他数据库错误原样返回", func(t *testing.T) {
		_, err := closedService(t).Resolve(ctx, code)
		if err == nil || isSentinel(err) {
			t.Errorf("err = %v，想要原样返回数据库错误（不能变成哨兵错误）", err)
		}
	})
}
