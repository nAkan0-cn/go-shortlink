package handler

// 辅助测试（AI 编写，不要改）：第 3 步 handler 层。真实数据库，三层全部接起来，通过 Routes() 返回的 ServeMux 发请求。
// 需要环境变量 GO_LEARNING_DSN（只读取、不打印）；没设置会 SKIP，SKIP 不算通过。
// 运行（在仓库根目录）：go test -v -count=1 ./internal/handler

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	_ "github.com/go-sql-driver/mysql"

	"github.com/nAkan0-cn/go-shortlink/internal/repository"
	"github.com/nAkan0-cn/go-shortlink/internal/service"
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

// newMux 把三层接起来：repository → service → handler，返回 Routes() 的结果。
func newMux(t *testing.T, db *sql.DB) *http.ServeMux {
	t.Helper()
	repo := repository.NewLinkRepo(db)
	h := New(service.NewLinkService(repo))
	if h == nil {
		t.Fatal("New 返回了 nil")
	}
	mux := h.Routes()
	if mux == nil {
		t.Fatal("Routes 返回了 nil")
	}
	return mux
}

func liveMux(t *testing.T) (*http.ServeMux, *sql.DB) {
	t.Helper()
	db := testDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := repository.NewLinkRepo(db).CreateTable(ctx); err != nil {
		t.Fatalf("CreateTable 失败: %v", err)
	}
	return newMux(t, db), db
}

// closedMux 底下是一个已经关闭的数据库：只要碰数据库就出错。
func closedMux(t *testing.T) *http.ServeMux {
	t.Helper()
	db := testDB(t)
	db.Close()
	return newMux(t, db)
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

func serve(mux *http.ServeMux, method, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
	return rec
}

// decode 检查 Content-Type 是 application/json，并把正文解析成 map。
func decode(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q，想要 application/json", ct)
	}
	var m map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("正文不是合法 JSON 对象: %q", rec.Body.String())
	}
	return m
}

// wantError 检查状态码，以及正文正好是 {"error": code}。
func wantError(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if rec.Code != status {
		t.Errorf("状态码 = %d，想要 %d；正文 %s", rec.Code, status, rec.Body.String())
		return
	}
	m := decode(t, rec)
	if m["error"] != code || len(m) != 1 {
		t.Errorf("正文 = %s，想要正好 {\"error\":%q}", strings.TrimSpace(rec.Body.String()), code)
	}
}

// ---------- 分层：handler 只认识 service ----------

func TestLayerImports(t *testing.T) {
	forbidden := []string{
		"database/sql",
		"github.com/go-sql-driver/mysql",
		"github.com/nAkan0-cn/go-shortlink/internal/repository",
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
					t.Errorf("%s import 了 %q：handler 层只该认识 service（见 README 的分层表）", name, path)
				}
			}
		}
	}
	if files == 0 {
		t.Error("这个目录里还没有非测试的 .go 文件")
	}
}

// ---------- 路由 ----------

func TestRoutes(t *testing.T) {
	mux, _ := liveMux(t)

	t.Run("GET /health → 200 {\"status\":\"ok\"}", func(t *testing.T) {
		rec := serve(mux, http.MethodGet, "/health", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("状态码 = %d，想要 200", rec.Code)
		}
		if m := decode(t, rec); m["status"] != "ok" || len(m) != 1 {
			t.Errorf("正文 = %s，想要正好 {\"status\":\"ok\"}", rec.Body.String())
		}
	})
	for _, c := range []struct{ method, path string }{
		{http.MethodPost, "/health"},
		{http.MethodGet, "/links"},
		{http.MethodPost, "/s/abc"},
		{http.MethodGet, "/shorten"},
	} {
		t.Run(c.method+" "+c.path+" → 405（交给 ServeMux）", func(t *testing.T) {
			if rec := serve(mux, c.method, c.path, ""); rec.Code != http.StatusMethodNotAllowed {
				t.Errorf("状态码 = %d，想要 405（检查登记的模式有没有写方法，比如 \"GET /health\"）", rec.Code)
			}
		})
	}
	t.Run("没登记的路径 → 404", func(t *testing.T) {
		if rec := serve(mux, http.MethodGet, "/nope", ""); rec.Code != http.StatusNotFound {
			t.Errorf("状态码 = %d，想要 404", rec.Code)
		}
	})
}

// ---------- POST /links 和 GET /s/{code} ----------

