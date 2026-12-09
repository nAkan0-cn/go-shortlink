package handler

// handler 层测试：路由、请求解析、错误码映射、访问日志中间件。
// 不连数据库：用桩存储（stubStore）实现 service.LinkStore，按需要返回结果或错误。（测试由 AI 辅助编写）

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/nAkan0-cn/go-shortlink/internal/repository"
	"github.com/nAkan0-cn/go-shortlink/internal/service"
)

func init() {
	gin.SetMode(gin.TestMode) // 测试时不打印 Gin 的调试信息
}

// stubStore：桩存储，满足 service.LinkStore。
type stubStore struct {
	id      int64
	insErr  error
	url     string
	findErr error
	gotCode string // 记下 service 传进来的 code，用来检查路径参数取对了没有
	gotURL  string
	// 点击计数
	incrs      int    // IncrClicks 被调了几次
	incrCode   string // IncrClicks 收到的 code
	clicks     int64  // FindClicks 返回的点击数
	clicksErr  error  // FindClicks 返回的错误
	clicksCode string // FindClicks 收到的 code
}

func (s *stubStore) IncrClicks(ctx context.Context, code string) error {
	s.incrs++
	s.incrCode = code
	return nil
}

func (s *stubStore) FindClicks(ctx context.Context, code string) (int64, error) {
	s.clicksCode = code
	return s.clicks, s.clicksErr
}

func (s *stubStore) Insert(ctx context.Context, code, url string) (int64, error) {
	s.gotCode, s.gotURL = code, url
	return s.id, s.insErr
}

func (s *stubStore) FindURL(ctx context.Context, code string) (string, error) {
	s.gotCode = code
	return s.url, s.findErr
}

// newRouter：用桩存储把三层接起来，返回 Routes() 的结果。
// 这里用 http.Handler 接住，所以你改之前（还是 ServeMux）也能编译，只是测试不过。
func newRouter(t *testing.T, st *stubStore) http.Handler {
	t.Helper()
	h := New(service.New(st))
	if h == nil {
		t.Fatal("New 返回了 nil")
	}
	var r http.Handler = h.Routes()
	if r == nil {
		t.Fatal("Routes 返回了 nil")
	}
	return r
}

func serve(r http.Handler, method, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
	return rec
}

func decode(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q，想要以 application/json 开头", ct)
	}
	var m map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("正文不是合法 JSON 对象: %q", rec.Body.String())
	}
	return m
}

func wantError(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if rec.Code != status {
		t.Errorf("状态码 = %d，想要 %d；正文 %s", rec.Code, status, strings.TrimSpace(rec.Body.String()))
		return
	}
	if m := decode(t, rec); m["error"] != code || len(m) != 1 {
		t.Errorf("正文 = %s，想要正好 {\"error\":%q}", strings.TrimSpace(rec.Body.String()), code)
	}
}

// parseHandlerFiles：解析本目录下所有非测试的 .go 文件。
func parseHandlerFiles(t *testing.T) []*ast.File {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var files []*ast.File
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatalf("解析 %s 失败: %v", name, err)
		}
		files = append(files, f)
	}
	if len(files) == 0 {
		t.Fatal("这个目录里还没有非测试的 .go 文件")
	}
	return files
}

// isGinType：表达式是不是 gin.<name>（ptr 为 true 时要求 *gin.<name>）。
func isGinType(e ast.Expr, name string, ptr bool) bool {
	if ptr {
		star, ok := e.(*ast.StarExpr)
		if !ok {
			return false
		}
		e = star.X
	}
	sel, ok := e.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "gin" && sel.Sel.Name == name
}

func TestLayerImports(t *testing.T) {
	forbidden := []string{"database/sql", "github.com/go-sql-driver/mysql", "github.com/nAkan0-cn/go-shortlink/internal/repository"}
	for _, f := range parseHandlerFiles(t) {
		for _, imp := range f.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			for _, bad := range forbidden {
				if path == bad {
					t.Errorf("handler 包 import 了 %q，handler 不该认识它", path)
				}
			}
		}
	}
}

// Routes 的签名必须是 func (h *Handler) Routes() *gin.Engine。
func TestRoutesUsesGin(t *testing.T) {
	found := false
	for _, f := range parseHandlerFiles(t) {
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Name.Name != "Routes" || fn.Recv == nil {
				continue
			}
			found = true
			res := fn.Type.Results
			if fn.Type.Params.NumFields() != 0 || res == nil || len(res.List) != 1 || !isGinType(res.List[0].Type, "Engine", true) {
				t.Errorf("Routes 的签名要是 func (h *Handler) Routes() *gin.Engine")
			}
		}
	}
	if !found {
		t.Error("没找到 Handler 的 Routes 方法")
	}
}

