//开始时间 2026.11.27.19:33
//结束时间 2026.11.27.19:52

package service

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"

	"github.com/nAkan0-cn/go-shortlink/internal/repository"
)

var (
	ErrEmptyField = errors.New("empty field")  // Create：code 或 url 去空格后为空
	ErrEmptyURL   = errors.New("empty url")    // Shorten：url 去空格后为空
	ErrCodeExists = errors.New("code exists")  // Create：短码已被占用
	ErrNotFound   = errors.New("not found")    // Resolve：查不到
	ErrNoFreeCode = errors.New("no free code") // Shorten：试满 maxTry 次都重复
)

const codeChars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

type Link struct {
	ID   int64
	Code string
	URL  string
}

type LinkService struct {
	repo   *repository.LinkRepo
	gen    func() (string, error) // 生成一个随机短码
	maxTry int                    // Shorten 最多试几次
}

func NewLinkService(repo *repository.LinkRepo) *LinkService {
	res := &LinkService{repo: repo, gen: func() (string, error) {
		return generateCode(6)
	}, maxTry: 5}
	return res
}
func (s *LinkService) Create(ctx context.Context, code, url string) (Link, error) {
	code = strings.TrimSpace(code)
	url = strings.TrimSpace(url)

	if code == "" || url == "" {
		return Link{}, ErrEmptyField
	}

	id, err := s.repo.Insert(ctx, code, url)

	if errors.Is(err, repository.ErrDuplicate) {
		return Link{}, ErrCodeExists
	}

	if err != nil {
		return Link{}, err
	}

	return Link{ID: id, Code: code, URL: url}, nil
}
func (s *LinkService) Shorten(ctx context.Context, url string) (Link, error) {

	url = strings.TrimSpace(url)
	if url == "" {
		return Link{}, ErrEmptyURL
	}

	for i := 0; i < s.maxTry; i++ {
		code, err := s.gen()
		if err != nil {
			return Link{}, err
		}

		id, err1 := s.repo.Insert(ctx, code, url)

		if errors.Is(err1, repository.ErrDuplicate) {
			continue
		}
		if err1 != nil {
			return Link{}, err1
		}
		return Link{ID: id, Code: code, URL: url}, nil
	}
	return Link{}, ErrNoFreeCode
}
func (s *LinkService) Resolve(ctx context.Context, code string) (string, error) {
	url, err := s.repo.FindURL(ctx, code)
	if errors.Is(err, repository.ErrNotFound) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return url, nil
}
func generateCode(n int) (string, error) {
	res := make([]byte, n)

	_, err := rand.Read(res)
	if err != nil {
		return "", err
	}

	for i := range res {
		res[i] = codeChars[int(res[i])%len(codeChars)]
	}

	return string(res), nil
}
