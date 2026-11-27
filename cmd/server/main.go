// 开始时间 2026.11.27.21:10
// 结束时间 2026.11.27.21:21
package main

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/nAkan0-cn/go-shortlink/internal/handler"
	"github.com/nAkan0-cn/go-shortlink/internal/repository"
	"github.com/nAkan0-cn/go-shortlink/internal/service"
)

func openDB() (*sql.DB, error) {
	dsn := os.Getenv("GO_LEARNING_DSN")
	if dsn == "" {
		err := errors.New("empty_dsn")
		return nil, err
	}

	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	err1 := db.PingContext(ctx)
	if err1 != nil {
		db.Close()
		return nil, err1
	}
	return db, nil
}

func main() {
	db, err := openDB()
	if err != nil {
		log.Fatal(err)
	}

	repo := repository.NewLinkRepo(db)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err1 := repo.CreateTable(ctx)
	if err1 != nil {
		log.Fatal(err1)
	}
	svc := service.NewLinkService(repo)
	h := handler.New(svc)
	log.Println("listening on 127.0.0.1:8080")
	log.Fatal(http.ListenAndServe("127.0.0.1:8080", h.Routes()))
}
