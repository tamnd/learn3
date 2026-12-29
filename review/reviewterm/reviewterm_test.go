package reviewterm_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/client"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/review"
	"github.com/tamnd/learn3/review/reviewapi"
	"github.com/tamnd/learn3/review/reviewterm"
)

type world struct {
	*testing.T
	*review.Service
	kim    access.Viewer
	client *client.Client

	mu     sync.Mutex   // for the fields below, which the test and the server use
	broken map[int]bool // the requests with answers that the site does not get, from 1
	posts  int
}

var (
	rank  = ref.Ref{Kind: ref.Concept, Key: "math/rank"}
	basis = ref.Ref{Kind: ref.Statement, Key: "math/thm:basis"}
)

// now is the clock of the site and of the terminal. It starts at noon, because a new day begins at 4 o'clock, and a card that comes back after that time is not in the session.
var now = func() func() time.Time {
	start := time.Now()
	shift := start.UTC().Truncate(24 * time.Hour).Add(12 * time.Hour).Sub(start)
	return func() time.Time { return time.Now().Add(shift) }
}()

func each(t *testing.T, fn func(w *world)) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		faces := map[ref.Ref]review.Face{
			rank:  {Source: rank, URL: "/math/concepts/rank", Front: "<p><strong>rank</strong></p>", Back: "<p>The <em>dimension</em> of the image.</p>"},
			basis: {Source: basis, URL: "/math/A1#thm:basis", Front: "<p>Each space has a basis</p>", Back: "<p>It has \x1b[2J one.</p>"},
		}
		s, err := review.New(d, review.Options{
			Current: func(context.Context, ...ref.Ref) (map[ref.Ref]ref.Ref, error) {
				return map[ref.Ref]ref.Ref{rank: rank, basis: basis}, nil
			},
			Faces: func(context.Context, string, ...ref.Ref) (map[ref.Ref]review.Face, error) { return faces, nil },
			Now:   now,
		})
		if err != nil {
			t.Fatal(err)
		}
		w := &world{T: t, Service: s, kim: access.Viewer{User: 1}, broken: map[int]bool{}}
		m := httpx.New(httpx.Options{Log: slog.New(slog.DiscardHandler), Authenticate: func(r *http.Request) (access.Viewer, error) {
			if r.Header.Get("Authorization") != "Bearer kim" {
				return access.Viewer{}, errs.New(errs.SignIn, "this token is not known")
			}
			return w.kim, nil
		}})
		reviewapi.New(s).Routes(m)
		api := m.Handler()
		srv := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/answers") && w.lost() {
				panic(http.ErrAbortHandler)
			}
			api.ServeHTTP(out, r)
		}))
		t.Cleanup(srv.Close)
		if w.client, err = client.New(srv.URL, "kim"); err != nil {
			t.Fatal(err)
		}
		fn(w)
	}, db.Set{Feature: "review", FS: (*review.Service)(nil).Migrations()}, event.Migrations)
}

// lost counts a request with answers and tells if the site does not get it.
func (w *world) lost() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.posts++
	return w.broken[w.posts]
}

// lose makes the site lose the next requests with answers.
func (w *world) lose(n int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for i := range n {
		w.broken[w.posts+1+i] = true
	}
}

// run types some lines, with a space between them. A dot is an empty line.
func (w *world) run(keys string, want ...string) error {
	w.Helper()
	var out strings.Builder
	in := strings.ReplaceAll(strings.ReplaceAll(keys, ".", ""), " ", "\n") + "\n"
	err := reviewterm.Run(w.Context(), w.client, strings.NewReader(in), &out, reviewterm.Options{Width: 60, Now: now})
	rest := out.String()
	for _, s := range want {
		_, after, ok := strings.Cut(rest, s)
		if !ok {
			w.Fatalf("%q does not show %q after the text before it:\n%s", keys, s, &out)
		}
		rest = after
	}
	return err
}

func (w *world) add() {
	w.Helper()
	if _, err := w.Add(w.Context(), w.kim, rank, basis); err != nil {
		w.Fatal(err)
	}
}

func (w *world) ok(err error) {
	w.Helper()
	if err != nil {
		w.Fatal(err)
	}
}

