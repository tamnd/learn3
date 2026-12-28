// Package mailtest has a mailbox for tests.
package mailtest

import (
	"context"
	"regexp"
	"slices"
	"sync"
	"testing"

	"github.com/tamnd/learn3/mail"
)

// Box is a mail.Sender that keeps the letters. The zero value is empty.
type Box struct {
	mu   sync.Mutex
	list []mail.Message
}

// Send keeps a letter.
func (b *Box) Send(_ context.Context, m mail.Message) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.list = append(b.list, m)
	return nil
}

// List returns all letters and leaves them in the box.
func (b *Box) List() []mail.Message {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.list)
}

// Take returns all letters and empties the box.
func (b *Box) Take() []mail.Message {
	b.mu.Lock()
	defer b.mu.Unlock()
	list := slices.Clone(b.list)
	b.list = nil
	return list
}

var link = regexp.MustCompile(`https?://\S+`)

// Link takes the letters to one person out of the box and returns the address of the page in the letter. The test fails when there is not one letter, or when it has no address.
func (b *Box) Link(t testing.TB, to string) string {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	var list, rest []mail.Message
	for _, m := range b.list {
		if m.To == to {
			list = append(list, m)
		} else {
			rest = append(rest, m)
		}
	}
	b.list = rest
	if len(list) != 1 {
		t.Fatalf("there are %d letters to %s, want one. The others are %+v", len(list), to, rest)
	}
	l := link.FindString(list[0].Text)
	if l == "" {
		t.Fatalf("there is no link in %q", list[0].Text)
	}
	return l
}
