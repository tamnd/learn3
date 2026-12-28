package webpush

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"slices"
)

const (
	saltLen   = 16
	pointLen  = 65                         // an uncompressed point of P-256
	headerLen = saltLen + 4 + 1 + pointLen // salt, record size, length of the key, key
	tagLen    = 16                         // of AES-GCM
	record    = 4096
)

// encrypt returns the body of a request, as RFC 8291 says, in one record of the coding aes128gcm (RFC 8188).
func encrypt(text []byte, to *ecdh.PublicKey, auth []byte) ([]byte, error) {
	from, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	salt := make([]byte, saltLen)
	_, _ = rand.Read(salt) // it never gives an error
	return seal(text, to, auth, from, salt)
}

// seal is encrypt with a given key and salt. Each message needs new ones.
func seal(text []byte, to *ecdh.PublicKey, auth []byte, from *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	if len(text) > MaxBody {
		return nil, fmt.Errorf("webpush: a message has at most %d bytes, and this one has %d", MaxBody, len(text))
	}
	shared, err := from.ECDH(to)
	if err != nil {
		return nil, err
	}
	info := slices.Concat([]byte("WebPush: info\x00"), to.Bytes(), from.PublicKey().Bytes())
	secret, err := hkdf.Key(sha256.New, shared, auth, string(info), 32)
	if err != nil {
		return nil, err
	}
	key, err := hkdf.Key(sha256.New, secret, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, secret, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, headerLen+len(text)+1+tagLen)
	out = append(out, salt...)
	out = binary.BigEndian.AppendUint32(out, record)
	out = append(out, pointLen)
	out = append(out, from.PublicKey().Bytes()...)
	// The byte 2 says that this is the last record.
	return gcm.Seal(out, nonce, append(slices.Clone(text), 2), nil), nil
}
