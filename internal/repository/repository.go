//开始时间 2026.11.30.19：11
//结束时间 2026.11.30.19：34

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
		"created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP"+
		");")
	return err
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
