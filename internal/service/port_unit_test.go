package service

// 测试 Shorten（自动生成短码、唯一索引冲突时重试）和 generateCode。用假存储，不连数据库。（测试由 AI 辅助编写）

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/nAkan0-cn/go-shortlink/internal/repository"
)

// portStore：只给 Shorten 用的假存储。dup 里的短码一律当作"已经被占用"。
type portStore struct {
	id     int64
	dup    map[string]bool
	err    error // 不为 nil 时，Insert 一律返回这个错误
	codes  []string
	gotURL string
	ctxOK  bool
}

func (s *portStore) Insert(ctx context.Context, code, url string) (int64, error) {
	s.codes = append(s.codes, code)
	s.gotURL = url
	s.ctxOK = passedDown(ctx)
	if s.err != nil {
		return 0, s.err
	}
	if s.dup[code] {
		return 0, repository.ErrDuplicate
	}
	return s.id, nil
}

func (s *portStore) FindURL(ctx context.Context, code string) (string, error) {
	return "", errors.New("Shorten 不应该调用 FindURL")
}

// 点击计数的两个方法（Shorten 用不到）。
func (s *portStore) IncrClicks(ctx context.Context, code string) error { return nil }

func (s *portStore) FindClicks(ctx context.Context, code string) (int64, error) { return 0, nil }

// portGen：按顺序吐出给定的短码；用完以后吐 "zzzzzz"。calls 记录被调用了几次。
func portGen(codes ...string) (func() (string, error), *int) {
	calls := 0
	return func() (string, error) {
		calls++
		if calls <= len(codes) {
			return codes[calls-1], nil
		}
		return "zzzzzz", nil
	}, &calls
}

func portIsCodeChars(s string) bool {
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}

func TestPortErrorsDistinct(t *testing.T) {
	all := []error{ErrEmptyField, ErrCodeExists, ErrNotFound, ErrEmptyURL, ErrNoFreeCode}
	for i, a := range all {
		if a == nil {
			t.Fatalf("第 %d 个错误变量是 nil", i)
		}
		for j, b := range all {
			if i != j && errors.Is(a, b) {
				t.Errorf("错误变量 %v 和 %v 被认成同一个，要各是各的", a, b)
			}
		}
	}
}

func TestShortenOK(t *testing.T) {
	st := &portStore{id: 9}
	s := New(st)
	gen, calls := portGen("abc123")
	s.gen = gen
	link, err := s.Shorten(markedCtx(), "  https://go.dev  ")
	if err != nil {
		t.Fatalf("Shorten 返回错误 %v，想要 nil", err)
	}
	want := Link{ID: 9, Code: "abc123", URL: "https://go.dev"}
	if link != want {
		t.Errorf("Shorten 返回 %+v，想要 %+v（url 要去掉首尾空格）", link, want)
	}
	if !reflect.DeepEqual(st.codes, []string{"abc123"}) || st.gotURL != "https://go.dev" {
		t.Errorf("存储收到 codes=%v url=%q，想要 [abc123] 和 \"https://go.dev\"", st.codes, st.gotURL)
	}
	if *calls != 1 {
		t.Errorf("gen 被调用了 %d 次，想要 1 次", *calls)
	}
	if !st.ctxOK {
		t.Error("调用 Insert 时没有把 Shorten 收到的 ctx 原样传下去")
	}
}

func TestShortenRetryOnDuplicate(t *testing.T) {
	st := &portStore{id: 3, dup: map[string]bool{"aaaaaa": true, "bbbbbb": true}}
	s := New(st)
	s.gen, _ = portGen("aaaaaa", "bbbbbb", "cccccc")
	link, err := s.Shorten(context.Background(), "https://a.example")
	if err != nil {
		t.Fatalf("前两个短码重复、第三个可用：Shorten 返回错误 %v，想要成功", err)
	}
	if link.Code != "cccccc" || link.ID != 3 {
		t.Errorf("返回 %+v，想要 Code=cccccc、ID=3", link)
	}
	if !reflect.DeepEqual(st.codes, []string{"aaaaaa", "bbbbbb", "cccccc"}) {
		t.Errorf("Insert 依次收到 %v，想要 [aaaaaa bbbbbb cccccc]（重复就换一个再试）", st.codes)
	}
}

