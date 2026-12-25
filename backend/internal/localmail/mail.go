// Package localmail delivers test messages to a private directory, never to a network.
package localmail

import (
	"fmt"
	"os"
)

func Mailbox(dir, baseURL string) func(address, token string) error {
	return func(address, token string) error {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
		file, err := os.CreateTemp(dir, "letter-*.txt")
		if err != nil {
			return err
		}
		_, writeErr := fmt.Fprintf(file, "Кому: %s\nТема: Ваша личная ссылка игрока\n\nОткройте свою игру по ссылке:\n%s/player/%s\n\nСохраните ссылку в тайне. Она даёт доступ к вашей странице.\n", address, baseURL, token)
		closeErr := file.Close()
		if writeErr != nil {
			return writeErr
		}
		return closeErr
	}
}
