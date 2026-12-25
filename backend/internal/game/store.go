// Package game owns the rights, creation and mail queue of a local game.
package game

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"net/url"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

var (
	ErrConflict = errors.New("outdated request")
	ErrDenied   = errors.New("invalid access link")
)

type Draft struct{ Title, Name, Email, Budget, Date string }
type Page struct{ Title, Name, Budget, Date string }
type Management struct {
	Page
	Status  string
	Attempt int64
}

type Store struct {
	db  *sql.DB
	box cipher.AEAD
}

func Open(path string, key []byte) (*Store, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	box, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	u := url.URL{Scheme: "file", Path: path, RawQuery: "_txlock=immediate&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`
 CREATE TABLE IF NOT EXISTS games (
 id INTEGER PRIMARY KEY, manager BLOB NOT NULL UNIQUE,
 title TEXT NOT NULL, budget TEXT NOT NULL, exchange_date TEXT NOT NULL,
 state TEXT NOT NULL DEFAULT 'collecting'
 );
 CREATE TABLE IF NOT EXISTS players (
 id INTEGER PRIMARY KEY, game INTEGER NOT NULL REFERENCES games,
 name TEXT NOT NULL, email TEXT NOT NULL, organizer INTEGER NOT NULL,
 secret BLOB NOT NULL UNIQUE, sealed BLOB NOT NULL,
 UNIQUE(game,name), UNIQUE(game,email)
 );
 CREATE TABLE IF NOT EXISTS mail (
 id INTEGER PRIMARY KEY, player INTEGER NOT NULL REFERENCES players,
 status TEXT NOT NULL DEFAULT 'queued' CHECK(status IN ('queued','sending','sent','failed','unknown'))
 );
 CREATE INDEX IF NOT EXISTS mail_player ON mail(player,id);
 CREATE INDEX IF NOT EXISTS mail_queue ON mail(status,id);`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db, box}, nil
}

func (s *Store) Close() error { return s.db.Close() }

func Token() string {
	var raw [32]byte
	rand.Read(raw[:])
	return base64.RawURLEncoding.EncodeToString(raw[:])
}

func digest(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// Create uses the pre-issued management secret as the identity of this form.
func (s *Store) Create(token string, d Draft) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var old Draft
	err = tx.QueryRow(`SELECT title,name,email,budget,exchange_date FROM games g
 JOIN players p ON p.game=g.id AND p.organizer=1 WHERE g.manager=?`, digest(token)).
		Scan(&old.Title, &old.Name, &old.Email, &old.Budget, &old.Date)
	if err == nil {
		if d != old {
			return ErrConflict
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	var gameID, playerID int64
	err = tx.QueryRow("INSERT INTO games(manager,title,budget,exchange_date) VALUES(?,?,?,?) RETURNING id", digest(token), d.Title, d.Budget, d.Date).Scan(&gameID)
	if err != nil {
		return err
	}
	personal := Token()
	hash := digest(personal)
	sealed := s.box.Seal(nil, nil, []byte(personal), hash)
	err = tx.QueryRow(`INSERT INTO players(game,name,email,organizer,secret,sealed)
 VALUES(?,?,?,1,?,?) RETURNING id`, gameID, d.Name, d.Email, hash, sealed).Scan(&playerID)
	if err != nil {
		return err
	}
	if _, err = tx.Exec("INSERT INTO mail(player) VALUES(?)", playerID); err != nil {
		return err
	}
	return tx.Commit()
}

func accessError(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrDenied
	}
	return err
}

func (s *Store) Manage(token string) (Management, error) {
	var v Management
	err := s.db.QueryRow(`SELECT title,name,budget,exchange_date,m.status,m.id FROM games g
 JOIN players p ON p.game=g.id AND p.organizer=1 JOIN mail m ON m.player=p.id
 WHERE g.manager=? ORDER BY m.id DESC LIMIT 1`, digest(token)).Scan(&v.Title, &v.Name, &v.Budget, &v.Date, &v.Status, &v.Attempt)
	return v, accessError(err)
}

func (s *Store) Player(token string) (Page, error) {
	var v Page
	err := s.db.QueryRow(`SELECT title,name,budget,exchange_date FROM games g
 JOIN players p ON p.game=g.id WHERE p.secret=?`, digest(token)).Scan(&v.Title, &v.Name, &v.Budget, &v.Date)
	return v, accessError(err)
}
