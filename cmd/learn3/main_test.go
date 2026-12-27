package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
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
		{[]string{"serve", "--signup", "all"}, true, `not "all"`},
		{[]string{"serve", "--proxies", "10.0.0.0/8, home"}, true, `"home"`},
		{[]string{"serve", "--url", "learn.example"}, true, "https://learn.example"},
		{[]string{"serve", "--smtp", "smtp://mail.example.org"}, true, "--smtp needs --url"},
		{[]string{"serve", "--url", "https://learn.example", "--smtp", "mail.example.org"}, true, "smtp://name:password@mail.example.org:587"},
		{[]string{"serve", "--url", "https://learn.example", "--smtp", "smtp://mail.example.org", "--sender", "me"}, true, `"me" is not a mail address`},
		{[]string{"serve", "--config", "nothing.toml"}, false, ""},
		{[]string{"init", "--help"}, false, "-owner"},
		{[]string{"backup", "--backups", ""}, true, "--backups"},
		{[]string{"restore"}, true, "learn3 restore <file>"},
		{[]string{"restore", "help"}, false, "learn3 restore <file>"},
		{[]string{"doctor", "--help"}, false, "-quiet"},
		{[]string{"user"}, true, "learn3 user add"},
		{[]string{"user", "help"}, false, "learn3 user add"},
		{[]string{"user", "fly", "kim"}, true, "learn3 user add"},
		{[]string{"user", "add", "--role", "owner"}, true, "learn3 user add"},
		{[]string{"user", "add", "kim", "--help"}, false, "-role"},
		{[]string{"user", "role", "kim", "--role", "king"}, true, "member, moderator or owner"},
		{[]string{"user", "close", "kim"}, true, "--reason"},
		{[]string{"pack"}, true, "learn3 pack check <file>"},
		{[]string{"pack", "--help"}, false, "learn3 pack check <file>"},
		{[]string{"pack", "check"}, true, "learn3 pack check <file>"},
		{[]string{"pack", "check", "a", "b"}, true, "learn3 pack check <file>"},
		{[]string{"pack", "check", "../../library/pack/testdata/small", "--quiet"}, false, "6 sections, 7 items, 3 concepts, 1 figures, 0 errors"},
	} {
		var out bytes.Buffer
		err := run(t.Context(), c.args, none, nil, &out, &out)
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
	if err := run(t.Context(), serve, none, nil, io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "Run learn3 migrate") {
		t.Fatalf("the server starts on an empty database: %v", err)
	}
	// The second run has nothing to do.
	for _, want := range []string{"access 0001", "0 migrations ran"} {
		var out bytes.Buffer
		if err := run(t.Context(), []string{"migrate", "--data", dir}, none, nil, &out, io.Discard); err != nil || !strings.HasPrefix(out.String(), want) && !strings.Contains(out.String(), "\n"+want) {
			t.Fatalf("migrate: %v, %q has no %q", err, out.String(), want)
		}
	}

	ctx, cancel := context.WithCancel(t.Context())
	log, done := new(screen), make(chan error, 1)
	go func() { done <- run(ctx, serve, none, nil, io.Discard, log) }()
	address := regexp.MustCompile(`http://127\.0\.0\.1:\d+`)
	var base string
	for end := time.Now().Add(20 * time.Second); base == ""; base = address.FindString(log.String()) {
		if time.Now().After(end) {
			t.Fatalf("the server did not start: %s", log)
		}
		time.Sleep(5 * time.Millisecond)
	}
	for path, status := range map[string]int{"/healthz": 200, "/readyz": 200, "/api/v1/openapi.json": 200, "/nothing": 404, "/": 200, "/signin": 200, "/api/v1/account": 401} {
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

func TestUser(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	do := func(input, want string, args ...string) {
		t.Helper()
		var out bytes.Buffer
		err := run(t.Context(), append(args, "--data", dir), none, strings.NewReader(input), &out, &out)
		if got := fmt.Sprint(&out, err); !strings.Contains(got, want) {
			t.Fatalf("%q: got %s, want %q", args, got, want)
		}
	}
	do("", "Run learn3 migrate", "user", "add", "kim")
	do("", "migrations ran", "migrate")
	do("short\n", "at least 10 characters", "user", "add", "kim")
	do("a long secret of nobody\r\n", "@kim has an account and the role owner", "user", "add", "@kim", "--name", "Kim", "--role", "owner")
	do("a long secret of nobody", "somebody has this user name", "user", "add", "kim")
	do("another long secret", "@kim has a new password", "user", "password", "kim")
	do("", "the role moderator", "user", "role", "kim", "--role", "moderator")
	do("", "is closed", "user", "close", "kim", "--reason", "spam")
	do("", "is open", "user", "open", "kim")
	do("", "no person", "user", "open", "lan")
	do("a long secret of nobody", "no person", "user", "password", "lan")
}

func TestProxies(t *testing.T) {
	s, err := settingsFrom("serve", []string{"--proxies", "10.0.0.0/8, 127.0.0.1,::1"}, none, io.Discard)
	if err != nil || fmt.Sprint(s.nets) != "[10.0.0.0/8 127.0.0.1/32 ::1/128]" {
		t.Errorf("got %v, %v", s.nets, err)
	}
}
