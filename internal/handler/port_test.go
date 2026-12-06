package handler

// 辅助测试（AI 编写，不要改）：12/6 移植 /health 和 /shorten（用 handler_test.go 里的 stubStore，不连数据库）。
// 第 1 步跑：go test -count=1 -run Health -v ./internal/handler
// 第 3 步跑：go test -count=1 -run Shorten -v ./internal/handler

import (
	"errors"
	"net/http"
	"testing"

	"github.com/nAkan0-cn/go-shortlink/internal/repository"
)

func portIsCodeChars(s string) bool {
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}

func TestHealth(t *testing.T) {
	r := newRouter(t, &stubStore{})
	rec := serve(r, http.MethodGet, "/health", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /health 状态码 = %d，想要 200；正文 %s", rec.Code, rec.Body.String())
	}
	if m := decode(t, rec); m["status"] != "ok" || len(m) != 1 {
		t.Errorf("正文 = %s，想要正好 {\"status\":\"ok\"}", rec.Body.String())
	}
	if rec := serve(r, http.MethodPost, "/health", ""); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST /health 状态码 = %d，想要 405", rec.Code)
	}
}

func TestShortenOK(t *testing.T) {
	st := &stubStore{id: 42}
	r := newRouter(t, st)
	rec := serve(r, http.MethodPost, "/shorten", `{"url":"  https://go.dev  "}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("状态码 = %d，想要 201；正文 %s", rec.Code, rec.Body.String())
	}
	m := decode(t, rec)
	code, _ := m["code"].(string)
	if len(code) != 6 || !portIsCodeChars(code) {
		t.Errorf("返回的 code = %v，想要 6 位、只含字母和数字", m["code"])
	}
	if m["id"] != float64(42) || m["url"] != "https://go.dev" || len(m) != 3 {
		t.Errorf("正文 = %s，想要 {\"code\":…,\"id\":42,\"url\":\"https://go.dev\"} 正好三个字段", rec.Body.String())
	}
	if st.gotCode != code || st.gotURL != "https://go.dev" {
		t.Errorf("存进去的是 code=%q url=%q，想要和返回的一致、url 去掉首尾空格", st.gotCode, st.gotURL)
	}
}

func TestShortenErrors(t *testing.T) {
	cases := []struct {
		name   string
		insErr error
		body   string
		status int
		code   string
	}{
		{"坏 JSON → 400 invalid_json", nil, `{"url":`, http.StatusBadRequest, "invalid_json"},
		{"url 全是空格 → 400 empty_url", nil, `{"url":"   "}`, http.StatusBadRequest, "empty_url"},
		{"没写 url → 400 empty_url", nil, `{}`, http.StatusBadRequest, "empty_url"},
		{"存储坏了 → 500 internal_error", errors.New("db down"), `{"url":"https://a.example"}`, http.StatusInternalServerError, "internal_error"},
		{"每次都重复（试满了）→ 500 internal_error", repository.ErrDuplicate, `{"url":"https://a.example"}`, http.StatusInternalServerError, "internal_error"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newRouter(t, &stubStore{insErr: c.insErr})
			wantError(t, serve(r, http.MethodPost, "/shorten", c.body), c.status, c.code)
		})
	}
	t.Run("GET /shorten → 405", func(t *testing.T) {
		r := newRouter(t, &stubStore{})
		if rec := serve(r, http.MethodGet, "/shorten", ""); rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("状态码 = %d，想要 405", rec.Code)
		}
	})
}
