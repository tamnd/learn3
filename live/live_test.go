package live_test

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/live"
)

type site struct {
	*testing.T
	db  *db.DB
	hub *live.Hub
	url string
	end func() // stops the hub and waits for it
}

var silent = slog.New(slog.DiscardHandler)

// viewer reads who asks from the address, as ?user=1&session=5&space=7.
func viewer(r *http.Request) (access.Viewer, error) {
	n := func(name string) id.ID {
		x, _ := strconv.ParseInt(r.URL.Query().Get(name), 10, 64)
		return id.ID(x)
	}
	v := access.Viewer{User: n("user"), Session: n("session")}
	if s := n("space"); s != 0 {
		v.Spaces = []id.ID{s}
	}
	return v, nil
}

func start(t *testing.T, d *db.DB, opt live.Options) *site {
	opt.Log = silent
	s := &site{T: t, db: d, hub: live.NewHub(d, opt)}
	m := httpx.New(httpx.Options{Log: silent, Authenticate: viewer})
	m.Page("GET /api/stream", s.hub.Serve, httpx.Member())
	srv := httptest.NewServer(m.Handler())
	s.url = srv.URL
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	s.end = func() {
		stop()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Errorf("the hub ends with %v", err)
		}
		done <- context.Canceled
	}
	if status, _ := s.status("user=1"); status != http.StatusNotFound {
		t.Errorf("a hub that does not run answers %d", status)
	}
	go func() { done <- s.hub.Run(ctx) }()
	t.Cleanup(func() { s.end(); srv.Close() })
	for !s.hub.Running() {
		time.Sleep(time.Millisecond)
	}
	return s
}

func (s *site) open(who string) *http.Response {
	s.Helper()
	req, err := http.NewRequestWithContext(s.Context(), http.MethodGet, s.url+"/api/stream?"+who, nil)
	if err != nil {
		s.Fatal(err)
	}
	answer, err := http.DefaultClient.Do(req)
	if err != nil {
		s.Fatal(err)
	}
	return answer
}

func (s *site) status(who string) (int, http.Header) {
	s.Helper()
	answer := s.open(who)
	answer.Body.Close()
	return answer.StatusCode, answer.Header
}

// count waits until the hub has a number of streams.
func (s *site) count(n int) {
	s.Helper()
	for range 5000 {
		if s.hub.Count() == n {
			return
		}
		time.Sleep(time.Millisecond)
	}
	s.Fatalf("there are %d streams, want %d", s.hub.Count(), n)
}

type stream struct {
	*testing.T
	r *bufio.Reader
}

func (s *site) stream(who string) stream {
	s.Helper()
	answer := s.open(who)
	s.Cleanup(func() { answer.Body.Close() })
	if answer.StatusCode != http.StatusOK || answer.Header.Get("Content-Type") != "text/event-stream" || answer.Header.Get("Cache-Control") != "no-store" {
		s.Fatalf("%s gives %d %v", who, answer.StatusCode, answer.Header)
	}
	x := stream{s.T, bufio.NewReader(answer.Body)}
	x.gets(`{"kind":"ready"}`)
	return x
}

func (s stream) gets(want string) {
	s.Helper()
	if got, err := s.next(); err != nil || got != want {
		s.Errorf("the stream has %q, %v, want %q", got, err, want)
	}
}

func (s stream) next() (string, error) {
	for {
		line, err := s.r.ReadString('\n')
		if err != nil {
			return "", err
		}
		if text, ok := strings.CutPrefix(line, "data: "); ok {
			return strings.TrimSpace(text), nil
		}
	}
}

func (s stream) ends() {
	s.Helper()
	if got, err := s.next(); !errors.Is(err, io.EOF) {
		s.Errorf("the stream has %q, %v, and it must end", got, err)
	}
}

func (s *site) write(fn func(tx *db.Tx) error) {
	s.Helper()
	if err := s.db.Write(s.Context(), fn); err != nil {
		s.Fatal(err)
	}
}

func (s *site) send(list ...live.Signal) {
	s.Helper()
	s.write(func(tx *db.Tx) error {
		for _, x := range list {
			if err := live.Send(tx, x); err != nil {
				return err
			}
		}
		return nil
	})
}

