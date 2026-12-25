package game

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Recover runs once before the single local sender starts.
func (s *Store) Recover() error {
	_, err := s.db.Exec("UPDATE mail SET status='unknown' WHERE status='sending'")
	return err
}

func (s *Store) Retry(manager string, attempt int64, confirmed bool) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id, player int64
	var status string
	err = tx.QueryRow(`SELECT m.id,p.id,m.status FROM games g JOIN players p ON p.game=g.id AND p.organizer=1
 JOIN mail m ON m.player=p.id WHERE g.manager=? ORDER BY m.id DESC LIMIT 1`, digest(manager)).Scan(&id, &player, &status)
	if err != nil {
		return accessError(err)
	}
	if id != attempt || !(status == "failed" || (status == "unknown" && confirmed)) {
		return ErrConflict
	}
	if _, err = tx.Exec("INSERT INTO mail(player) VALUES(?)", player); err != nil {
		return err
	}
	return tx.Commit()
}

type Send func(email, token string) error

func (s *Store) Deliver(send Send) (bool, error) {
	var id int64
	var address string
	var sealed, hash []byte
	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	err = tx.QueryRow(`SELECT m.id,p.email,p.sealed,p.secret FROM mail m JOIN players p ON p.id=m.player
 WHERE m.status='queued' ORDER BY m.id LIMIT 1`).Scan(&id, &address, &sealed, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if _, err = tx.Exec("UPDATE mail SET status='sending' WHERE id=?", id); err != nil {
		return false, err
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}

	// No database lock is held across delivery.
	personal, err := s.box.Open(nil, nil, sealed, hash)
	status := "failed"
	if err == nil && send(address, string(personal)) == nil {
		status = "sent"
	}
	_, err = s.db.Exec("UPDATE mail SET status=? WHERE id=?", status, id)
	return true, err
}

func (s *Store) RunSender(ctx context.Context, send Send) error {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			if _, err := s.Deliver(send); err != nil {
				return err
			}
		}
	}
}
