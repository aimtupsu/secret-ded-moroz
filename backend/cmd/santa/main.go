package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/aimtupsu/secret-ded-moroz/backend/internal/game"
	"github.com/aimtupsu/secret-ded-moroz/backend/internal/localmail"
	"github.com/aimtupsu/secret-ded-moroz/backend/internal/web"
)

func loadKey(path, db string) ([]byte, error) {
	key, err := os.ReadFile(path)
	if err == nil {
		if len(key) != 32 {
			return nil, errors.New("повреждён локальный ключ")
		}
		return key, nil
	}
	if !os.IsNotExist(err) {
		return nil, err
	}
	if _, err := os.Stat(db); !os.IsNotExist(err) {
		return nil, errors.New("для существующей БД нужен исходный локальный ключ")
	}
	key = make([]byte, 32)
	rand.Read(key)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, err
	}
	_, err = f.Write(key)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return key, err
}

func run() error {
	const addr = "127.0.0.1:8080"
	const base = "http://" + addr
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	defer listener.Close()
	const dir = ".local"
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	db := filepath.Join(dir, "game.db")
	key, err := loadKey(filepath.Join(dir, "secret.key"), db)
	if err != nil {
		return err
	}
	derive := func(label string) []byte {
		h := hmac.New(sha256.New, key)
		h.Write([]byte(label))
		return h.Sum(nil)
	}
	s, err := game.Open(db, derive("mail"))
	if err != nil {
		return err
	}
	defer s.Close()
	if err := s.Recover(); err != nil {
		return err
	}
	server := &http.Server{
		Handler:           web.Handler(s, derive("form"), base),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       time.Minute,
	}
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	failures := make(chan error, 2)
	go func() { failures <- s.RunSender(ctx, localmail.Mailbox(filepath.Join(dir, "mail"), base)) }()
	fmt.Println("Игра:", base, "  Тестовые письма: .local/mail/")
	go func() { failures <- server.Serve(listener) }()
	return <-failures
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
