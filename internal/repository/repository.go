package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/go-sql-driver/mysql"
)

type Repo struct {
	dataBase *sql.DB
}

var ErrDuplicate = errors.New("code_duplicated")
var ErrNotFound = errors.New("not_found")

func isDuplicate(err error) bool {
	var mysqlErr *mysql.MySQLError

	if errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 {
		return true
	}
	return false
}

func New(db *sql.DB) *Repo {
	res := &Repo{}
	res.dataBase = db
	return res
}

func (r *Repo) CreateTable(ctx context.Context) error {
	_, err := r.dataBase.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS links("+
		"id BIGINT PRIMARY KEY AUTO_INCREMENT,"+
		"code VARCHAR(16) NOT NULL UNIQUE,"+
		"url VARCHAR(2048) NOT NULL,"+
		"created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,"+
		"clicks BIGINT NOT NULL DEFAULT 0"+
		");")

	if err != nil {
		return err
	}

	_, err1 := r.dataBase.ExecContext(ctx, "ALTER TABLE links ADD COLUMN clicks BIGINT NOT NULL DEFAULT 0")

	var mysqlErr *mysql.MySQLError
	if errors.As(err1, &mysqlErr) && mysqlErr.Number == 1060 {
		return nil
	}

	return err1
}

func (r *Repo) Insert(ctx context.Context, code, url string) (int64, error) {
	res, err := r.dataBase.ExecContext(ctx, "INSERT INTO links (code,url) VALUES (?,?)", code, url)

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

func (r *Repo) FindURL(ctx context.Context, code string) (string, error) {
	res := r.dataBase.QueryRowContext(ctx, "SELECT url FROM links WHERE code = ?", code)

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

// IncrClicks：这个 code 的点击数 +1；表里没有这个 code 时返回 ErrNotFound。
func (r *Repo) IncrClicks(ctx context.Context, code string) error {

	result, err := r.dataBase.ExecContext(ctx, "UPDATE links SET clicks = clicks + 1 WHERE code = ?", code)

	if err != nil {
		return err
	}

	n, err := result.RowsAffected()

	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// FindClicks：查这个 code 的点击数；没有这个 code 时返回 ErrNotFound。
func (r *Repo) FindClicks(ctx context.Context, code string) (int64, error) {
	result := r.dataBase.QueryRowContext(ctx, "SELECT clicks FROM links WHERE code = ?", code)

	clicks := 0
	err := result.Scan(&clicks)

	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}

	if err != nil {
		return 0, err
	}

	return int64(clicks), nil
}

func (r *Repo) AddClicks(ctx context.Context, code string, n int64) error {

	if n <= 0 {
		return nil
	}

	res, err := r.dataBase.ExecContext(ctx, "UPDATE links SET clicks = clicks + ? WHERE code = ?", n, code)

	if err != nil {
		return err
	}

	rows, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return ErrNotFound
	}

	return nil
}
