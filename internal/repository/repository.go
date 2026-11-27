// 开始时间 2026.11.27.18：53
// 结束时间 2026.11.27.19:32
package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/go-sql-driver/mysql"
)

var (
	ErrDuplicate = errors.New("duplicate code") // 短码已存在（MySQL 1062）
	ErrNotFound  = errors.New("link not found") // 查不到（sql.ErrNoRows）
)

type LinkRepo struct {
	db *sql.DB
}

func isDuplicate(err error) bool {
	var mysqlErr *mysql.MySQLError

	if errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 {
		return true
	}
	return false
}

func NewLinkRepo(db *sql.DB) *LinkRepo {
	res := &LinkRepo{db: db}
	return res
}
func (r *LinkRepo) CreateTable(ctx context.Context) error {
	_, err := r.db.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS links("+
		"id BIGINT PRIMARY KEY AUTO_INCREMENT,"+
		"code VARCHAR(16) NOT NULL UNIQUE,"+
		"url VARCHAR(2048) NOT NULL,"+
		"created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP"+
		");")
	return err
}
func (r *LinkRepo) Insert(ctx context.Context, code, url string) (int64, error) {
	res, err := r.db.ExecContext(ctx, "INSERT INTO links (code,url) VALUES (?,?)", code, url)

	if isDuplicate(err) {
		return 0, ErrDuplicate
	}
	if err != nil {
		return 0, err
	}

	id, err1 := res.LastInsertId()

	if err1 != nil {
		return 0, err1
	}
	return id, nil
}
func (r *LinkRepo) FindURL(ctx context.Context, code string) (string, error) {
	res := r.db.QueryRowContext(ctx, "SELECT url FROM links WHERE code = ?", code)
	var url string
	err := res.Scan(&url)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return url, nil
}
