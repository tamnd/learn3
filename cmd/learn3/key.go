package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/tamnd/learn3/crosspost"
)

// keyFile has the key that encrypts the keys of the accounts that people have on other networks. It is not in a backup, so that a stolen backup does not open these accounts.
const keyFile = "secret.key"

// secretKey reads the key, and makes it at the first time.
func secretKey(name string) ([]byte, error) {
	key, err := os.ReadFile(name)
	if errors.Is(err, fs.ErrNotExist) {
		key = make([]byte, crosspost.KeySize)
		rand.Read(key)
		f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return nil, err
		}
		_, err = f.Write(key)
		return key, errors.Join(err, f.Sync(), f.Close())
	}
	if err == nil && len(key) != crosspost.KeySize {
		return nil, fmt.Errorf("%s has %d bytes and not %d. Put the right file there, or delete it. Without the right file, people connect their accounts on other networks again", name, len(key), crosspost.KeySize)
	}
	return key, err
}
