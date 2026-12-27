// Package keytest is a device with a passkey for tests. It does what a phone and its browser do for navigator.credentials, without a screen.
package keytest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json/v2"
	"net/url"
	"testing"

	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
	"github.com/go-webauthn/webauthn/protocol/webauthncose"
)

// Device keeps one passkey.
type Device struct {
	Origin string // the site that the browser shows, as https://learn.example
	Uses   uint32 // how often the device signed, which the site compares

	// Lazy signs without a finger, a face or a PIN.
	Lazy bool

	t      testing.TB
	key    *ecdsa.PrivateKey
	id     []byte
	person string
}

// New returns a device that is on a site.
func New(t testing.TB, origin string) *Device {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	d := &Device{Origin: origin, t: t, key: key, id: make([]byte, 16)}
	if _, err := rand.Read(d.id); err != nil {
		t.Fatal(err)
	}
	return d
}

// Copy returns a second device with the same passkey, as a thief has it.
func (d *Device) Copy() *Device {
	c := *d
	return &c
}

// request has the parts of the options that a device reads.
type request struct {
	Challenge string `json:"challenge"`
	User      struct {
		ID string `json:"id"`
	} `json:"user"`
}

type answer struct {
	ID       string            `json:"id"`
	RawID    string            `json:"rawId"`
	Type     string            `json:"type"`
	Response map[string]string `json:"response"`
}

// Make makes the passkey. It takes the options of the site and returns the credential, both as JSON.
func (d *Device) Make(options []byte) []byte {
	d.t.Helper()
	r := d.read(options)
	d.person = r.User.ID
	pub, err := d.key.PublicKey.Bytes() // 4, X and Y
	if err != nil {
		d.t.Fatal(err)
	}
	cose, err := webauthncbor.Marshal(webauthncose.EC2PublicKeyData{
		PublicKeyData: webauthncose.PublicKeyData{KeyType: int64(webauthncose.EllipticKey), Algorithm: int64(webauthncose.AlgES256)},
		Curve:         int64(webauthncose.P256), XCoord: pub[1:33], YCoord: pub[33:],
	})
	if err != nil {
		d.t.Fatal(err)
	}
	data := d.data(0x40)                     // the passkey comes after
	data = append(data, make([]byte, 16)...) // no name of the kind of device
	data = binary.BigEndian.AppendUint16(data, uint16(len(d.id)))
	data = append(append(data, d.id...), cose...)
	object, err := webauthncbor.Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": data})
	if err != nil {
		d.t.Fatal(err)
	}
	return d.answer(map[string]string{"clientDataJSON": text(d.client("webauthn.create", r)), "attestationObject": text(object)})
}

// SignIn signs in with the passkey. It takes the options of the site and returns the credential, both as JSON.
func (d *Device) SignIn(options []byte) []byte {
	d.t.Helper()
	d.Uses++
	data, client := d.data(0), d.client("webauthn.get", d.read(options))
	hash := sha256.Sum256(client)
	hash = sha256.Sum256(append(data[:len(data):len(data)], hash[:]...))
	sign, err := ecdsa.SignASN1(rand.Reader, d.key, hash[:])
	if err != nil {
		d.t.Fatal(err)
	}
	return d.answer(map[string]string{"clientDataJSON": text(client), "authenticatorData": text(data), "signature": text(sign), "userHandle": d.person})
}

func (d *Device) read(options []byte) (r request) {
	d.t.Helper()
	if err := json.Unmarshal(options, &r); err != nil {
		d.t.Fatal(err)
	}
	return r
}

// client is what the browser says about the page.
func (d *Device) client(kind string, r request) []byte {
	return d.json(map[string]any{"type": kind, "challenge": r.Challenge, "origin": d.Origin, "crossOrigin": false})
}

// data is what the device says about itself.
func (d *Device) data(flags byte) []byte {
	d.t.Helper()
	u, err := url.Parse(d.Origin)
	if err != nil {
		d.t.Fatal(err)
	}
	flags |= 1 // somebody touched it
	if !d.Lazy {
		flags |= 4
	}
	site := sha256.Sum256([]byte(u.Hostname()))
	return binary.BigEndian.AppendUint32(append(site[:], flags), d.Uses)
}

func (d *Device) answer(response map[string]string) []byte {
	return d.json(answer{text(d.id), text(d.id), "public-key", response})
}

func (d *Device) json(v any) []byte {
	d.t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		d.t.Fatal(err)
	}
	return b
}

func text(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }
