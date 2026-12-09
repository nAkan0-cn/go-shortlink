package service

// service 层单元测试：用假存储，不连数据库。（测试由 AI 辅助编写）

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/nAkan0-cn/go-shortlink/internal/repository"
)

// aiStore 是 AI 自己的假存储（你写你自己的 fakeStore，名字不会冲突）。
type aiStore struct {
	id     int64
	url    string
	err    error
	calls  int
	gotCtx context.Context
	gotA   string // Insert 收到的 code / FindURL 收到的 code
	gotB   string // Insert 收到的 url
}

func (s *aiStore) Insert(ctx context.Context, code, url string) (int64, error) {
	s.calls++
	s.gotCtx, s.gotA, s.gotB = ctx, code, url
	return s.id, s.err
}

func (s *aiStore) FindURL(ctx context.Context, code string) (string, error) {
	s.calls++
	s.gotCtx, s.gotA = ctx, code
	return s.url, s.err
}

// 点击计数的两个方法（不计入 calls）。
func (s *aiStore) IncrClicks(ctx context.Context, code string) error { return nil }

func (s *aiStore) FindClicks(ctx context.Context, code string) (int64, error) { return 0, nil }

// 编译期检查：真的 repository 和假存储都要能当 LinkStore 用。
var (
	_ LinkStore = (*repository.Repo)(nil)
	_ LinkStore = (*aiStore)(nil)
)

// ctxKey 只用来做一个"认得出来"的 ctx，检查 service 有没有把调用者的 ctx 原样传下去。
type ctxKey struct{}

func markedCtx() context.Context {
	return context.WithValue(context.Background(), ctxKey{}, "from-test")
}

func passedDown(got context.Context) bool {
	return got != nil && got.Value(ctxKey{}) == "from-test"
}

func TestUnitCreateOK(t *testing.T) {
	s := &aiStore{id: 7}
	link, err := New(s).Create(markedCtx(), "  ab ", " https://a.example  ")
	if err != nil {
		t.Fatalf("Create 返回错误 %v，想要 nil", err)
	}
	if link != (Link{ID: 7, Code: "ab", URL: "https://a.example"}) {
		t.Errorf("Create 返回 %+v，想要 {ID:7 Code:ab URL:https://a.example}", link)
	}
	if s.calls != 1 || s.gotA != "ab" || s.gotB != "https://a.example" {
		t.Errorf("存储收到 Insert(%q, %q)、调用 %d 次，想要去掉空格后的 (\"ab\", \"https://a.example\")、调用 1 次", s.gotA, s.gotB, s.calls)
	}
	if !passedDown(s.gotCtx) {
		t.Error("存储收到的 ctx 不是调用者传进来的那个：ctx 要原样传下去")
	}
}

func TestUnitCreateEmptyNoStoreCall(t *testing.T) {
	for _, c := range []struct{ code, url string }{{"", "https://a.example"}, {"ab", "   "}, {" \t", ""}} {
		s := &aiStore{}
		_, err := New(s).Create(context.Background(), c.code, c.url)
		if !errors.Is(err, ErrEmptyField) {
			t.Errorf("Create(%q, %q) 错误 = %v，想要 ErrEmptyField", c.code, c.url, err)
		}
		if s.calls != 0 {
			t.Errorf("Create(%q, %q) 调用了存储 %d 次：空字段要在调用存储之前就返回", c.code, c.url, s.calls)
		}
	}
}

func TestUnitCreateDuplicate(t *testing.T) {
	for _, storeErr := range []error{
		repository.ErrDuplicate,
		fmt.Errorf("insert: %w", repository.ErrDuplicate),
	} {
		_, err := New(&aiStore{err: storeErr}).Create(context.Background(), "ab", "https://a.example")
		if !errors.Is(err, ErrCodeExists) {
			t.Errorf("存储返回 %q 时，Create 错误 = %v，想要 ErrCodeExists（包了一层也要认出来：检查 errors.Is 的参数顺序）", storeErr, err)
		}
		if errors.Is(err, repository.ErrDuplicate) {
			t.Errorf("存储返回 %q 时，交给上层的错误里还带着 repository.ErrDuplicate：要翻译成 service 自己的", storeErr)
		}
	}
}

func TestUnitCreateStoreBroken(t *testing.T) {
	boom := errors.New("connection refused")
	_, err := New(&aiStore{err: boom}).Create(context.Background(), "ab", "https://a.example")
	if !errors.Is(err, boom) {
		t.Errorf("存储坏了时 Create 错误 = %v，想要把存储的错误原样交出去（能用 errors.Is 认出它）", err)
	}
	if errors.Is(err, ErrCodeExists) || errors.Is(err, ErrEmptyField) || errors.Is(err, ErrNotFound) {
		t.Errorf("存储坏了时 Create 错误 = %v，不能翻译成 service 的三个错误", err)
	}
}

func TestUnitResolveOK(t *testing.T) {
	s := &aiStore{url: "https://a.example"}
	got, err := New(s).Resolve(markedCtx(), "ab")
	if err != nil || got != "https://a.example" {
		t.Fatalf("Resolve = (%q, %v)，想要 (\"https://a.example\", nil)", got, err)
	}
	if s.gotA != "ab" {
		t.Errorf("存储收到 FindURL(%q)，想要 \"ab\"", s.gotA)
	}
	if !passedDown(s.gotCtx) {
		t.Error("存储收到的 ctx 不是调用者传进来的那个：ctx 要原样传下去")
	}
}

func TestUnitResolveNotFound(t *testing.T) {
	for _, storeErr := range []error{
		repository.ErrNotFound,
		fmt.Errorf("find: %w", repository.ErrNotFound),
	} {
		_, err := New(&aiStore{err: storeErr}).Resolve(context.Background(), "ab")
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("存储返回 %q 时，Resolve 错误 = %v，想要 service.ErrNotFound（包了一层也要认出来）", storeErr, err)
		}
		if errors.Is(err, repository.ErrNotFound) {
			t.Errorf("存储返回 %q 时，交给上层的错误里还带着 repository.ErrNotFound：要翻译成 service 自己的", storeErr)
		}
	}
}

func TestUnitResolveStoreBroken(t *testing.T) {
	boom := errors.New("connection refused")
	_, err := New(&aiStore{err: boom}).Resolve(context.Background(), "ab")
	if !errors.Is(err, boom) || errors.Is(err, ErrNotFound) {
		t.Errorf("存储坏了时 Resolve 错误 = %v，想要原样交出存储的错误、不能翻译成 ErrNotFound", err)
	}
}
