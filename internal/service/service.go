// 开始时间 2026.12.3.14:43
// 结束时间 2026.12.3.14:45
package service

import (
	"context"
	"crypto/rand"
	"errors"
	"github.com/nAkan0-cn/go-shortlink/internal/repository"
	"strings"
)

const codeChars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

var ErrEmptyField = errors.New("empty_field")
var ErrCodeExists = errors.New("code_exists")
var ErrNotFound = errors.New("not_found")
var ErrEmptyURL = errors.New("empty_url")
var ErrNoFreeCode = errors.New("no_free_code")

type LinkStore interface {
	Insert(ctx context.Context, code, url string) (int64, error)
	FindURL(ctx context.Context, code string) (string, error)
}

type Link struct {
	ID   int64
	Code string
	URL  string
}

type Service struct {
	repo   LinkStore
	gen    func() (string, error)
	maxTry int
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

func New(store LinkStore) *Service {
	res := &Service{}
	res.repo = store
	res.gen = func() (string, error) {
		return generateCode(6)
	}
	res.maxTry = 5
	return res
}
func (s *Service) Create(ctx context.Context, code, url string) (Link, error) {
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

	res := Link{}
	res.ID = id
	res.URL = url
	res.Code = code

	return res, nil
}
func (s *Service) Resolve(ctx context.Context, code string) (string, error) {
	url, err := s.repo.FindURL(ctx, code)

	if errors.Is(err, repository.ErrNotFound) {
		return "", ErrNotFound
	}

	if err != nil {
		return "", err
	}

	return url, nil
}
func (s *Service) Shorten(ctx context.Context, url string) (Link, error) {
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

		res := Link{ID: id, Code: code, URL: url}
		return res, nil
	}
	return Link{}, ErrNoFreeCode
}
