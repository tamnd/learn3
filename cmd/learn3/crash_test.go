package main

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tamnd/learn3/account"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// asServer is a variable of the environment. With it, the program of the tests is learn3 itself, and a test can kill it.
const asServer = "LEARN3_TEST_SERVER"

func TestMain(m *testing.M) {
	if os.Getenv(asServer) != "" {
		noLimits = true
		main()
		return
	}
	m.Run()
}

// child is a server in its own process.
type child struct {
	*exec.Cmd
	base string
	log  *screen
}

// launch starts the server and waits until it is ready.
func launch(t *testing.T, args ...string) *child {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return launchOf(t, self, args...)
}

// launchOf starts the server of another program file.
func launchOf(t *testing.T, program string, args ...string) *child {
	t.Helper()
	c := &child{Cmd: exec.Command(program, append([]string{"serve", "--listen", "127.0.0.1:0"}, args...)...), log: new(screen)}
	c.Env = append(os.Environ(), asServer+"=1")
	c.Stderr = c.log
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	address := regexp.MustCompile(`http://127\.0\.0\.1:\d+`)
	for end := time.Now().Add(time.Minute); c.base == ""; c.base = address.FindString(c.log.String()) {
		if time.Now().After(end) {
			c.kill()
			t.Fatalf("the server did not start: %s", c.log)
		}
		time.Sleep(5 * time.Millisecond)
	}
	return c
}

// kill ends the server at once, with no time to finish anything.
func (c *child) kill() {
	_ = c.Process.Kill()
	_ = c.Wait()
}

const round = 5 * time.Minute

// TestCrash kills the server again and again while four people write, and then looks for each text that the server said it has.
//
// It takes some seconds. Set LEARN3_CRASH to a longer time, as 8h, for a run through the night.
func TestCrash(t *testing.T) {
	long := 6 * time.Second
	if text := os.Getenv("LEARN3_CRASH"); text != "" {
		var err error
		if long, err = time.ParseDuration(text); err != nil {
			t.Fatal(err)
		}
	}
	for name, address := range map[string]func(testing.TB) string{
		"sqlite":   func(testing.TB) string { return "sqlite:learn3.db" },
		"postgres": dbtest.Address,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			// Each round has a new database, so a long run looks at the texts often.
			for left := long; left > 0 && !t.Failed(); left -= round {
				t.Run("round", func(t *testing.T) { crash(t, min(left, round), address(t)) })
			}
		})
	}
}

// written is a text that a writer sent. Its id is empty when nobody knows if the server has it.
type written struct{ text, id string }

type writers struct {
	base            atomic.Pointer[string] // where the server is now
	channel         string
	mu              sync.Mutex
	posts, messages []written
	again           int // requests that were sent again
}

func (w *writers) enough() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.posts) >= 5 && len(w.messages) >= 5
}

