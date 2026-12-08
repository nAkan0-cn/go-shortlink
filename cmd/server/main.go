package main

import (
	"context"
	"database/sql"
	"errors"
	"github.com/nAkan0-cn/go-shortlink/internal/handler"
	"github.com/nAkan0-cn/go-shortlink/internal/repository"
	"github.com/nAkan0-cn/go-shortlink/internal/service"
	"log"
	"net/http"
	"os"
	"time"

	_ "github.com/go-sql-driver/mysql"
)

var errEmptyDSN = errors.New("empty_dsn")

type config struct {
	Addr string // 监听地址
	DSN  string // 数据库连接串
}

func loadConfig() (config, error) {
	res := config{}
	res.Addr = os.Getenv("SHORTLINK_ADDR")
	res.DSN = os.Getenv("GO_LEARNING_DSN")

	if res.Addr == "" {
		res.Addr = "127.0.0.1:8080"
	}

	if res.DSN == "" {
		return config{}, errEmptyDSN
	}
	return res, nil
}

func openDB(dsn string) (*sql.DB, error) {

	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	db.SetMaxOpenConns(50)                 //最多 50 个连接
	db.SetMaxIdleConns(50)                 //备用连接最多留 50 个
	db.SetConnMaxLifetime(5 * time.Minute) //每个连接最多用 5 分钟

	err1 := db.PingContext(ctx)
	if err1 != nil {
		db.Close()
		return nil, err1
	}
	return db, nil
}

func main() {
	cF, err := loadConfig()
	if err != nil {
		log.Fatal(err)
	}
	db, err1 := openDB(cF.DSN)
	if err1 != nil {
		log.Fatal(err1)
	}

	repo := repository.New(db)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	err2 := repo.CreateTable(ctx)
	if err2 != nil {
		log.Fatal(err2)
	}
	svc := service.New(repo)
	hdr := handler.New(svc)
	mx := hdr.Routes()

	log.Println(http.ListenAndServe(cF.Addr, mx))
}
