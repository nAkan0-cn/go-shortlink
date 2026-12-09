package service

import (
	"context"
	"errors"
	"fmt"
	"github.com/nAkan0-cn/go-shortlink/internal/repository"
	"testing"
)

type fakeStore struct {
	InsertId        int64
	InsertError     error
	FindUrl         string
	FindError       error
	IncrClicksError error
	FindClicksCount int64
	FindClicksError error
}

func (f *fakeStore) Insert(ctx context.Context, code, url string) (int64, error) {
	return f.InsertId, f.InsertError
}

func (f *fakeStore) FindURL(ctx context.Context, code string) (string, error) {
	return f.FindUrl, f.FindError
}

func (f *fakeStore) IncrClicks(ctx context.Context, code string) error {
	return f.IncrClicksError
}

func (f *fakeStore) FindClicks(ctx context.Context, code string) (int64, error) {
	return f.FindClicksCount, f.FindClicksError
}

func TestCreateWrappedDuplicate(t *testing.T) {
	fkS := &fakeStore{InsertError: fmt.Errorf("insert: %w", repository.ErrDuplicate)}
	sev := New(fkS)
	_, err := sev.Create(context.Background(), "abc", "https://a.example")
	if !errors.Is(err, ErrCodeExists) {
		t.Errorf("want:ErrCodeExists,get:%v", err)
	}
}

func TestResolveWrappedNotFound(t *testing.T) {
	fkS := &fakeStore{FindError: fmt.Errorf("find: %w", repository.ErrNotFound)}
	sev := New(fkS)
	_, err := sev.Resolve(context.Background(), "abc")
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("want:ErrNotFound,get:%v", err)
	}
}
