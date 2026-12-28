package webpush

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func bin(t *testing.T, s string) []byte {
	t.Helper()
	b, err := b64.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestExample is the example of RFC 8291, section 5.
func TestExample(t *testing.T) {
	from, err := ecdh.P256().NewPrivateKey(bin(t, "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	sub := Subscription{"https://push.example.net/push/JzLQ3raZJfFBR0aqvOMsLrt54w4rJUsV", "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4", "BTBZMqHH6r4Tts7J_aSIgg"}
	_, key, auth, err := sub.parse()
	if err != nil {
		t.Fatal(err)
	}
	got, err := seal([]byte("When I grow up, I want to be a watermelon"), key, auth, from, bin(t, "DGv6ra1nlYgDCS1FRnbzlw"))
	if err != nil {
		t.Fatal(err)
	}
	const want = "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if b64.EncodeToString(got) != want {
		t.Errorf("got  %s\nwant %s", b64.EncodeToString(got), want)
	}
}

// browser is the other side of a subscription.
type browser struct {
	key  *ecdh.PrivateKey
	auth []byte
}

func newBrowser(t *testing.T) *browser {
	t.Helper()
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	b := &browser{k, make([]byte, 16)}
	_, _ = rand.Read(b.auth)
	return b
}

func (b *browser) at(endpoint string) Subscription {
	return Subscription{endpoint, b64.EncodeToString(b.key.PublicKey().Bytes()), b64.EncodeToString(b.auth)}
}

func (b *browser) open(t *testing.T, body []byte) string {
	t.Helper()
	if len(body) < headerLen+1+tagLen || len(body) > record {
		t.Fatalf("the body has %d bytes", len(body))
	}
	salt, point := body[:16], body[21:headerLen]
	from, err := ecdh.P256().NewPublicKey(point)
	if err != nil {
		t.Fatal(err)
	}
	shared, err := b.key.ECDH(from)
	if err != nil {
		t.Fatal(err)
	}
	derive := func(secret, salt []byte, info string, n int) []byte {
		k, err := hkdf.Key(sha256.New, secret, salt, info, n)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	secret := derive(shared, b.auth, "WebPush: info\x00"+string(b.key.PublicKey().Bytes())+string(point), 32)
	block, err := aes.NewCipher(derive(secret, salt, "Content-Encoding: aes128gcm\x00", 16))
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	text, err := gcm.Open(nil, derive(secret, salt, "Content-Encoding: nonce\x00", 12), body[headerLen:], nil)
	if err != nil {
		t.Fatal(err)
	}
	text, ok := bytes.CutSuffix(text, []byte{2})
	if !ok {
		t.Fatal("the record is not the last one")
	}
	return string(text)
}

// service starts a push service that has the address of the one of Google, and returns a client that finds it there.
func service(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	c := New("https://learn.example")
	tr := srv.Client().Transport.(*http.Transport).Clone()
	tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, srv.Listener.Addr().String())
	}
	tr.TLSClientConfig.ServerName = "example.com" // the name in the certificate of the test
	c.HTTP.Transport = tr
	return c
}

func newKey(t *testing.T) Key {
	t.Helper()
	k, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestSend(t *testing.T) {
	b, key := newBrowser(t), newKey(t)
	var got *http.Request
	var body []byte
	c := service(t, func(w http.ResponseWriter, r *http.Request) {
		got = r
		body, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusCreated)
	})
	m := Message{Key: key, To: b.at("https://fcm.googleapis.com/send/abc?x=1"), Body: []byte("lời giải đáp"), TTL: time.Hour, Topic: "answered question:1"}
	if err := c.Send(t.Context(), m); err != nil {
		t.Fatal(err)
	}
	if text := b.open(t, body); text != "lời giải đáp" {
		t.Errorf("the browser reads %q", text)
	}
	if got.Method != http.MethodPost || got.URL.RequestURI() != "/send/abc?x=1" || got.Header.Get("TTL") != "3600" || got.Header.Get("Content-Encoding") != "aes128gcm" {
		t.Errorf("the request is %s %s with %v", got.Method, got.URL, got.Header)
	}
	if topic := got.Header.Get("Topic"); len(topic) != 32 || strings.Contains(topic, "question") {
		t.Errorf("the topic is %q", topic)
	}
	claims := verify(t, key, got.Header.Get("Authorization"))
	if left := time.Until(time.Unix(claims.Exp, 0)); claims.Aud != "https://fcm.googleapis.com" || claims.Sub != "https://learn.example" || left < 11*time.Hour || left > 13*time.Hour {
		t.Errorf("the signature says %+v", claims)
	}

	// The largest message is taken, and one byte more is not.
	m.Body = bytes.Repeat([]byte("x"), MaxBody)
	if err := c.Send(t.Context(), m); err != nil || len(body) != 4096 {
		t.Errorf("the largest message has %d bytes, %v", len(body), err)
	}
	m.Body = append(m.Body, 'x')
	if err := c.Send(t.Context(), m); err == nil {
		t.Error("a message that is too long went out")
	}
}

type claims struct {
	Aud string `json:"aud"`
	Exp int64  `json:"exp"`
	Sub string `json:"sub"`
}

func verify(t *testing.T, key Key, header string) (c claims) {
	t.Helper()
	token, public, ok := strings.Cut(strings.TrimPrefix(header, "vapid t="), ", k=")
	if !ok || public != key.Public() {
		t.Fatalf("the header is %q", header)
	}
	i := strings.LastIndex(token, ".")
	sig := bin(t, token[i+1:])
	pub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), bin(t, public))
	if err != nil || len(sig) != 64 {
		t.Fatalf("a signature of %d bytes, %v", len(sig), err)
	}
	sum := sha256.Sum256([]byte(token[:i]))
	if !ecdsa.Verify(pub, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Error("the signature is wrong")
	}
	head, body, _ := strings.Cut(token[:i], ".")
	if string(bin(t, head)) != `{"typ":"JWT","alg":"ES256"}` {
		t.Errorf("the head of the token is %s", bin(t, head))
	}
	if err := json.Unmarshal(bin(t, body), &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestAnswers(t *testing.T) {
	b, key := newBrowser(t), newKey(t)
	visits := 0
	c := service(t, func(w http.ResponseWriter, r *http.Request) {
		visits++
		switch r.URL.Path {
		case "/gone":
			w.WriteHeader(http.StatusGone)
		case "/unknown":
			w.WriteHeader(http.StatusNotFound)
		case "/busy":
			w.Header().Set("Retry-After", "90")
			w.WriteHeader(http.StatusTooManyRequests)
		case "/moved":
			http.Redirect(w, r, "/ok", http.StatusTemporaryRedirect)
		case "/cut":
			panic(http.ErrAbortHandler)
		}
	})
	send := func(path string) error {
		return c.Send(t.Context(), Message{Key: key, To: b.at("https://fcm.googleapis.com" + path)})
	}
	for _, path := range []string{"/gone", "/unknown"} {
		if err := send(path); !errors.Is(err, ErrGone) {
			t.Errorf("%s: %v", path, err)
		}
	}
	if e, ok := errors.AsType[*StatusError](send("/busy")); !ok || e.Code != 429 || e.After != 90*time.Second || !e.again() {
		t.Errorf("/busy: %+v", e)
	}
	visits = 0
	if e, ok := errors.AsType[*StatusError](send("/moved")); !ok || e.Code != 307 || e.again() || visits != 1 {
		t.Errorf("/moved: %+v after %d visits", e, visits)
	}
	if err := send("/cut?secret=1"); err == nil || strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "/cut") {
		t.Errorf("the error says %v", err)
	}
}

func TestKey(t *testing.T) {
	k := newKey(t)
	same, err := ParseKey(k.Secret())
	if err != nil || same.Public() != k.Public() || len(bin(t, k.Public())) != 65 {
		t.Errorf("the key comes back as %v, %v", same, err)
	}
	if text := fmt.Sprintf("%v %+v %s", k, k, k); strings.Contains(text, k.Secret()) {
		t.Error("a print shows the secret")
	}
	for _, bad := range []string{"", "x", "****", strings.Repeat("A", 43)} {
		if _, err := ParseKey(bad); err == nil {
			t.Errorf("%q is a key", bad)
		}
	}
}

func TestCheck(t *testing.T) {
	good := newBrowser(t).at("https://fcm.googleapis.com/abc")
	padded := good
	padded.P256dh += "="
	padded.Auth += "=="
	for _, s := range []Subscription{good, padded} {
		if err := s.Check(); err != nil {
			t.Errorf("%+v: %v", s, err)
		}
	}
	for name, change := range map[string]func(s *Subscription){
		"http":        func(s *Subscription) { s.Endpoint = "http://fcm.googleapis.com/abc" },
		"a port":      func(s *Subscription) { s.Endpoint = "https://fcm.googleapis.com:8443/abc" },
		"a name":      func(s *Subscription) { s.Endpoint = "https://me@fcm.googleapis.com/abc" },
		"no host":     func(s *Subscription) { s.Endpoint = "https:///abc" },
		"too long":    func(s *Subscription) { s.Endpoint += strings.Repeat("a", maxEndpoint) },
		"no key":      func(s *Subscription) { s.P256dh = "" },
		"a bad point": func(s *Subscription) { s.P256dh = b64.EncodeToString(append([]byte{4}, make([]byte, 64)...)) },
		"a short one": func(s *Subscription) { s.Auth = "AAAA" },
	} {
		s := good
		change(&s)
		if s.Check() == nil {
			t.Errorf("%s: the subscription is good", name)
		}
	}
}

func TestServices(t *testing.T) {
	s := newBrowser(t).at("")
	for _, a := range []string{
		"https://fcm.googleapis.com/fcm/send/abc:d", "https://updates.push.services.mozilla.com/wpush/v2/abc", "https://web.push.apple.com/abc",
		"https://wns2-par02p.notify.windows.com/w/?token=abc%2f",
	} {
		if s.Endpoint = a; s.Check() != nil {
			t.Errorf("%s: %v", a, s.Check())
		}
	}
	key, client := newKey(t), New("")
	client.HTTP.Transport = nowhere{t}
	for _, a := range []string{
		"https://learn.example/abc", "https://example.com/fcm.googleapis.com/", "https://fcm.googleapis.com.example.com/abc", "https://fcm.googleapis.com", "https://afcm.googleapis.com/abc",
		"https://xpush.apple.com/abc", "https://push.apple.com.example.com/abc", "https://127.0.0.1%2epush.apple.com/abc", "https://example.com?.push.apple.com/", "https://notify.windows.com@example.com/", "https://a.push.apple.com./abc",
	} {
		if s.Endpoint = a; s.Check() == nil {
			t.Errorf("%s: the address is good", a)
		}
		if err := client.Send(t.Context(), Message{Key: key, To: s, Body: []byte("{}")}); err == nil {
			t.Errorf("%s: the message is sent", a)
		}
	}
}

// nowhere is a network that nobody must use.
type nowhere struct{ t *testing.T }

func (n nowhere) RoundTrip(r *http.Request) (*http.Response, error) {
	n.t.Errorf("a request goes to %s", r.URL)
	return nil, errors.New("no network")
}

func TestPublic(t *testing.T) {
	for _, a := range []string{"8.8.8.8", "142.250.74.10", "2a00:1450:4001:80e::200a", "2001:4860:4860::8888", "::ffff:8.8.8.8"} {
		if !public(netip.MustParseAddr(a)) {
			t.Errorf("%s is refused", a)
		}
	}
	for _, a := range []string{
		"127.0.0.1", "10.1.2.3", "172.16.0.1", "192.168.1.1", "169.254.169.254", "100.100.100.200", "0.0.0.0", "0.1.2.3", "224.0.0.1", "255.255.255.255", "240.0.0.1", "198.18.0.1",
		"::1", "::", "fe80::1", "fe80::1%eth0", "fd00::1", "ff02::1", "::ffff:127.0.0.1", "::ffff:10.0.0.1", "64:ff9b::a00:1", "2002:a00:1::", "2001:0:1::", "::7f00:1",
	} {
		if public(netip.MustParseAddr(a)) {
			t.Errorf("%s is open", a)
		}
	}
	// The client that New makes refuses the server of the test, which is on this computer.
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	defer srv.Close()
	r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := New("").HTTP.Do(r)
	if err == nil {
		resp.Body.Close()
	}
	if err == nil || !strings.Contains(err.Error(), "not on the public internet") {
		t.Errorf("the client connected to its own computer: %v", err)
	}
}

// script answers one after the other with the errors in it.
type script struct {
	mu   sync.Mutex
	errs []error
	at   []time.Time
}

func (s *script) Send(context.Context, Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.at = append(s.at, time.Now())
	if len(s.errs) == 0 {
		return nil
	}
	err := s.errs[0]
	s.errs = s.errs[1:]
	return err
}

func TestQueue(t *testing.T) {
	quiet := slog.New(slog.DiscardHandler)
	busy, bad := &StatusError{Code: 503}, &StatusError{Code: 400}
	for name, x := range map[string]struct {
		errs  []error
		times []time.Duration
		gone  bool
	}{
		"good":          {nil, []time.Duration{0}, false},
		"later":         {[]error{busy, errors.New("no answer")}, []time.Duration{0, 5 * time.Second, 65 * time.Second}, false},
		"asks for time": {[]error{&StatusError{429, 2 * time.Minute}}, []time.Duration{0, 2 * time.Minute}, false},
		"asks for days": {[]error{&StatusError{429, 48 * time.Hour}}, []time.Duration{0, maxPause}, false},
		"never":         {[]error{busy, busy, busy, busy, busy}, []time.Duration{0, 5 * time.Second, 65 * time.Second, 665 * time.Second}, false},
		"refused":       {[]error{bad, bad}, []time.Duration{0}, false},
		"gone":          {[]error{ErrGone, ErrGone}, []time.Duration{0}, true},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				s := &script{errs: x.errs}
				q := NewQueue(s, quiet)
				gone := false
				if err := q.Send(t.Context(), Message{Gone: func() { gone = true }}); err != nil {
					t.Fatal(err)
				}
				if err := q.Close(t.Context()); err != nil {
					t.Fatal(err)
				}
				var times []time.Duration
				for _, a := range s.at {
					times = append(times, a.Sub(start))
				}
				if fmt.Sprint(times) != fmt.Sprint(x.times) || gone != x.gone {
					t.Errorf("the tries were at %v, want %v, gone %v", times, x.times, gone)
				}
				if err := q.Send(t.Context(), Message{}); !errors.Is(err, ErrFull) {
					t.Errorf("a closed queue takes a message: %v", err)
				}
			})
		})
	}
	t.Run("close does not wait for ever", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			q := NewQueue(&script{errs: []error{busy, busy, busy, busy}}, quiet)
			if err := q.Send(t.Context(), Message{}); err != nil {
				t.Fatal(err)
			}
			ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
			defer stop()
			if err := q.Close(ctx); !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("close gives %v", err)
			}
		})
	})
}
