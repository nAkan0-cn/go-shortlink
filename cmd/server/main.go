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
	dsn := os.Getenv("GO_LEARNING_DSN")
	if dsn == "" {
		err := errors.New("empty_dsn")
		log.Println(err)
	}
	db, err := openDB()
	if err != nil {
		log.Fatal(err)
	}

	repo := repository.New(db)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	err1 := repo.CreateTable(ctx)
	if err1 != nil {
		log.Fatal(err1)
	}
	svc := service.New(repo)
	hdr := handler.New(svc)
	mx := hdr.Routes()

	log.Println(http.ListenAndServe("127.0.0.1:8080", mx))
}
