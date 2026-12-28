// Package mail sends letters to people.
//
// A Sender has one method. SMTP is a Sender for a mail server, and Queue puts letters in a line in front of another Sender, so that a request does not wait for the mail server. A letter is plain text. It has no picture and no address that tells the site who read it.
package mail

import (
	"context"
	"errors"
	"log/slog"
	"net/mail"
	"net/textproto"
	"strings"
	"sync"
	"time"

	"github.com/tamnd/learn3/errs"
)

// Message is one letter to one person.
type Message struct {
	To      string // an address from Clean
	Subject string
	Text    string
	Stop    string // the address of the page that ends letters of this kind, or empty. A mail program can show a button for it
}

// Sender sends a letter.
type Sender interface {
	Send(ctx context.Context, m Message) error
}

// Clean returns a mail address in the one form that the site stores, in small letters. It says false for a text that is not an address. An address with letters outside ASCII is not possible, because many mail servers do not take it.
func Clean(address string) (string, bool) {
	address = strings.ToLower(strings.TrimSpace(address))
	a, err := mail.ParseAddress(address)
	if err != nil || a.Address != address || len(address) > 254 {
		return "", false
	}
	name, host, _ := strings.Cut(address, "@")
	if len(name) > 64 || strings.ContainsAny(address, "\"[]\\ ") || !strings.Contains(strings.Trim(host, "."), ".") {
		return "", false
	}
	for _, r := range address {
		if r <= ' ' || r > '~' {
			return "", false
		}
	}
	return address, true
}

const (
	maxWaiting = 1000 // letters in a queue
	atOnce     = 4    // connections to the mail server
	sendTime   = time.Minute
)

// pauses is how long a queue waits before it tries a letter again. A link in a letter works for 15 minutes, so there is no use in a longer time.
var pauses = []time.Duration{5 * time.Second, 30 * time.Second, 2 * time.Minute, 5 * time.Minute}

// Queue sends letters in the background and tries again after an error. The letters are in memory, so a letter that waits is lost when the program stops. This is right for a letter that a person can ask for again.
type Queue struct {
	to  Sender
	log *slog.Logger

	ctx     context.Context
	stop    context.CancelFunc
	slots   chan struct{}
	pauses  []time.Duration
	mu      sync.Mutex
	waiting int
	closed  bool
	wg      sync.WaitGroup
}

// NewQueue returns a queue in front of a sender. Close it at the end.
func NewQueue(to Sender, log *slog.Logger) *Queue {
	q := &Queue{to: to, log: log, slots: make(chan struct{}, atOnce), pauses: pauses}
	q.ctx, q.stop = context.WithCancel(context.Background())
	return q
}

// Send puts a letter into the queue and returns at once.
func (q *Queue) Send(_ context.Context, m Message) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed || q.waiting >= maxWaiting {
		return errs.New(errs.TooMany, "the site cannot send mail now. Try again later")
	}
	q.waiting++
	q.wg.Go(func() {
		q.send(m)
		q.mu.Lock()
		defer q.mu.Unlock()
		q.waiting--
	})
	return nil
}

func (q *Queue) send(m Message) {
	for i := 0; ; i++ {
		err := q.try(m)
		if err == nil {
			return
		}
		// The answer of a mail server can have the address of the person in it, and the log must not.
		why := strings.ReplaceAll(err.Error(), m.To, "(address)")
		if e, ok := errors.AsType[*textproto.Error](err); ok && e.Code >= 500 || i == len(q.pauses) || q.ctx.Err() != nil {
			q.log.Error("a mail did not go out", "error", why, "tries", i+1)
			return
		}
		q.log.Warn("a mail did not go out yet", "error", why, "again", q.pauses[i])
		select {
		case <-time.After(q.pauses[i]):
		case <-q.ctx.Done():
		}
	}
}

func (q *Queue) try(m Message) error {
	select {
	case q.slots <- struct{}{}:
		defer func() { <-q.slots }()
	case <-q.ctx.Done():
		return q.ctx.Err()
	}
	ctx, cancel := context.WithTimeout(q.ctx, sendTime)
	defer cancel()
	return q.to.Send(ctx, m)
}

// Close takes no more letters, and gives the ones in the queue the time of the context.
func (q *Queue) Close(ctx context.Context) error {
	q.mu.Lock()
	q.closed = true
	q.mu.Unlock()
	done := make(chan struct{})
	go func() { q.wg.Wait(); close(done) }()
	defer q.stop()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		q.stop()
		<-done
		return ctx.Err()
	}
}
