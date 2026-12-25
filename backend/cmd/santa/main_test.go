package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestKeySurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "secret.key")
	db := filepath.Join(dir, "game.db")
	key, err := loadKey(path, db)
	if err != nil || len(key) != 32 {
		t.Fatal("key", err)
	}
	if err := os.WriteFile(db, nil, 0600); err != nil {
		t.Fatal(err)
	}
	again, err := loadKey(path, db)
	if err != nil || !bytes.Equal(key, again) {
		t.Fatal("изменился ключ", err)
	}
	if _, err := loadKey(filepath.Join(dir, "missing.key"), db); err == nil {
		t.Fatal("потерянный ключ подменён")
	}
	if err := os.WriteFile(path, []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadKey(path, db); err == nil {
		t.Fatal("принят повреждённый ключ")
	}
}
