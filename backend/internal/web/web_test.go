package web

import (
	"bytes"
	"errors"
	"github.com/aimtupsu/secret-ded-moroz/backend/internal/game"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func request(h http.Handler, method, path string, form url.Values) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
func fixture(t *testing.T) (*game.Store, http.Handler, url.Values, string) {
	t.Helper()
	key := bytes.Repeat([]byte{8}, 32)
	s, err := game.Open(filepath.Join(t.TempDir(), "game.db"), key)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	h := Handler(s, key, "http://example.com")
	w := request(h, "GET", "/", nil)
	form := url.Values{"title": {"Праздник <script>"}, "name": {"Аня"}, "email": {"anya@example.org"}}
	for _, match := range regexp.MustCompile(`type="hidden" name="([^"]+)" value="([^"]+)"`).FindAllStringSubmatch(w.Body.String(), -1) {
		form.Set(match[1], match[2])
	}
	path := "/manage/" + form.Get("token")
	if w.Code != 200 || form.Get("token") == "" || !strings.Contains(w.Body.String(), "http://example.com"+path) {
		t.Fatal("форма не выдала ссылку управления")
	}
	return s, h, form, path
}

func TestLostResponse(t *testing.T) {
	s, h, form, path := fixture(t)
	if request(h, "GET", path, nil).Code != 404 {
		t.Fatal("право активно до создания")
	}
	request(h, "POST", "/games", form) // the browser never receives this response
	w := request(h, "GET", path, nil)
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Referrer-Policy") != "no-referrer" || !strings.Contains(w.Body.String(), "Аня") || strings.Contains(w.Body.String(), "anya@") || strings.Contains(w.Body.String(), "<script>") {
		t.Fatal(w.Code, w.Body.String())
	}
	again := request(h, "POST", "/games", form)
	if again.Code != 303 || again.Header().Get("Location") != path {
		t.Fatal("повтор не открыл ту же игру")
	}
	form.Set("title", "Другая")
	if request(h, "POST", "/games", form).Code != 409 {
		t.Fatal("повтор с другими данными")
	}
	var personal string
	if ok, err := s.Deliver(func(_, token string) error { personal = token; return nil }); !ok || err != nil {
		t.Fatal(err)
	}
	if ok, err := s.Deliver(nil); ok || err != nil {
		t.Fatal("второе письмо", err)
	}
	player := request(h, "GET", "/player/"+personal, nil)
	if player.Code != 200 || strings.Contains(player.Body.String(), path) || strings.Contains(player.Body.String(), "anya@") {
		t.Fatal("права игрока")
	}
	if request(h, "GET", "/manage/"+personal, nil).Code != 404 || request(h, "POST", "/manage/"+personal+"/retry", url.Values{"attempt": {"1"}}).Code != 404 {
		t.Fatal("повышение прав")
	}
}

func TestInvalidForm(t *testing.T) {
	s, h, form, path := fixture(t)
	for k, bad := range map[string]string{"title": "  ", "name": "", "email": "bad", "budget": "-1", "date": "2026-02-30", "token": game.Token()} {
		old := form.Get(k)
		form.Set(k, bad)
		w := request(h, "POST", "/games", form)
		if w.Code != 400 && w.Code != 403 {
			t.Fatalf("%s: %d", k, w.Code)
		}
		form.Set(k, old)
	}
	if request(h, "GET", path, nil).Code != 404 {
		t.Fatal("ошибка создала игру")
	}
	if ok, err := s.Deliver(nil); ok || err != nil {
		t.Fatal("письмо при отказе", err)
	}
	r := httptest.NewRequest("POST", "/games", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Origin", "https://other.example")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal("принят сторонний запрос", w.Code)
	}
}

func TestRetry(t *testing.T) {
	s, h, form, path := fixture(t)
	form.Set("budget", "2000")
	form.Set("date", "2027-01-02")
	if w := request(h, "POST", "/games", form); w.Code != 303 {
		t.Fatal(w.Code)
	}
	if ok, err := s.Deliver(func(_, _ string) error { return errors.New("отказ") }); !ok || err != nil {
		t.Fatal(err)
	}
	w := request(h, "GET", path, nil)
	for _, want := range []string{"2000", "2027-01-02", "Повторить отправку"} {
		if !strings.Contains(w.Body.String(), want) {
			t.Error(want)
		}
	}
	if request(h, "POST", path+"/retry", url.Values{"attempt": {"1"}}).Code != 303 {
		t.Fatal("повтор не принят")
	}
	if ok, err := s.Deliver(func(_, _ string) error { return nil }); !ok || err != nil {
		t.Fatal("задание не отправлено")
	}
}

func TestWrongHost(t *testing.T) {
	_, h, _, _ := fixture(t)
	r := httptest.NewRequest("GET", "http://attacker.invalid/", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal("чужой Host принят")
	}
}

func TestUncertainDeliveryRequiresConfirmation(t *testing.T) {
	s, h, form, path := fixture(t)
	if request(h, "POST", "/games", form).Code != 303 {
		t.Fatal("создание")
	}
	// Stop the sender between claim and recording its delivery result.
	stopped := errors.New("остановка отправителя")
	func() {
		defer func() {
			if recover() != stopped {
				t.Fatal("попытка не прервана")
			}
		}()
		s.Deliver(func(_, _ string) error { panic(stopped) })
	}()
	if err := s.Recover(); err != nil {
		t.Fatal(err)
	}
	w := request(h, "GET", path, nil)
	if !strings.Contains(w.Body.String(), "дубликат") || !strings.Contains(w.Body.String(), `name="confirm"`) {
		t.Fatal("нет предупреждения")
	}
	retry := url.Values{"attempt": {"1"}}
	if request(h, "POST", path+"/retry", retry).Code != 409 {
		t.Fatal("повтор без подтверждения")
	}
	retry.Set("confirm", "yes")
	if request(h, "POST", path+"/retry", retry).Code != 303 {
		t.Fatal("подтверждённый повтор не принят")
	}
}
