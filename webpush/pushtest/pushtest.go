// Package pushtest has a push service for tests.
package pushtest

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/tamnd/learn3/webpush"
)

// Box is a webpush.Sender that keeps the messages. The zero value is empty.
type Box struct {
	mu   sync.Mutex
	list []webpush.Message
	gone []string
}

// Send keeps a message, or returns webpush.ErrGone when the browser ended the subscription.
func (b *Box) Send(_ context.Context, m webpush.Message) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if slices.Contains(b.gone, m.To.Endpoint) {
		return webpush.ErrGone
	}
	b.list = append(b.list, m)
	return nil
}

// Take returns all messages and empties the box.
func (b *Box) Take() []webpush.Message { return b.TakeOf("") }

// TakeOf returns the messages with a text in their address, as the name of a browser, and takes them out of the box. The others stay for a test that runs at the same time.
func (b *Box) TakeOf(name string) (list []webpush.Message) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.list = slices.DeleteFunc(b.list, func(m webpush.Message) bool {
		of := strings.Contains(m.To.Endpoint, name)
		if of {
			list = append(list, m)
		}
		return of
	})
	return list
}

// End ends a subscription, as a person does who takes the permission away in the browser.
func (b *Box) End(s webpush.Subscription) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.gone = append(b.gone, s.Endpoint)
}

// Browser returns the subscription of a new browser. The name is in its address.
func Browser(t testing.TB, name string) webpush.Subscription {
	t.Helper()
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	_, _ = rand.Read(auth) // it never gives an error
	return webpush.Subscription{Endpoint: "https://fcm.googleapis.com/fcm/send/" + name, P256dh: base64.RawURLEncoding.EncodeToString(k.PublicKey().Bytes()), Auth: base64.RawURLEncoding.EncodeToString(auth)}
}
