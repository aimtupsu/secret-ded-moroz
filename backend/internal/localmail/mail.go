// Package localmail delivers test messages to a private directory, never to a network.
package localmail

import (
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
)

func Mailbox(dir, baseURL string) func(address, token string) error {
	return func(address, token string) error {
		return publish(dir, func(file *os.File) error {
			_, err := fmt.Fprintf(file, "Кому: %s\nТема: Ваша личная ссылка игрока\n\nОткройте свою игру по ссылке:\n%s/player/%s\n\nСохраните ссылку в тайне. Она даёт доступ к вашей странице.\n", address, baseURL, token)
			return err
		})
	}
}

func publish(dir string, write func(*os.File) error) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".pending-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	writeErr := write(file)
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), filepath.Join(dir, "letter-"+rand.Text()+".txt"))
}
