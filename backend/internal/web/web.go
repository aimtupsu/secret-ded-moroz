package web

import (
	"crypto/hmac"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"errors"
	"html/template"
	"net/http"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/aimtupsu/secret-ded-moroz/backend/internal/game"
)

//go:embed page.html style.css
var assets embed.FS

var page = template.Must(template.ParseFS(assets, "page.html"))

type model struct {
	Mode, Base, Token, Proof, Problem string
	Draft                             game.Draft
	game.Management
}

func render(w http.ResponseWriter, code int, v model) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(code)
	if err := page.Execute(w, v); err != nil {
		panic(http.ErrAbortHandler)
	}
}

func failure(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, game.ErrDenied):
		render(w, 404, model{Problem: "Ссылка ещё не активна или недействительна."})
	case errors.Is(err, game.ErrConflict):
		render(w, 409, model{Problem: "Данные изменились. Откройте сохранённую ссылку управления и проверьте игру."})
	default:
		render(w, 500, model{Problem: "Не удалось выполнить запрос. Проверьте игру по сохранённой ссылке."})
	}
}

func parse(f url.Values) (game.Draft, string) {
	field := func(name string) string { return strings.TrimSpace(f.Get(name)) }
	d := game.Draft{Title: field("title"), Name: field("name"), Email: field("email"), Date: field("date"), Budget: field("budget")}
	if d.Title == "" || d.Name == "" {
		return d, "Заполните название игры и своё имя."
	}
	addr, err := mail.ParseAddress(d.Email)
	if err != nil || addr.Address != d.Email || strings.ContainsAny(d.Email, "\r\n") {
		return d, "Проверьте адрес электронной почты."
	}
	if d.Budget != "" {
		if _, err := strconv.ParseUint(d.Budget, 10, 64); err != nil {
			return d, "Укажите бюджет целым числом рублей."
		}
	}
	if d.Date != "" {
		if _, err := time.Parse(time.DateOnly, d.Date); err != nil {
			return d, "Проверьте дату обмена."
		}
	}
	return d, ""
}

func Handler(store *game.Store, key []byte, base string) http.Handler {
	origin, err := url.Parse(base)
	if err != nil {
		panic(err)
	}
	sign := func(token string) string {
		mac := hmac.New(sha256.New, key)
		mac.Write([]byte("create:" + token))
		return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /style.css", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		data, _ := assets.ReadFile("style.css")
		w.Write(data)
	})
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		token := game.Token()
		render(w, 200, model{Mode: "form", Base: base, Token: token, Proof: sign(token)})
	})
	mux.HandleFunc("POST /games", func(w http.ResponseWriter, r *http.Request) {
		token := r.PostForm.Get("token")
		proof := r.PostForm.Get("proof")
		if !hmac.Equal([]byte(proof), []byte(sign(token))) {
			http.Error(w, "Форма недействительна.", 403)
			return
		}
		d, problem := parse(r.PostForm)
		if problem != "" {
			render(w, 400, model{Mode: "form", Base: base, Token: token, Proof: proof, Draft: d, Problem: problem})
			return
		}
		if err := store.Create(token, d); err != nil {
			failure(w, err)
			return
		}
		http.Redirect(w, r, "/manage/"+token, 303)
	})
	mux.HandleFunc("GET /manage/{token}", func(w http.ResponseWriter, r *http.Request) {
		token := r.PathValue("token")
		v, err := store.Manage(token)
		if err != nil {
			failure(w, err)
			return
		}
		render(w, 200, model{Mode: "manage", Token: token, Management: v})
	})
	mux.HandleFunc("GET /player/{token}", func(w http.ResponseWriter, r *http.Request) {
		v, err := store.Player(r.PathValue("token"))
		if err != nil {
			failure(w, err)
			return
		}
		render(w, 200, model{Mode: "player", Management: game.Management{Page: v}})
	})
	mux.HandleFunc("POST /manage/{token}/retry", func(w http.ResponseWriter, r *http.Request) {
		token := r.PathValue("token")
		attempt, err := strconv.ParseInt(r.PostForm.Get("attempt"), 10, 64)
		if err != nil {
			http.Error(w, "Не указана попытка отправки.", 400)
			return
		}
		if err := store.Retry(token, attempt, r.PostForm.Get("confirm") == "yes"); err != nil {
			failure(w, err)
			return
		}
		http.Redirect(w, r, "/manage/"+token, 303)
	})
	protect := http.NewCrossOriginProtection()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Host != origin.Host || protect.Check(r) != nil {
			http.Error(w, "Доступ запрещён.", 403)
			return
		}
		if r.Method == "POST" {
			r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
			if err := r.ParseForm(); err != nil {
				http.Error(w, "Проверьте размер и формат данных.", 400)
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
}
