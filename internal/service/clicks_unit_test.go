package service

// 点击计数：LinkStore 的计数方法、Resolve 跳转时计数、Clicks。不连数据库，用假存储 clickStore。（测试由 AI 辅助编写）

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/nAkan0-cn/go-shortlink/internal/repository"
)

// clickStore：四个方法都有的假存储，记下 IncrClicks 被调了几次、收到什么 code。
type clickStore struct {
	url       string
	findErr   error
	incrErr   error
	incrs     int
	incrCode  string
	clicks    int64
	clicksErr error
}

func (s *clickStore) Insert(ctx context.Context, code, url string) (int64, error) { return 1, nil }

func (s *clickStore) FindURL(ctx context.Context, code string) (string, error) {
	return s.url, s.findErr
}

func (s *clickStore) IncrClicks(ctx context.Context, code string) error {
	s.incrs++
	s.incrCode = code
	return s.incrErr
}

func (s *clickStore) FindClicks(ctx context.Context, code string) (int64, error) {
	return s.clicks, s.clicksErr
}

func TestLinkStoreHasClickMethods(t *testing.T) {
	it := reflect.TypeOf((*LinkStore)(nil)).Elem()
	for _, name := range []string{"IncrClicks", "FindClicks"} {
		if _, ok := it.MethodByName(name); !ok {
			t.Errorf("LinkStore 接口里还没有 %s 方法：service 只能通过接口调用存储，接口里没有的方法调不到", name)
		}
	}
}

func TestResolveCounts(t *testing.T) {
	s := &clickStore{url: "https://a.example"}
	got, err := New(s).Resolve(context.Background(), "ab")
	if err != nil || got != "https://a.example" {
		t.Fatalf("Resolve = (%q, %v)，想要 (\"https://a.example\", nil)", got, err)
	}
	if s.incrs != 1 || s.incrCode != "ab" {
		t.Errorf("查到网址后 IncrClicks 被调了 %d 次（code=%q），想要正好 1 次、code=\"ab\"", s.incrs, s.incrCode)
	}
}

func TestResolveNotFoundNoCount(t *testing.T) {
	s := &clickStore{findErr: fmt.Errorf("find: %w", repository.ErrNotFound)}
	_, err := New(s).Resolve(context.Background(), "ab")
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("查不到时 Resolve 错误 = %v，想要 ErrNotFound", err)
	}
	if s.incrs != 0 {
		t.Errorf("短码不存在时 IncrClicks 被调了 %d 次，想要 0 次（查不到就不计数）", s.incrs)
	}
}

func TestResolveStoreBrokenNoCount(t *testing.T) {
	boom := errors.New("db is down")
	s := &clickStore{findErr: boom}
	_, err := New(s).Resolve(context.Background(), "ab")
	if !errors.Is(err, boom) {
		t.Errorf("存储坏了时 Resolve 错误 = %v，想要原样交出存储的错误", err)
	}
	if s.incrs != 0 {
		t.Errorf("查网址出错时 IncrClicks 被调了 %d 次，想要 0 次", s.incrs)
	}
}

func TestCountErrorStillRedirects(t *testing.T) {
	s := &clickStore{url: "https://a.example", incrErr: errors.New("update failed")}
	got, err := New(s).Resolve(context.Background(), "ab")
	if err != nil || got != "https://a.example" {
		t.Errorf("计数失败时 Resolve = (%q, %v)，想要照样返回 (\"https://a.example\", nil)：少记一次点击不能耽误跳转", got, err)
	}
	if s.incrs != 1 {
		t.Errorf("IncrClicks 被调了 %d 次，想要 1 次", s.incrs)
	}
}

func TestClicks(t *testing.T) {
	t.Run("查到 → 原样返回点击数", func(t *testing.T) {
		n, err := New(&clickStore{clicks: 7}).Clicks(context.Background(), "ab")
		if err != nil || n != 7 {
			t.Errorf("Clicks = (%d, %v)，想要 (7, nil)", n, err)
		}
	})
	t.Run("存储说找不到（包过一层）→ service.ErrNotFound", func(t *testing.T) {
		_, err := New(&clickStore{clicksErr: fmt.Errorf("find: %w", repository.ErrNotFound)}).Clicks(context.Background(), "ab")
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("Clicks 错误 = %v，想要 service.ErrNotFound（handler 靠它回 404）", err)
		}
	})
	t.Run("存储出了别的错 → 原样交出，不能翻译成 ErrNotFound", func(t *testing.T) {
		boom := errors.New("db is down")
		_, err := New(&clickStore{clicksErr: boom}).Clicks(context.Background(), "ab")
		if !errors.Is(err, boom) || errors.Is(err, ErrNotFound) {
			t.Errorf("Clicks 错误 = %v，想要原样交出存储的错误", err)
		}
	})
}
