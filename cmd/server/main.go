package main

import (
	"context"
	"database/sql"
	"errors"
	"github.com/nAkan0-cn/go-shortlink/internal/cache"
	"github.com/nAkan0-cn/go-shortlink/internal/handler"
	"github.com/nAkan0-cn/go-shortlink/internal/repository"
	"github.com/nAkan0-cn/go-shortlink/internal/service"
	"github.com/redis/go-redis/v9"
	"log"
	"net/http"
	"os"
	"time"

	_ "github.com/go-sql-driver/mysql"
	_ "net/http/pprof"
)

var errEmptyDSN = errors.New("empty_dsn")

type config struct {
	Addr      string // 监听地址
	DSN       string // 数据库连接串
	RedisAddr string
}

func loadConfig() (config, error) {
	res := config{}
	res.Addr = os.Getenv("SHORTLINK_ADDR")
	res.DSN = os.Getenv("GO_LEARNING_DSN")
	res.RedisAddr = os.Getenv("SHORTLINK_REDIS_ADDR")

	if res.Addr == "" {
		res.Addr = "127.0.0.1:8080"
	}

	if res.RedisAddr == "" {
		res.RedisAddr = "127.0.0.1:6379"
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

	rdb := redis.NewClient(&redis.Options{Addr: cF.RedisAddr, DialTimeout: 200 * time.Millisecond, ReadTimeout: 200 * time.Millisecond, WriteTimeout: 200 * time.Millisecond})

	ctx1, cancel1 := context.WithTimeout(context.Background(), 1*time.Second)
	defer cancel1()

	err3 := rdb.Ping(ctx1).Err()

	var res service.LinkStore

	if err3 != nil {
		log.Println("redis 连不上，先不用缓存:", err3)
		res = repo
	} else {
		cs := cache.New(repo, rdb, "shortlink:s:")
		go cs.RunFlusher(context.Background(), 5*time.Second)
		res = cs
	}

	svc := service.New(res)
	hdr := handler.New(svc)
	mx := hdr.Routes()

	go func() {
		log.Println(http.ListenAndServe("127.0.0.1:6060", nil))
	}()
	log.Println(http.ListenAndServe(cF.Addr, mx))
}
