// Package webpush sends messages to browsers with Web Push.
//
// A browser that agrees to get messages gives the site a Subscription: an address at the push service of the browser maker, and the keys of the browser. The site encrypts each message for that browser (RFC 8291), signs the request with its own Key (RFC 8292) and sends it to the address (RFC 8030). The push service cannot read the message.
//
// A Sender has one method. Client is a Sender that sends at once, and Queue puts messages in a line in front of another Sender.
package webpush

import (
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var b64 = base64.RawURLEncoding

// Key is the key of a site. The browser takes messages only from the site whose key it got when the person agreed, so a site keeps one key for all time.
type Key struct{ key *ecdsa.PrivateKey }

// NewKey makes a key.
func NewKey() (Key, error) {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	return Key{k}, err
}

// ParseKey reads what Secret returned.
func ParseKey(secret string) (Key, error) {
	b, err := b64.DecodeString(secret)
	if err != nil {
		return Key{}, errors.New("webpush: the key is not base64url")
	}
	k, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), b)
	if err != nil {
		return Key{}, errors.New("webpush: this is not a key of the curve P-256")
	}
	return Key{k}, nil
}

// Secret returns the key as text, for the place where the site keeps it. Nobody else may see it.
func (k Key) Secret() string {
	b, err := k.key.Bytes()
	if err != nil {
		panic(err) // a Key is always a key of the curve P-256
	}
	return b64.EncodeToString(b)
}

// Public returns the public part, which a page gives to pushManager.subscribe as applicationServerKey.
func (k Key) Public() string {
	b, err := k.key.PublicKey.Bytes()
	if err != nil {
		panic(err)
	}
	return b64.EncodeToString(b)
}

// String returns the public part, so that a log cannot show the secret by accident.
func (k Key) String() string { return k.Public() }

// signs is how long a signature is good. A push service takes at most 24 hours, and the clocks can differ.
const signs = 12 * time.Hour

// header returns the value of Authorization for a request to a push service. The subject is an address where the maker of the browser can find the people of the site, or empty.
func (k Key) header(endpoint *url.URL, subject string, now time.Time) (string, error) {
	claims, err := json.Marshal(struct {
		Aud string `json:"aud"`
		Exp int64  `json:"exp"`
		Sub string `json:"sub,omitempty"`
	}{endpoint.Scheme + "://" + endpoint.Host, now.Add(signs).Unix(), subject})
	if err != nil {
		return "", err
	}
	text := b64.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`)) + "." + b64.EncodeToString(claims)
	sum := sha256.Sum256([]byte(text))
	r, s, err := ecdsa.Sign(rand.Reader, k.key, sum[:])
	if err != nil {
		return "", err
	}
	// A JWT has the two numbers one after the other, and not in ASN.1.
	var sig [64]byte
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return "vapid t=" + text + "." + b64.EncodeToString(sig[:]) + ", k=" + k.Public(), nil
}

// Subscription is what pushManager.subscribe gives in a browser. Who has it cannot send to the browser without the key of the site, but it says which browser it is, so it belongs in no log.
type Subscription struct {
	Endpoint string `json:"endpoint"`
	P256dh   string `json:"p256dh"` // the public key of the browser
	Auth     string `json:"auth"`   // a secret that the browser made
}

// maxEndpoint is longer than all addresses that browsers give today.
const maxEndpoint = 1000

// services has the start of an address at each push service that browsers use: the one of Google for Chrome and the browsers that are built like it, Mozilla for Firefox, Apple for Safari, and Microsoft for Edge on Windows. Apple and Microsoft use more than one host, and say that a server must take all names below these two. A person can write any address in the place of the one of their browser, so the site sends to no other host.
var services = regexp.MustCompile(`^https://(fcm\.googleapis\.com|updates\.push\.services\.mozilla\.com|([a-z0-9-]+\.)+(push\.apple|notify\.windows)\.com)/`)

// ErrService says that the address of a subscription is not one of a push service that this package knows.
var ErrService = errors.New("webpush: the address is not one of a known push service")

// Check says whether the site can send to this subscription. It does not ask the push service.
func (s Subscription) Check() error {
	if _, _, _, err := s.parse(); err != nil {
		return err
	}
	if !services.MatchString(s.Endpoint) {
		return ErrService
	}
	return nil
}

func (s Subscription) parse() (to *url.URL, key *ecdh.PublicKey, auth []byte, err error) {
	to, err = url.Parse(s.Endpoint)
	if err != nil || len(s.Endpoint) > maxEndpoint || to.Scheme != "https" || to.Hostname() == "" || to.Port() != "" || to.User != nil || to.Fragment != "" {
		return nil, nil, nil, errors.New("webpush: the endpoint is not an https address")
	}
	b, err := decode(s.P256dh)
	if err == nil {
		key, err = ecdh.P256().NewPublicKey(b)
	}
	if err != nil {
		return nil, nil, nil, errors.New("webpush: p256dh is not a public key")
	}
	if auth, err = decode(s.Auth); err != nil || len(auth) != 16 {
		return nil, nil, nil, errors.New("webpush: auth does not have 16 bytes")
	}
	return to, key, auth, nil
}

// decode reads base64url. Some browsers of the first years add the sign "=" at the end.
func decode(s string) ([]byte, error) { return b64.DecodeString(strings.TrimRight(s, "=")) }

// MaxBody is how many bytes the body of a message can have. Each push service must take a request of 4096 bytes, and the encryption needs 103 of them.
const MaxBody = 4096 - headerLen - 1 - tagLen

// Message is one message to one browser.
type Message struct {
	Key  Key
	To   Subscription
	Body []byte

	// TTL is how long the push service keeps the message for a browser that is not there.
	TTL time.Duration

	// Topic joins messages. When a browser was not there, it gets only the last message of a topic. The push service does not see this text. It can be empty.
	Topic string

	// Gone is called by Queue when the subscription ended, so that the site can forget it. It can be nil.
	Gone func()
}

// ErrGone says that the person or the browser ended the subscription. There is no use in sending to it again.
var ErrGone = errors.New("webpush: this subscription ended")

// StatusError is an answer of a push service that is not a success.
type StatusError struct {
	Code  int
	After time.Duration // how long the push service asks to wait, or zero
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("webpush: the push service answered with the status %d", e.Code)
}

// again says whether the same message can have success later.
func (e *StatusError) again() bool { return e.Code == 429 || e.Code >= 500 }