func crash(t *testing.T, long time.Duration, database string) {
	ctx, dir := t.Context(), t.TempDir()
	where := []string{"--data", dir, "--database", database}
	var out bytes.Buffer
	if err := run(ctx, append([]string{"migrate"}, where...), none, nil, &out, &out); err != nil {
		t.Fatalf("learn3 migrate: %v\n%s", err, &out)
	}
	var tokens []string
	inside(t, where, func(s *site) {
		for i := range 4 {
			p, err := s.Accounts.Add(ctx, fmt.Sprint("writer", i), "Writer", "a long secret of nobody", account.Member)
			if err != nil {
				t.Fatal(err)
			}
			_, secret, err := s.Accounts.NewToken(ctx, p.ID, "crash", s.App.Scopes(), 1)
			if err != nil {
				t.Fatal(err)
			}
			tokens = append(tokens, secret)
		}
	})

	server := launch(t, where...)
	defer func() { server.kill() }()
	w := new(writers)
	w.base.Store(&server.base)
	var made struct{ ID string }
	w.must(t, tokens[0], "/groups", "", map[string]any{"name": "Night", "template": "community"}, &made)
	for _, token := range tokens[1:] {
		w.must(t, token, "/groups/"+made.ID+"/join", "", map[string]any{}, new(struct{}))
	}
	var channel struct{ ID string }
	w.must(t, tokens[0], "/groups/"+made.ID+"/channels", "", map[string]any{"name": "Night", "kind": "chat"}, &channel)
	w.channel = channel.ID

	writing, stop := context.WithCancel(ctx)
	defer stop()
	var wg sync.WaitGroup
	for i, token := range tokens {
		wg.Go(func() { w.write(writing, t, i, token) })
	}
	end := time.Now().Add(long)
	kills := 0
	// On a slow computer one start takes most of the time, so the test goes on until there is something to look for.
	for time.Now().Before(end) || (kills < 3 || !w.enough()) && time.Now().Before(end.Add(3*time.Minute)) {
		time.Sleep(time.Duration(50+rand.IntN(1950)) * time.Millisecond)
		server.kill()
		if log := server.log.String(); strings.Contains(log, "panic") || strings.Contains(log, "level=ERROR") {
			t.Errorf("the log of the server has an error:\n%s", log)
		}
		if kills++; kills%2 == 0 {
			// The readers of the dead process have their places for 30 seconds more. Each second time these seconds are over at once.
			inside(t, where, func(s *site) { free(t, s.db) })
		}
		server = launch(t, where...)
		w.base.Store(&server.base)
	}
	stop()
	wg.Wait()
	server.kill()
	t.Logf("%d kills, %d posts, %d messages, %d requests sent again", kills, len(w.posts), len(w.messages), w.again)
	if !w.enough() {
		t.Error("the writers wrote too little")
	}

	inside(t, where, func(s *site) {
		free(t, s.db)
		if err := s.App.Bus().Drain(ctx); err != nil {
			t.Fatal(err)
		}
		w.check(t, s.db)
		if s.db.Dialect().Name() == "sqlite" {
			if err := s.db.Read(ctx, func(tx *db.Tx) error {
				state, err := tx.One[string]("PRAGMA integrity_check")
				if err == nil && state != "ok" {
					err = errors.New(state)
				}
				return err
			}); err != nil {
				t.Errorf("the file of the database: %v", err)
			}
		}
	})
}