func TestCreateAndRedirect(t *testing.T) {
	mux, db := liveMux(t)
	code := randomCode(t)
	cleanupCode(t, db, code)

	t.Run("坏 JSON → 400 invalid_json", func(t *testing.T) {
		wantError(t, serve(mux, http.MethodPost, "/links", `{"code":`), http.StatusBadRequest, "invalid_json")
	})
	for _, body := range []string{`{"code":"","url":"https://a.com"}`, `{"code":"abc","url":"   "}`, `{}`} {
		t.Run("缺字段 "+body+" → 400 empty_field", func(t *testing.T) {
			wantError(t, serve(mux, http.MethodPost, "/links", body), http.StatusBadRequest, "empty_field")
		})
	}
	t.Run("创建成功 → 201 {code, id}", func(t *testing.T) {
		rec := serve(mux, http.MethodPost, "/links", fmt.Sprintf(`{"code":"  %s ","url":" https://example.com/go "}`, code))
		if rec.Code != http.StatusCreated {
			t.Fatalf("状态码 = %d，想要 201；正文 %s", rec.Code, rec.Body.String())
		}
		m := decode(t, rec)
		if m["code"] != code {
			t.Errorf("正文 code = %v，想要去掉首尾空格后的 %q（JSON 标签要写小写 \"code\"）", m["code"], code)
		}
		if id, ok := m["id"].(float64); !ok || id <= 0 {
			t.Errorf("正文 id = %v，想要大于 0 的数字（JSON 标签要写小写 \"id\"）", m["id"])
		}
		if len(m) != 2 {
			t.Errorf("正文 = %s，想要正好两个字段 code、id", rec.Body.String())
		}
	})
	t.Run("重复短码 → 409 code_exists", func(t *testing.T) {
		wantError(t, serve(mux, http.MethodPost, "/links", fmt.Sprintf(`{"code":"%s","url":"https://example.com/y"}`, code)), http.StatusConflict, "code_exists")
	})
	t.Run("找到 → 302 + Location", func(t *testing.T) {
		rec := serve(mux, http.MethodGet, "/s/"+code, "")
		if rec.Code != http.StatusFound {
			t.Fatalf("状态码 = %d，想要 302；正文 %s", rec.Code, rec.Body.String())
		}
		if loc := rec.Header().Get("Location"); loc != "https://example.com/go" {
			t.Errorf("Location = %q，想要去掉空格后的 https://example.com/go", loc)
		}
	})
	t.Run("查不到 → 404 not_found", func(t *testing.T) {
		wantError(t, serve(mux, http.MethodGet, "/s/"+randomCode(t), ""), http.StatusNotFound, "not_found")
	})
}

// ---------- POST /shorten ----------

func TestShorten(t *testing.T) {
	mux, db := liveMux(t)

	t.Run("成功 → 201，并且能跳转", func(t *testing.T) {
		rec := serve(mux, http.MethodPost, "/shorten", `{"url":"  https://example.com/short  "}`)
		if rec.Code != http.StatusCreated {
			t.Fatalf("状态码 = %d，想要 201；正文 %s", rec.Code, rec.Body.String())
		}
		m := decode(t, rec)
		code, _ := m["code"].(string)
		cleanupCode(t, db, code)
		if len(code) != 6 {
			t.Errorf("code = %q，想要 6 位", code)
		}
		if id, ok := m["id"].(float64); !ok || id <= 0 {
			t.Errorf("id = %v，想要大于 0 的数字", m["id"])
		}
		if code == "" {
			return
		}
		rec = serve(mux, http.MethodGet, "/s/"+code, "")
		if rec.Code != http.StatusFound || rec.Header().Get("Location") != "https://example.com/short" {
			t.Errorf("GET /s/%s = %d，Location %q；想要 302 和去掉空格的网址", code, rec.Code, rec.Header().Get("Location"))
		}
	})
	for _, body := range []string{`{"url":"   "}`, `{}`} {
		t.Run("url 为空 "+body+" → 400 empty_url", func(t *testing.T) {
			wantError(t, serve(mux, http.MethodPost, "/shorten", body), http.StatusBadRequest, "empty_url")
		})
	}
	t.Run("坏 JSON → 400 invalid_json", func(t *testing.T) {
		wantError(t, serve(mux, http.MethodPost, "/shorten", `{"url":`), http.StatusBadRequest, "invalid_json")
	})
}

// ---------- 其他错误 → 500，不把原文给客户端 ----------

func TestInternalErrors(t *testing.T) {
	mux := closedMux(t)
	cases := []struct{ method, path, body string }{
		{http.MethodPost, "/links", `{"code":"zzz","url":"https://a.com"}`},
		{http.MethodGet, "/s/zzz", ""},
		{http.MethodPost, "/shorten", `{"url":"https://a.com"}`},
	}
	for _, c := range cases {
		t.Run(c.method+" "+c.path+" → 500 internal_error", func(t *testing.T) {
			rec := serve(mux, c.method, c.path, c.body)
			wantError(t, rec, http.StatusInternalServerError, "internal_error")
			if strings.Contains(rec.Body.String(), "sql") || strings.Contains(rec.Body.String(), "closed") {
				t.Errorf("500 的正文不应把内部错误原文返回给客户端: %s", rec.Body.String())
			}
		})
	}
}
