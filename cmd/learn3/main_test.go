package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

func none(string) string { return "" }

func TestCommandLine(t *testing.T) {
	for _, c := range []struct {
		args  []string
		usage bool
		want  string // in one of the outputs
	}{
		{nil, true, "Usage:"},
		{[]string{"help"}, false, "learn3 migrate"},
		{[]string{"version"}, false, "learn3 "},
		{[]string{"fly"}, true, `no command "fly"`},
		{[]string{"serve", "--help"}, false, "127.0.0.1:4330"},
		{[]string{"serve", "--fly"}, true, "-fly"},
		{[]string{"serve", "now"}, true, `"now" is not a setting`},
		{[]string{"serve", "--log", "xml"}, true, `not "xml"`},
		{[]string{"migrate", "--listen", ":1"}, true, "-listen"},
	} {
		var out bytes.Buffer
		err := run(t.Context(), c.args, none, &out, &out)
		if errors.Is(err, errUsage) != c.usage || !strings.Contains(out.String(), c.want) {
			t.Errorf("%q: %v\n%s", c.args, err, &out)
		}
	}
}

func TestSettingsOrder(t *testing.T) {
	env := func(k string) string { return map[string]string{"LEARN3_LISTEN": ":1", "LEARN3_DATA": "a"}[k] }
	s, err := settingsFrom("serve", []string{"--listen", ":2"}, env, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if s.listen != ":2" || s.data != "a" || s.log != "text" {
		t.Errorf("got %+v", s)
	}
}

// screen is a buffer for two goroutines.
type screen struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *screen) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *screen) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

func TestServe(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	serve := []string{"serve", "--data", dir, "--listen", "127.0.0.1:0", "--log", "json"}
	if err := run(t.Context(), serve, none, io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "Run learn3 migrate") {
		t.Fatalf("the server starts on an empty database: %v", err)
	}
	// The second run has nothing to do.
	for _, want := range []string{"access 0001", "0 migrations ran"} {
		var out bytes.Buffer
		if err := run(t.Context(), []string{"migrate", "--data", dir}, none, &out, io.Discard); err != nil || !strings.HasPrefix(out.String(), want) && !strings.Contains(out.String(), "\n"+want) {
			t.Fatalf("migrate: %v, %q has no %q", err, out.String(), want)
		}
	}

	ctx, cancel := context.WithCancel(t.Context())
	log, done := new(screen), make(chan error, 1)
	go func() { done <- run(ctx, serve, none, io.Discard, log) }()
	address := regexp.MustCompile(`http://127\.0\.0\.1:\d+`)
	var base string
	for end := time.Now().Add(20 * time.Second); base == ""; base = address.FindString(log.String()) {
		if time.Now().After(end) {
			t.Fatalf("the server did not start: %s", log)
		}
		time.Sleep(5 * time.Millisecond)
	}
	for path, status := range map[string]int{"/healthz": 200, "/readyz": 200, "/api/v1/openapi.json": 200, "/nothing": 404} {
		r, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != status {
			t.Errorf("%s: got %d, want %d", path, resp.StatusCode, status)
		}
	}
	cancel()
	if err := <-done; err != nil {
		t.Errorf("the server ended with %v", err)
	}
}
