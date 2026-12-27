package mail

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/textproto"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func TestClean(t *testing.T) {
	for in, want := range map[string]string{
		" Kim.Tran+learn@Example.ORG ":     "kim.tran+learn@example.org",
		"o'neil@mail.example.org":          "o'neil@mail.example.org",
		"":                                 "",
		"kim":                              "",
		"kim@localhost":                    "",
		"kim@example.":                     "",
		"Kim <kim@example.org>":            "",
		"<kim@example.org>":                "",
		"kim@example.org, lan@example.org": "",
		"kim@example.org\r\nBcc: lan@example.org": "",
		`"kim tran"@example.org`:                  "",
		"kim@[192.0.2.1]":                         "",
		"kím@example.org":                         "",
		strings.Repeat("a", 65) + "@example.org":  "",
		"a@" + strings.Repeat("b.", 130) + "org":  "",
	} {
		got, ok := Clean(in)
		if got != want || ok != (want != "") {
			t.Errorf("Clean(%q) = %q, %v, want %q", in, got, ok, want)
		}
	}
}

// server answers each letter with the next error of a list.
type server struct {
	mu    sync.Mutex
	tries int
	next  func(try int) error
}

func (s *server) Send(ctx context.Context, _ Message) error {
	s.mu.Lock()
	s.tries++
	try := s.tries
	s.mu.Unlock()
	if s.next == nil {
		<-ctx.Done()
		return ctx.Err()
	}
	return s.next(try)
}

func TestQueue(t *testing.T) {
	to := Message{To: "kim@example.org"}
	for name, c := range map[string]struct {
		next  func(try int) error
		tries int
		after time.Duration
		log   string
	}{
		"at once":   {func(int) error { return nil }, 1, 0, ""},
		"the third": {func(try int) error { return map[bool]error{true: errors.New("no line for kim@example.org")}[try < 3] }, 3, 35 * time.Second, "no line for (address)"},
		"refused":   {func(int) error { return &textproto.Error{Code: 550, Msg: "no kim@example.org here"} }, 1, 0, "no (address) here"},
		"later":     {func(int) error { return &textproto.Error{Code: 450, Msg: "busy"} }, 5, 7*time.Minute + 35*time.Second, "did not go out\""},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var log bytes.Buffer
				s := &server{next: c.next}
				q := NewQueue(s, slog.New(slog.NewTextHandler(&log, nil)))
				start := time.Now()
				if err := q.Send(t.Context(), to); err != nil {
					t.Fatal(err)
				}
				if err := q.Close(t.Context()); err != nil {
					t.Fatal(err)
				}
				if s.tries != c.tries || time.Since(start) != c.after {
					t.Errorf("%d tries in %s, want %d in %s", s.tries, time.Since(start), c.tries, c.after)
				}
				if !strings.Contains(log.String(), c.log) || strings.Contains(log.String(), to.To) {
					t.Errorf("the log is %s", &log)
				}
				if q.Send(t.Context(), to) == nil {
					t.Error("a closed queue takes a letter")
				}
			})
		})
	}
}

// A mail server that does not answer holds nobody up, and it does not fill the memory.
func TestQueueIsFull(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &server{}
		q := NewQueue(s, slog.New(slog.DiscardHandler))
		for range maxWaiting {
			if err := q.Send(t.Context(), Message{}); err != nil {
				t.Fatal(err)
			}
		}
		if q.Send(t.Context(), Message{}) == nil {
			t.Error("the queue takes more than it can hold")
		}
		synctest.Wait()
		if s.tries != atOnce {
			t.Errorf("%d letters go out at the same time", s.tries)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		start := time.Now()
		if err := q.Close(ctx); !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != 10*time.Second {
			t.Errorf("the queue closed with %v after %s", err, time.Since(start))
		}
	})
}
