package game

import (
	"bytes"
	"errors"
	"path/filepath"
	"sync"
	"testing"
)

var draft = Draft{Title: "Ёлка", Name: "Анна", Email: "anna@example.org"}

func setup(t *testing.T) (*Store, string, []byte) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	key := bytes.Repeat([]byte{9}, 32)
	s, err := Open(path, key)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, path, key
}

func count(t *testing.T, s *Store, table string, want int) {
	t.Helper()
	var n int
	if err := s.db.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil || n != want {
		t.Fatalf("%s: %d вместо %d, %v", table, n, want, err)
	}
}

func TestCreateAtomic(t *testing.T) {
	s, _, _ := setup(t)
	if _, err := s.db.Exec("CREATE TRIGGER stop BEFORE INSERT ON mail BEGIN SELECT RAISE(ABORT, 'fail'); END"); err != nil {
		t.Fatal(err)
	}
	if err := s.Create(Token(), draft); err == nil {
		t.Fatal("ожидался отказ")
	}
	for _, table := range []string{"games", "players", "mail"} {
		count(t, s, table, 0)
	}
}

func TestSameForm(t *testing.T) {
	s, path, key := setup(t)
	other, err := Open(path, key)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	token := Token()
	var wg sync.WaitGroup
	for _, store := range []*Store{s, other} {
		wg.Go(func() {
			if err := store.Create(token, draft); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	changed := draft
	changed.Name = "Борис"
	if !errors.Is(s.Create(token, changed), ErrConflict) {
		t.Fatal("изменённая форма принята повторно")
	}
	for _, table := range []string{"games", "players", "mail"} {
		count(t, s, table, 1)
	}
}

func TestDeliveryAndRights(t *testing.T) {
	s, path, key := setup(t)
	token := Token()
	if err := s.Create(token, draft); err != nil {
		t.Fatal(err)
	}
	view, err := s.Manage(token)
	if err != nil || view.Name != "Анна" || view.Status != "queued" {
		t.Fatalf("%+v %v", view, err)
	}
	if _, err = s.Player(token); !errors.Is(err, ErrDenied) {
		t.Fatal("управление открыло личную страницу")
	}
	s.Close()
	reopened, err := Open(path, key)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	var personal string
	ok, err := reopened.Deliver(func(address, link string) error {
		if address != "anna@example.org" || link == token || link == "" {
			t.Fatal("неверный адрес или секрет")
		}
		personal = link
		if state, e := reopened.Manage(token); e != nil || state.Status != "sending" {
			t.Fatal("нет доступа во время отправки")
		}
		return nil
	})
	if !ok || err != nil {
		t.Fatal(ok, err)
	}
	if _, err = reopened.Manage(personal); !errors.Is(err, ErrDenied) {
		t.Fatal("личная ссылка открыла управление")
	}
	if err = reopened.Retry(personal, 1, true); !errors.Is(err, ErrDenied) {
		t.Fatal("личная ссылка разрешила повтор")
	}
	if p, err := reopened.Player(personal); err != nil || p.Title != "Ёлка" {
		t.Fatal(p, err)
	}
	if v, err := reopened.Manage(token); err != nil || v.Status != "sent" {
		t.Fatal(v, err)
	}
	var sealed, hash []byte
	if err := reopened.db.QueryRow("SELECT sealed, secret FROM players").Scan(&sealed, &hash); err != nil || bytes.Contains(sealed, []byte(personal)) || bytes.Contains(hash, []byte(personal)) {
		t.Fatal("открытый секрет или ошибка чтения", err)
	}
}

func TestManualRetry(t *testing.T) {
	s, _, _ := setup(t)
	token := Token()
	if err := s.Create(token, draft); err != nil {
		t.Fatal(err)
	}
	var first string
	if ok, err := s.Deliver(func(_, link string) error { first = link; return errors.New("отказ") }); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if ok, err := s.Deliver(nil); ok || err != nil {
		t.Fatal("автоматический повтор", err)
	}
	v, err := s.Manage(token)
	if err != nil || v.Status != "failed" {
		t.Fatal(v, err)
	}
	if err := s.Retry(token, v.Attempt, false); err != nil {
		t.Fatal(err)
	}
	if err := s.Retry(token, v.Attempt, false); !errors.Is(err, ErrConflict) {
		t.Fatal("повтор устаревшей команды")
	}
	if _, err := s.db.Exec("UPDATE mail SET status='sending' WHERE status='queued'"); err != nil {
		t.Fatal(err)
	}
	if err := s.Recover(); err != nil {
		t.Fatal(err)
	}
	v, err = s.Manage(token)
	if err != nil || v.Status != "unknown" {
		t.Fatal(v, err)
	}
	if err := s.Retry(token, v.Attempt, false); !errors.Is(err, ErrConflict) {
		t.Fatal("нет подтверждения дубликата")
	}
	if ok, err := s.Deliver(nil); ok || err != nil {
		t.Fatal("повтор без предупреждения", err)
	}
	if err := s.Retry(token, v.Attempt, true); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.Deliver(func(_, link string) error {
		if link != first {
			t.Fatal("изменилась ссылка")
		}
		return nil
	}); !ok || err != nil {
		t.Fatal(ok, err)
	}
	count(t, s, "mail", 3)
}