// inside opens the site of a data folder in this process.
func inside(t *testing.T, where []string, fn func(s *site)) {
	t.Helper()
	set, err := settingsFrom("serve", where, none, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	s, err := open(t.Context(), set, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	fn(s)
}

// free takes the places of the readers from a process that is dead.
func free(t *testing.T, d *db.DB) {
	t.Helper()
	if err := d.Write(t.Context(), func(tx *db.Tx) error {
		_, err := tx.Exec("UPDATE event_reader SET holder = '', until = 0")
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// write sends posts and messages until the context ends. A request without an answer goes again, until the server is back.
func (w *writers) write(ctx context.Context, t *testing.T, who int, token string) {
	for n := 0; ctx.Err() == nil && !t.Failed(); n++ {
		time.Sleep(time.Duration(rand.IntN(20)) * time.Millisecond)
		text := fmt.Sprintf("w%dn%d", who, n)
		var made struct{ ID string }
		if n%2 == 0 {
			w.send(t, token, "/chat/"+w.channel+"/messages", "", map[string]any{"name": "Night", "text": text, "nonce": text}, &made)
			w.mu.Lock()
			w.messages = append(w.messages, written{text, made.ID})
			w.mu.Unlock()
			continue
		}
		body := map[string]any{"text": text}
		w.mu.Lock()
		if known := len(w.posts); known > 0 && n%4 == 1 {
			if to := w.posts[rand.IntN(known)].id; to != "" {
				body["reply_to"] = to
			}
		}
		w.mu.Unlock()
		w.send(t, token, "/posts", text, body, &made)
		w.mu.Lock()
		w.posts = append(w.posts, written{text, made.ID})
		w.mu.Unlock()
	}
}

func (w *writers) must(t *testing.T, token, route, key string, body map[string]any, into any) {
	t.Helper()
	if !w.send(t, token, route, key, body, into) {
		t.Fatalf("POST %s has no answer", route)
	}
}

// send makes one request until it has an answer. It returns false when the server cannot say if the first try did its work.
func (w *writers) send(t *testing.T, token, route, key string, body map[string]any, into any) bool {
	b, err := json.Marshal(body)
	if err != nil {
		t.Error(err)
		return false
	}
	for end := time.Now().Add(10 * time.Minute); ; time.Sleep(10 * time.Millisecond) {
		status, answer, err := post(t.Context(), *w.base.Load()+"/api/v1"+route, token, key, b)
		switch {
		case err != nil && time.Now().After(end):
			t.Errorf("POST %s: %v", route, err)
			return false
		case err != nil:
			w.mu.Lock()
			w.again++
			w.mu.Unlock()
			continue
		case status/100 == 2:
			if err := json.Unmarshal(answer, into, json.MatchCaseInsensitiveNames(true)); err != nil {
				t.Errorf("POST %s: %v: %s", route, err, answer)
			}
			return true
		case status == http.StatusConflict && key != "":
			return false
		}
		t.Errorf("POST %s: %d %s", route, status, answer)
		return false
	}
}

func post(ctx context.Context, address, token, key string, body []byte) (status int, answer []byte, err error) {
	return request(ctx, http.MethodPost, address, token, key, body)
}

func request(ctx context.Context, method, address, token, key string, body []byte) (status int, answer []byte, err error) {
	r, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	r.Header.Set("Content-Type", "application/json")
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	if key != "" {
		r.Header.Set("Idempotency-Key", key)
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	answer, err = io.ReadAll(resp.Body)
	return resp.StatusCode, answer, err
}

// check looks for lost texts, for texts that are there two times, and for events that a reader did not see.
func (w *writers) check(t *testing.T, d *db.DB) {
	type row struct {
		ID, Author, ReplyTo, Root id.ID
		Replies                   int
		Body                      string
	}
	var posts, messages []row
	var events, found, told []string
	var failed int
	if err := d.Read(t.Context(), func(tx *db.Tx) error {
		var errs [6]error
		posts, errs[0] = tx.All[row]("SELECT id, author, reply_to, root, replies, body FROM post_post")
		messages, errs[1] = tx.All[row]("SELECT id, author, body FROM chat_message")
		events, errs[2] = tx.All[string]("SELECT object FROM event WHERE kind IN ('post.created', 'message.created')")
		found, errs[3] = tx.All[string]("SELECT name FROM search_doc WHERE kind = 'post'")
		told, errs[4] = tx.All[string]("SELECT object FROM notify_item WHERE what = 'replied'")
		failed, errs[5] = tx.One[int]("SELECT COUNT(*) FROM event_failed")
		return errors.Join(errs[:]...)
	}); err != nil {
		t.Fatal(err)
	}
	if failed > 0 {
		t.Errorf("a reader gave up %d events", failed)
	}
	look := func(kind string, sent []written, have []row) {
		ids := map[string][]string{}
		for _, r := range have {
			ids[r.Body] = append(ids[r.Body], r.ID.String())
		}
		for _, x := range sent {
			switch got := ids[x.text]; {
			case len(got) > 1:
				t.Errorf("the %s %q is there %d times", kind, x.text, len(got))
			case x.id != "" && !slices.Equal(got, []string{x.id}):
				t.Errorf("the %s %q has the ids %q, and the server said %s", kind, x.text, got, x.id)
			}
			delete(ids, x.text)
		}
		if len(ids) > 0 {
			t.Errorf("%d texts are there that nobody sent: %s", len(ids), kind)
		}
	}
	look("post", w.posts, posts)
	look("message", w.messages, messages)

	// A text is stored together with its event. The readers of the events fill the search and the news of each person.
	var wantEvents, wantFound, wantTold []string
	authors, replies := map[id.ID]id.ID{}, map[id.ID]int{}
	for _, p := range posts {
		authors[p.ID] = p.Author
	}
	for _, p := range posts {
		wantEvents = append(wantEvents, ref.Of(ref.Post, p.ID).String())
		wantFound = append(wantFound, p.ID.String())
		if p.ReplyTo == 0 {
			continue
		}
		if replies[p.ReplyTo]++; p.Root != p.ReplyTo {
			replies[p.Root]++
		}
		if authors[p.ReplyTo] != p.Author {
			wantTold = append(wantTold, ref.Of(ref.Post, p.ID).String())
		}
	}
	for _, m := range messages {
		wantEvents = append(wantEvents, ref.Of(ref.Message, m.ID).String())
	}
	for _, p := range posts {
		if p.Replies != replies[p.ID] {
			t.Errorf("the post %q counts %d replies and has %d", p.Body, p.Replies, replies[p.ID])
		}
	}
	for _, x := range []struct {
		what      string
		got, want []string
	}{{"events", events, wantEvents}, {"posts in the search", found, wantFound}, {"lines about a reply", told, wantTold}} {
		slices.Sort(x.got)
		slices.Sort(x.want)
		if !slices.Equal(x.got, x.want) {
			t.Errorf("there are %d %s, want %d", len(x.got), x.what, len(x.want))
		}
	}
}
