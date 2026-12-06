package handler

// 辅助测试（AI 编写，不要改）：工程 ③ 第 1、2 步——统一错误响应（不连数据库）。
// 第 1 步跑：go test -count=1 -run "WriteError|OnlyInWriteError" -v ./internal/handler
// 第 2 步跑：go test -count=1 -run "NoRoute|NoMethod" -v ./internal/handler

import (
	"go/ast"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

// 第 1 步：writeError 自己能单独用。
func TestWriteError(t *testing.T) {
	cases := []struct {
		status int
		code   string
	}{
		{http.StatusBadRequest, "invalid_json"},
		{http.StatusNotFound, "not_found"},
		{http.StatusInternalServerError, "internal_error"},
	}
	for _, cs := range cases {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		writeError(c, cs.status, cs.code)
		wantError(t, rec, cs.status, cs.code)
	}
}

// 第 1 步："统一"的意思是：errorResponse{...} 只在 writeError 里出现一次，别的处理函数都调 writeError。
func TestErrorResponseOnlyInWriteError(t *testing.T) {
	found := false
	for _, f := range parseHandlerFiles(t) {
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			if fd.Name.Name == "writeError" && fd.Recv == nil {
				found = true
				ps := fd.Type.Params.List
				if len(ps) != 3 || !isGinType(ps[0].Type, "Context", true) || len(ps[0].Names) != 1 {
					t.Errorf("writeError 的签名要是 func writeError(c *gin.Context, status int, code string)")
				}
				continue
			}
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				if cl, ok := n.(*ast.CompositeLit); ok {
					if id, ok := cl.Type.(*ast.Ident); ok && id.Name == "errorResponse" {
						t.Errorf("函数 %s 里还在自己造 errorResponse{...}：改成调用 writeError", fd.Name.Name)
					}
				}
				return true
			})
		}
	}
	if !found {
		t.Fatal("没找到 func writeError(c *gin.Context, status int, code string)（见 README 第 1 步）")
	}
}

// 第 2 步：没有这条路由 → 404，正文也是 JSON。
func TestNoRouteJSON(t *testing.T) {
	r := newRouter(t, &stubStore{})
	for _, p := range []string{"/nope", "/links/abc", "/s"} {
		wantError(t, serve(r, http.MethodGet, p, ""), http.StatusNotFound, "not_found")
	}
}

// 第 2 步：路由在、方法不对 → 405，正文也是 JSON。
func TestNoMethodJSON(t *testing.T) {
	r := newRouter(t, &stubStore{})
	cases := []struct{ method, path string }{
		{http.MethodPost, "/health"},
		{http.MethodGet, "/links"},
		{http.MethodDelete, "/s/abc"},
		{http.MethodGet, "/shorten"},
	}
	for _, cs := range cases {
		wantError(t, serve(r, cs.method, cs.path, ""), http.StatusMethodNotAllowed, "method_not_allowed")
	}
}
