package main

// 测试 loadConfig：监听地址的默认值、从环境变量读取、DSN 为空时报 errEmptyDSN；并检查 os.Getenv 只在 loadConfig 里出现。
// 用 t.Setenv 设临时的假值，测完自动恢复，不影响真实环境变量。（测试由 AI 辅助编写）

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

const fakeDSN = "fake-user:fake-pass@tcp(127.0.0.1:3306)/fake_db"

func TestLoadConfigDefaultAddr(t *testing.T) {
	t.Setenv("GO_LEARNING_DSN", fakeDSN)
	t.Setenv("SHORTLINK_ADDR", "")
	cfg, err := loadConfig()
	if err != nil {
		t.Fatalf("loadConfig 返回错误 %v，想要 nil（DSN 有值、SHORTLINK_ADDR 没设）", err)
	}
	if cfg.Addr != "127.0.0.1:8080" {
		t.Errorf("SHORTLINK_ADDR 没设时 cfg.Addr = %q，想要默认值 \"127.0.0.1:8080\"", cfg.Addr)
	}
	if cfg.DSN != fakeDSN {
		t.Errorf("cfg.DSN 不等于 GO_LEARNING_DSN 里的值")
	}
}

func TestLoadConfigAddrFromEnv(t *testing.T) {
	t.Setenv("GO_LEARNING_DSN", fakeDSN)
	t.Setenv("SHORTLINK_ADDR", "127.0.0.1:9090")
	cfg, err := loadConfig()
	if err != nil {
		t.Fatalf("loadConfig 返回错误 %v，想要 nil", err)
	}
	if cfg.Addr != "127.0.0.1:9090" {
		t.Errorf("SHORTLINK_ADDR=127.0.0.1:9090 时 cfg.Addr = %q，想要 \"127.0.0.1:9090\"", cfg.Addr)
	}
}

func TestLoadConfigEmptyDSN(t *testing.T) {
	t.Setenv("GO_LEARNING_DSN", "")
	t.Setenv("SHORTLINK_ADDR", "127.0.0.1:9090")
	_, err := loadConfig()
	if !errors.Is(err, errEmptyDSN) {
		t.Errorf("GO_LEARNING_DSN 为空时 loadConfig 返回 %v，想要 errEmptyDSN", err)
	}
}

// 配置只在一个地方读：os.Getenv 只能出现在 loadConfig 里；openDB 改成接收 dsn 参数。
func TestGetenvOnlyInLoadConfig(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fs := token.NewFileSet()
	sawOpenDB := false
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fs, name, nil, 0)
		if err != nil {
			t.Fatalf("解析 %s 失败: %v", name, err)
		}
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			if fd.Name.Name == "openDB" {
				sawOpenDB = true
				ps := fd.Type.Params.List
				if len(ps) != 1 || len(ps[0].Names) != 1 {
					t.Errorf("openDB 要改成接收一个参数：func openDB(dsn string) (*sql.DB, error)")
				} else if id, ok := ps[0].Type.(*ast.Ident); !ok || id.Name != "string" {
					t.Errorf("openDB 的参数类型要是 string：func openDB(dsn string) (*sql.DB, error)")
				}
			}
			if fd.Name.Name == "loadConfig" {
				continue
			}
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				if sel, ok := n.(*ast.SelectorExpr); ok {
					if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "os" && sel.Sel.Name == "Getenv" {
						t.Errorf("函数 %s 里还在调 os.Getenv：环境变量只在 loadConfig 里读，其他地方用 cfg 里的字段", fd.Name.Name)
					}
				}
				return true
			})
		}
	}
	if !sawOpenDB {
		t.Error("没找到 openDB")
	}
}

// ───────── 12/8 第 5 步：Redis 地址（测试由 AI 辅助编写） ─────────

func TestLoadConfigRedisAddrDefault(t *testing.T) {
	t.Setenv("GO_LEARNING_DSN", fakeDSN)
	t.Setenv("SHORTLINK_REDIS_ADDR", "")
	cfg, err := loadConfig()
	if err != nil {
		t.Fatalf("loadConfig 返回错误 %v，想要 nil", err)
	}
	if cfg.RedisAddr != "127.0.0.1:6379" {
		t.Errorf("SHORTLINK_REDIS_ADDR 没设时 cfg.RedisAddr = %q，想要默认值 \"127.0.0.1:6379\"", cfg.RedisAddr)
	}
}

func TestLoadConfigRedisAddrFromEnv(t *testing.T) {
	t.Setenv("GO_LEARNING_DSN", fakeDSN)
	t.Setenv("SHORTLINK_REDIS_ADDR", "127.0.0.1:6380")
	cfg, err := loadConfig()
	if err != nil {
		t.Fatalf("loadConfig 返回错误 %v，想要 nil", err)
	}
	if cfg.RedisAddr != "127.0.0.1:6380" {
		t.Errorf("设了 SHORTLINK_REDIS_ADDR=127.0.0.1:6380，cfg.RedisAddr 却是 %q", cfg.RedisAddr)
	}
}