func TestCreateLink(t *testing.T) {
	t.Run("成功 201，正文是去掉空格后的三个字段", func(t *testing.T) {
		st := &stubStore{id: 7}
		rec := serve(newRouter(t, st), "POST", "/links", `{"code":"  abc ","url":" https://a.example  "}`)
		if rec.Code != 201 {
			t.Fatalf("状态码 = %d，想要 201；正文 %s", rec.Code, rec.Body.String())
		}
		m := decode(t, rec)
		if m["id"] != float64(7) || m["code"] != "abc" || m["url"] != "https://a.example" || len(m) != 3 {
			t.Errorf("正文 = %s，想要 {\"code\":\"abc\",\"id\":7,\"url\":\"https://a.example\"}（顺序不限），正好三个字段", strings.TrimSpace(rec.Body.String()))
		}
		if st.gotCode != "abc" || st.gotURL != "https://a.example" {
			t.Errorf("存储收到 code=%q url=%q，想要 abc 和 https://a.example", st.gotCode, st.gotURL)
		}
	})
	t.Run("存储报重复（包过一层）→ 409 code_exists", func(t *testing.T) {
		st := &stubStore{insErr: fmt.Errorf("insert: %w", repository.ErrDuplicate)}
		wantError(t, serve(newRouter(t, st), "POST", "/links", `{"code":"abc","url":"https://a.example"}`), 409, "code_exists")
	})
	t.Run("坏 JSON → 400 invalid_json", func(t *testing.T) {
		wantError(t, serve(newRouter(t, &stubStore{}), "POST", "/links", `{"code":`), 400, "invalid_json")
	})
	for _, body := range []string{`{"code":"","url":"https://a.example"}`, `{"code":"abc"}`, `{"code":"abc","url":"  "}`, `{}`} {
		t.Run("空字段 "+body+" → 400 empty_field", func(t *testing.T) {
			wantError(t, serve(newRouter(t, &stubStore{}), "POST", "/links", body), 400, "empty_field")
		})
	}
	t.Run("存储出了别的错 → 500 internal_error，不泄露错误内容", func(t *testing.T) {
		st := &stubStore{insErr: errors.New("db is down: secret detail")}
		wantError(t, serve(newRouter(t, st), "POST", "/links", `{"code":"abc","url":"https://a.example"}`), 500, "internal_error")
	})
}

func TestRedirect(t *testing.T) {
	t.Run("找到 → 302 和 Location，路径里的 code 原样传给存储", func(t *testing.T) {
		st := &stubStore{url: "https://example.com/x"}
		rec := serve(newRouter(t, st), "GET", "/s/abc", "")
		if rec.Code != 302 {
			t.Fatalf("状态码 = %d，想要 302；正文 %s", rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("Location"); got != "https://example.com/x" {
			t.Errorf("Location = %q，想要 %q", got, "https://example.com/x")
		}
		if st.gotCode != "abc" {
			t.Errorf("存储收到的 code = %q，想要 abc（路径参数取对了吗？）", st.gotCode)
		}
	})
	t.Run("存储说找不到（包过一层）→ 404 not_found", func(t *testing.T) {
		st := &stubStore{findErr: fmt.Errorf("find: %w", repository.ErrNotFound)}
		wantError(t, serve(newRouter(t, st), "GET", "/s/abc", ""), 404, "not_found")
	})
	t.Run("存储出了别的错 → 500 internal_error", func(t *testing.T) {
		st := &stubStore{findErr: errors.New("db is down: secret detail")}
		wantError(t, serve(newRouter(t, st), "GET", "/s/abc", ""), 500, "internal_error")
	})
}

func TestWrongMethod(t *testing.T) {
	r := newRouter(t, &stubStore{url: "https://a.example"})
	for _, c := range []struct{ method, path string }{{"GET", "/links"}, {"POST", "/s/abc"}} {
		if rec := serve(r, c.method, c.path, ""); rec.Code != 405 {
			t.Errorf("%s %s 状态码 = %d，想要 405", c.method, c.path, rec.Code)
		}
	}
}

// 日志中间件。
func TestLogger(t *testing.T) {
	found := false
	for _, f := range parseHandlerFiles(t) {
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Name.Name != "Logger" || fn.Recv != nil {
				continue
			}
			found = true
			res := fn.Type.Results
			if fn.Type.Params.NumFields() != 0 || res == nil || len(res.List) != 1 || !isGinType(res.List[0].Type, "HandlerFunc", false) {
				t.Errorf("Logger 的签名要是 func Logger() gin.HandlerFunc")
			}
		}
	}
	if !found {
		t.Fatal("没找到 func Logger() gin.HandlerFunc")
	}

	var buf bytes.Buffer
	flags := log.Flags()
	log.SetOutput(&buf)
	log.SetFlags(0) // 去掉日期时间前缀，方便比对
	t.Cleanup(func() {
		log.SetOutput(os.Stderr)
		log.SetFlags(flags)
	})

	reqs := []struct {
		st                 *stubStore
		method, path, body string
		want               string
	}{
		{&stubStore{url: "https://a.example"}, "GET", "/s/abc", "", `^GET /s/abc 302 \S+$`},
		{&stubStore{findErr: fmt.Errorf("find: %w", repository.ErrNotFound)}, "GET", "/s/nope", "", `^GET /s/nope 404 \S+$`},
		{&stubStore{id: 1}, "POST", "/links", `{"code":"abc","url":"https://a.example"}`, `^POST /links 201 \S+$`},
	}
	for _, q := range reqs {
		serve(newRouter(t, q.st), q.method, q.path, q.body)
	}

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	reqLine := regexp.MustCompile(`^(GET|POST) `)
	n := 0
	for _, l := range lines {
		if reqLine.MatchString(strings.TrimSpace(l)) {
			n++
		}
	}
	for _, q := range reqs {
		re := regexp.MustCompile(q.want)
		ok := false
		for _, l := range lines {
			if re.MatchString(strings.TrimSpace(l)) {
				ok = true
			}
		}
		if !ok {
			t.Errorf("%s %s 之后，日志里没有符合 %q 的一行；实际日志：\n%s", q.method, q.path, q.want, buf.String())
		}
	}
	if n != len(reqs) {
		t.Errorf("发了 %d 个请求，日志里以方法开头的行有 %d 行，想要每个请求正好一行；实际日志：\n%s", len(reqs), n, buf.String())
	}
}