func TestSignals(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		// Other tests can use the same Postgres server, and all of them share the name of the signals. So the numbers of this test are its own.
		s := start(t, d, live.Options{})
		kim, tab, lan := s.stream("user=11&space=71"), s.stream("user=11"), s.stream("user=12&space=71")
		s.count(3)
		s.send(
			live.Signal{Person: 11, Kind: "notify"},
			live.Signal{Space: 71, Kind: "chat", Data: map[string]any{"topic": 5}},
			live.Signal{Space: 72, Kind: "chat"},
			live.Signal{Person: 11, Space: 71, Kind: "both"},
			live.Signal{Person: 12, Kind: "last"},
			live.Signal{Person: 11, Kind: "last"},
		)
		chat, both := `{"kind":"chat","space":"`+id.ID(71).String()+`","data":{"topic":5}}`, `{"kind":"both","space":"`+id.ID(71).String()+`"}`
		for _, want := range []string{`{"kind":"notify"}`, chat, both, `{"kind":"last"}`} {
			kim.gets(want)
		}
		for _, want := range []string{`{"kind":"notify"}`, both, `{"kind":"last"}`} {
			tab.gets(want)
		}
		for _, want := range []string{chat, both, `{"kind":"last"}`} {
			lan.gets(want)
		}

		err := d.Write(t.Context(), func(tx *db.Tx) error {
			return live.Send(tx, live.Signal{Person: 11, Data: strings.Repeat("a", db.MaxTell)})
		})
		if err == nil {
			t.Error("a long signal gives no error")
		}
	})
}

func TestEnd(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		s := start(t, d, live.Options{})
		one, two, lan, minh := s.stream("user=21&session=91&space=73"), s.stream("user=21&session=92"), s.stream("user=22&session=93"), s.stream("user=23")
		s.write(func(tx *db.Tx) error { return live.EndSession(tx, 91) })
		one.ends()
		s.count(3)
		s.send(live.Signal{Person: 21, Kind: "a"})
		two.gets(`{"kind":"a"}`)
		s.write(func(tx *db.Tx) error { return live.End(tx, 21) })
		two.ends()
		s.count(2)
		s.send(live.Signal{Person: 22, Kind: "a"})
		lan.gets(`{"kind":"a"}`)
		s.end()
		lan.ends()
		minh.ends()
		s.count(0)
	})
}

func TestLimits(t *testing.T) {
	s := start(t, dbtest.SQLite(t), live.Options{PerPerson: 2})
	if status, _ := s.status(""); status != http.StatusUnauthorized {
		t.Errorf("a visitor gets %d", status)
	}
	s.stream("user=31")
	s.stream("user=31")
	if status, h := s.status("user=31"); status != http.StatusTooManyRequests || h.Get("Retry-After") == "" {
		t.Errorf("the third stream gets %d %v", status, h)
	}
	s.stream("user=32")
}

// A person can leave a group while the stream opens. The hub asks for the rights when the stream already hears the end.
func TestRightsAreNew(t *testing.T) {
	var s *site
	left := false
	s = start(t, dbtest.SQLite(t), live.Options{Viewer: func(r *http.Request) (access.Viewer, error) {
		v, err := viewer(r)
		switch {
		case v.User == 41 && !left:
			left = true
			s.write(func(tx *db.Tx) error { return live.End(tx, 41) })
		case v.User == 41:
			v.Spaces = nil
		case v.User == 42:
			return v, errs.New(errs.Denied, "no")
		case v.User == 43:
			v.Session++
		}
		return v, err
	}})
	s.stream("user=41&space=74").ends()
	kim := s.stream("user=41&space=74")
	s.send(live.Signal{Space: 74, Kind: "secret"}, live.Signal{Person: 41, Kind: "open"})
	kim.gets(`{"kind":"open"}`)
	for who, want := range map[string]int{"user=42": http.StatusForbidden, "user=43": http.StatusUnauthorized} {
		if status, _ := s.status(who); status != want {
			t.Errorf("%s gets %d, want %d", who, status, want)
		}
	}
	s.count(1)
}

// blocked is a browser that takes the first bytes and then no more.
type blocked struct {
	*httptest.ResponseRecorder
	n     int
	first chan struct{}
	free  chan struct{}
}

func (b *blocked) Write(p []byte) (int, error) {
	if b.n++; b.n == 2 {
		close(b.first)
		<-b.free
	}
	return b.ResponseRecorder.Write(p)
}

func TestSlowBrowser(t *testing.T) {
	s := start(t, dbtest.SQLite(t), live.Options{})
	b := &blocked{httptest.NewRecorder(), 0, make(chan struct{}), make(chan struct{})}
	done := make(chan error, 1)
	go func() {
		r := httptest.NewRequestWithContext(access.With(t.Context(), access.Viewer{User: 51}), http.MethodGet, "/", nil)
		done <- s.hub.Serve(b, r)
	}()
	s.count(1)
	other := s.stream("user=52")
	s.send(live.Signal{Person: 51, Kind: "a"})
	<-b.first
	for range 65 {
		s.send(live.Signal{Person: 51, Kind: "a"})
	}
	s.count(1) // only the slow one ended
	s.send(live.Signal{Person: 52, Kind: "a"})
	other.gets(`{"kind":"a"}`)
	close(b.free)
	if err := <-done; err != nil {
		t.Error(err)
	}
}
