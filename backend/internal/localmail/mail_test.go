package localmail

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMailbox(t *testing.T) {
	dir := t.TempDir()
	send := Mailbox(dir, "http://127.0.0.1:8080")
	for range 2 {
		if err := send("anna@example.org", "личный-секрет"); err != nil {
			t.Fatal(err)
		}
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 2 {
		t.Fatalf("ожидаются два разных письма: %v %v", files, err)
	}
	for _, file := range files {
		data, err := os.ReadFile(filepath.Join(dir, file.Name()))
		if err != nil || !strings.Contains(string(data), "http://127.0.0.1:8080/player/личный-секрет") || !strings.Contains(string(data), "anna@example.org") || strings.Contains(string(data), "/manage/") {
			t.Errorf("неверное письмо: %s, %v", data, err)
		}
	}
}

func TestMailboxFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := Mailbox(path, "http://127.0.0.1:8080")("anna@example.org", "token"); err == nil {
		t.Fatal("нет ошибки при недоступном ящике")
	}
}

func TestCloseFailureDoesNotPublish(t *testing.T) {
	dir := t.TempDir()
	err := publish(dir, func(file *os.File) error {
		if _, err := file.WriteString("личная ссылка"); err != nil {
			return err
		}
		return file.Close() // subsequent Close must fail
	})
	files, readErr := os.ReadDir(dir)
	if err == nil || readErr != nil || len(files) != 0 {
		t.Fatalf("незавершённое письмо: %v, %v, %v", files, err, readErr)
	}
}
