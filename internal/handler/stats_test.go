package handler

// 点击计数：GET /stats/:code，以及跳转时会计数。不连数据库，用桩存储。（测试由 AI 辅助编写）

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/nAkan0-cn/go-shortlink/internal/repository"
)

func TestStats(t *testing.T) {
	st := &stubStore{clicks: 3}
	rec := serve(newRouter(t, st), "GET", "/stats/abc", "")
	if rec.Code != 200 {
		t.Fatalf("状态码 = %d，想要 200；正文 %s", rec.Code, strings.TrimSpace(rec.Body.String()))
	}
	m := decode(t, rec)
	if m["code"] != "abc" || m["clicks"] != float64(3) || len(m) != 2 {
		t.Errorf("正文 = %s，想要正好 {\"code\":\"abc\",\"clicks\":3}", strings.TrimSpace(rec.Body.String()))
	}
	if st.clicksCode != "abc" {
		t.Errorf("存储 FindClicks 收到的 code = %q，想要 abc（路径参数取对了吗？）", st.clicksCode)
	}
}

func TestStatsNotFound(t *testing.T) {
	st := &stubStore{clicksErr: fmt.Errorf("find: %w", repository.ErrNotFound)}
	wantError(t, serve(newRouter(t, st), "GET", "/stats/abc", ""), 404, "not_found")
	if st.clicksCode != "abc" {
		t.Error("存储根本没被问到：/stats/:code 这条路由还没注册（没注册时 Gin 走 NoRoute，也是 404）")
	}
}

func TestStatsBroken(t *testing.T) {
	st := &stubStore{clicksErr: errors.New("db is down: secret detail")}
	wantError(t, serve(newRouter(t, st), "GET", "/stats/abc", ""), 500, "internal_error")
}

func TestRedirectCounts(t *testing.T) {
	st := &stubStore{url: "https://example.com/x"}
	rec := serve(newRouter(t, st), "GET", "/s/abc", "")
	if rec.Code != 302 {
		t.Fatalf("状态码 = %d，想要 302", rec.Code)
	}
	if st.incrs != 1 || st.incrCode != "abc" {
		t.Errorf("跳转一次，存储 IncrClicks 被调了 %d 次（code=%q），想要 1 次、code=abc（Resolve 查到网址后要计数）", st.incrs, st.incrCode)
	}
}