func TestShortenGiveUp(t *testing.T) {
	// 默认 maxTry 是 5：每次都重复，就试 5 次后返回 ErrNoFreeCode
	st := &portStore{err: repository.ErrDuplicate}
	s := New(st)
	_, err := s.Shorten(context.Background(), "https://a.example")
	if !errors.Is(err, ErrNoFreeCode) {
		t.Errorf("每次都重复：err = %v，想要能被 errors.Is 认成 ErrNoFreeCode", err)
	}
	if len(st.codes) != 5 {
		t.Errorf("Insert 被调用了 %d 次，想要正好 maxTry=5 次", len(st.codes))
	}
	// 改成 3 次也要听话
	st2 := &portStore{err: repository.ErrDuplicate}
	s2 := New(st2)
	s2.maxTry = 3
	if _, err := s2.Shorten(context.Background(), "https://a.example"); !errors.Is(err, ErrNoFreeCode) || len(st2.codes) != 3 {
		t.Errorf("maxTry=3：err=%v、调用 %d 次，想要 ErrNoFreeCode、3 次", err, len(st2.codes))
	}
}

func TestShortenEmptyURL(t *testing.T) {
	for _, u := range []string{"", "   "} {
		st := &portStore{}
		s := New(st)
		gen, calls := portGen("abc123")
		s.gen = gen
		_, err := s.Shorten(context.Background(), u)
		if !errors.Is(err, ErrEmptyURL) {
			t.Errorf("url=%q：err = %v，想要 ErrEmptyURL", u, err)
		}
		if len(st.codes) != 0 || *calls != 0 {
			t.Errorf("url=%q：url 为空时不该生成短码、也不该碰存储（gen %d 次、Insert %d 次）", u, *calls, len(st.codes))
		}
	}
}

func TestShortenStoreBroken(t *testing.T) {
	boom := errors.New("db down")
	st := &portStore{err: boom}
	s := New(st)
	_, err := s.Shorten(context.Background(), "https://a.example")
	if !errors.Is(err, boom) {
		t.Errorf("存储出了别的错：err = %v，想要把这个错误往上交（errors.Is 能认出来）", err)
	}
	if len(st.codes) != 1 {
		t.Errorf("Insert 被调用了 %d 次：只有\"重复\"才重试，别的错误应该直接返回（想要 1 次）", len(st.codes))
	}
}

func TestShortenGenError(t *testing.T) {
	genErr := errors.New("no randomness")
	st := &portStore{}
	s := New(st)
	s.gen = func() (string, error) { return "", genErr }
	_, err := s.Shorten(context.Background(), "https://a.example")
	if !errors.Is(err, genErr) {
		t.Errorf("生成短码出错：err = %v，想要把这个错误往上交", err)
	}
	if len(st.codes) != 0 {
		t.Errorf("生成短码出错时不该再调用 Insert（调用了 %d 次）", len(st.codes))
	}
}

func TestShortenDefaults(t *testing.T) {
	s := New(&portStore{})
	if s.maxTry != 5 {
		t.Errorf("New 之后 maxTry = %d，想要默认 5", s.maxTry)
	}
	if s.gen == nil {
		t.Fatal("New 之后 gen 是 nil，想要默认用 generateCode(6)")
	}
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		c, err := s.gen()
		if err != nil {
			t.Fatalf("默认 gen 返回错误 %v", err)
		}
		if len(c) != 6 || !portIsCodeChars(c) {
			t.Fatalf("默认 gen 生成了 %q，想要 6 位、只含字母和数字", c)
		}
		seen[c] = true
	}
	if len(seen) < 2 {
		t.Error("默认 gen 生成 50 次全都一样，不像是随机的")
	}
}

func TestGenerateCode(t *testing.T) {
	for _, n := range []int{1, 6, 12} {
		c, err := generateCode(n)
		if err != nil {
			t.Fatalf("generateCode(%d) 返回错误 %v", n, err)
		}
		if len(c) != n || !portIsCodeChars(c) {
			t.Errorf("generateCode(%d) = %q，想要长度 %d、只含字母和数字", n, c, n)
		}
	}
}