// reps returns the number of answers of the two cards.
func (w *world) reps() [2]int {
	w.Helper()
	list, err := w.List(w.Context(), w.kim, 0)
	w.ok(err)
	var n [2]int
	for _, c := range list.Cards {
		if c.Source == rank {
			n[0] = c.Reps
		} else {
			n[1] = c.Reps
		}
	}
	return n
}

func TestRun(t *testing.T) {
	each(t, func(w *world) {
		w.ok(w.run("", "You have no cards"))
		w.add()
		w.ok(w.run(". 5 x 3 . 4",
			"2 cards, about 1 minute.", "Press Enter",
			"2 cards left\n\nWhat is this?\n\nrank\n", "The dimension of the image.\n\n"+w.client.Site()+"/math/concepts/rank\n", "Type 1, 2, 3 or 4.", "Type 1, 2, 3 or 4.",
			"1 card left\n\nWhat does it say?\n\nEach space has a basis\n", "It has [2J one.",
			"There are no more cards for now. The next one comes back on "))
		if got := w.reps(); got != [2]int{1, 1} {
			t.Errorf("the cards have %d answers", got)
		}
		w.ok(w.run("", "There are no more cards for now. The next one"))
	})
}

func TestAgain(t *testing.T) {
	each(t, func(w *world) {
		w.add()
		// A card that they did not know comes back at the end.
		w.ok(w.run(". 1 . 4 . 3 . 3 . 3 . 3", "rank", "Each space", "1 card left", "rank"))
		if got := w.reps(); got[0] < 2 || got[1] != 1 {
			t.Errorf("the cards have %d answers", got)
		}
	})
}

func TestUndo(t *testing.T) {
	each(t, func(w *world) {
		w.add()
		w.ok(w.run("u q", "rank", "There is no answer that you can take back.", "rank"))
		w.ok(w.run(". 3 u . u", "rank", "Each space", "2 cards left", "rank", "There is no answer that you can take back."))
		if got := w.reps(); got != [2]int{} {
			t.Errorf("the cards have %d answers", got)
		}
		w.ok(w.run(". 3 q"))
		w.ok(w.run("u q", "1 card,", "Each space", "2 cards left"))
		if got := w.reps(); got != [2]int{} {
			t.Errorf("the cards have %d answers", got)
		}
	})
}

func TestNoNetwork(t *testing.T) {
	each(t, func(w *world) {
		w.add()
		w.lose(1)
		w.ok(w.run(". 3 u . 3 . 3", "rank", "The site does not answer.", "Each space", "2 cards left", "rank", "There are no more cards"))
		if got := w.reps(); got != [2]int{1, 1} {
			t.Errorf("the cards have %d answers", got)
		}
	})
}

func TestNoNetworkAtTheEnd(t *testing.T) {
	each(t, func(w *world) {
		w.add()
		w.lose(1)
		w.ok(w.run(". 3 q", "The site does not answer."))
		if got := w.reps(); got != [2]int{1, 0} {
			t.Errorf("the answer did not come with the end: %d", got)
		}
		w.lose(9)
		if err := w.run(". 3 q", "The site does not answer."); err == nil || !strings.Contains(err.Error(), "did not get your last 1 answer,") {
			t.Errorf("the error is %v", err)
		}
	})
}

// until stops a run when the text is on the terminal.
type until struct {
	text string
	stop func()
}

func (u until) Write(p []byte) (int, error) {
	if strings.Contains(string(p), u.text) {
		u.stop()
	}
	return len(p), nil
}

func TestStop(t *testing.T) {
	each(t, func(w *world) {
		w.add()
		w.ok(w.run(".", "The dimension", "Did you know it?"))
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		// This input never ends, as a terminal in which nobody types.
		in, end := io.Pipe()
		defer end.Close() //nolint:errcheck // it is only the end of the input
		w.ok(reviewterm.Run(ctx, w.client, in, until{"rank", cancel}, reviewterm.Options{}))
		if got := w.reps(); got != [2]int{} {
			t.Errorf("the cards have %d answers", got)
		}
		w.client, _ = client.New(w.client.Site(), "lan")
		if err := w.run(""); errs.KindOf(err) != errs.SignIn {
			t.Errorf("with a wrong token the error is %v", err)
		}
	})
}
