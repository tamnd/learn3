package crosspost

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"

	"github.com/tamnd/learn3/errs"
)

// KeySize is the number of bytes in Options.Key.
const KeySize = 32

// seal encrypts short texts with AES-256-GCM.
type seal struct{ cipher.AEAD }

func newSeal(key []byte) (seal, error) {
	if len(key) != KeySize {
		return seal{}, errs.New(errs.Internal, "crosspost: the key must have %d bytes", KeySize)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return seal{}, err
	}
	box, err := cipher.NewGCMWithRandomNonce(block)
	return seal{box}, err
}

// close encrypts a text. The name of the place is not in the result, but open needs the same one.
func (s seal) close(text, place string) (string, error) {
	if text == "" {
		return "", errors.New("crosspost: there is no key to encrypt")
	}
	return base64.RawStdEncoding.EncodeToString(s.Seal(nil, nil, []byte(text), []byte(place))), nil
}

func (s seal) open(text, place string) (string, error) {
	data, err := base64.RawStdEncoding.DecodeString(text)
	if err != nil {
		return "", err
	}
	out, err := s.Open(nil, nil, data, []byte(place))
	return string(out), err
}

// word returns a word that nobody can guess.
func word() string { return rand.Text() + rand.Text() }
