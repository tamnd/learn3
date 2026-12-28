package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tamnd/learn3/full"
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
		{[]string{"user", "role", "kim", "--role", "king"}, true, "member, editor, moderator or owner"},
		{[]string{"user", "close", "kim"}, true, "--reason"},
		{[]string{"pack"}, true, "learn3 pack check <file>"},
		{[]string{"pack", "--help"}, false, "learn3 pack check <file>"},
		{[]string{"pack", "check"}, true, "learn3 pack check <file>"},
		{[]string{"pack", "check", "a", "b"}, true, "learn3 pack check <file>"},
		{[]string{"pack", "check", "--quiet", "../../library/pack/testdata/small"}, false, "0 errors"},
		{[]string{"pack", "fly", "a"}, true, "learn3 pack check <file>"},
		{[]string{"pack", "add"}, true, "learn3 pack check <file>"},
		{[]string{"pack", "add", "--help"}, false, "-sha256"},
		{[]string{"pack", "add", "https://example.org/math.pack"}, true, "--sha256"},
		{[]string{"pack", "add", "math.pack", "--sha256", "12"}, true, "64 characters"},
		{[]string{"pack", "add", "--sha256", "12", "math.pack"}, true, "64 characters"},
		{[]string{"pack", "add", "--yes", "--sha256=12", "math.pack"}, true, "64 characters"},
		{[]string{"pack", "add", "one.pack", "--yes", "two.pack"}, true, "learn3 pack check <file>"},
		{[]string{"pack", "add", "math.pack", "--sha256"}, true, "flag needs an argument"},
		{[]string{"pack", "list", "math"}, true, "learn3 pack check <file>"},
		{[]string{"note"}, true, "learn3 note sync [folder]"},
		{[]string{"note", "--help"}, false, "LEARN3_TOKEN"},
		{[]string{"note", "sync", "a", "b"}, true, "learn3 note sync [folder]"},
		{[]string{"note", "sync", "--help"}, false, "-token-file"},
		{[]string{"note", "sync", "."}, true, "--site"},
		{[]string{"note", "sync", "--site", "https://learn.example"}, true, "LEARN3_TOKEN"},
		{[]string{"review", "--help"}, false, "study:write"},
		{[]string{"review", "now"}, true, "learn3 review --site"},
		{[]string{"review"}, true, "--site"},
		{[]string{"review", "--site", "https://learn.example"}, true, "LEARN3_TOKEN"},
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

	base, _, stop := started(t, serve...)
	for path, status := range map[string]int{"/healthz": 200, "/readyz": 200, "/api/v1/openapi.json": 200, "/nothing": 404, "/": 200, "/signin": 200, "/api/v1/account": 401} {
		r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, base+path, nil)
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
	if err := stop(); err != nil {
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

// smallPack writes the small pack as one file, and returns its content. The changes are pairs of an old text and a new one.
func smallPack(t *testing.T, name string, changes ...string) []byte {
	t.Helper()
	const dir = "../../library/pack/testdata/small"
	r := strings.NewReplacer(changes...)
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	err := fs.WalkDir(os.DirFS(dir), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		content, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		w, err := z.Create(name)
		if err != nil {
			return err
		}
		_, err = io.WriteString(w, r.Replace(string(content)))
		return err
	})
	if err := errors.Join(err, z.Close(), os.WriteFile(name, b.Bytes(), 0o600)); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestPack(t *testing.T) {
	dir := t.TempDir()
	data := filepath.Join(dir, "data")
	do := func(input, want string, args ...string) {
		t.Helper()
		var out bytes.Buffer
		err := run(t.Context(), append(args, "--data", data), none, strings.NewReader(input), &out, &out)
		if got := fmt.Sprint(&out, err); !strings.Contains(got, want) {
			t.Fatalf("%q: got %s, want %q", args, got, want)
		}
	}
	first, second, broken := filepath.Join(dir, "1.pack"), filepath.Join(dir, "2.pack"), filepath.Join(dir, "3.pack")
	content := smallPack(t, first)
	// The second edition has no concept "plane".
	smallPack(t, second, "2026.12.27", "2027.1.5", `"concepts": 3`, `"concepts": 2`, `,
  {"id": "plane", "term": {"en": "plane", "vi": "mặt phẳng"}, "home": "", "needs": ["line"]}`, "")
	smallPack(t, broken, "concept:determinant", "concept:trace")

	do("", "Run learn3 migrate", "pack", "add", first)
	do("", "migrations ran", "migrate")
	do("", "There is no pack", "pack", "list")
	do("", "there is no edition before", "pack", "back", "math")

	// The first one comes from a server.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/small.pack" {
			http.NotFound(w, r)
			return
		}
		w.Write(content) //nolint:errcheck // the test sees it in the next lines
	}))
	defer server.Close()
	sum := sha256.Sum256(content)
	hash := hex.EncodeToString(sum[:])
	do("", "404", "pack", "add", server.URL+"/no.pack", "--sha256", hash)
	do("", "the pack has the hash "+hash, "pack", "add", server.URL+"/small.pack", "--sha256", strings.Repeat("0", 64))
	do("", "People read math 2026.12.27 now", "pack", "add", server.URL+"/small.pack", "--sha256", hash)
	if left, _ := filepath.Glob(filepath.Join(data, "pack-*")); len(left) > 0 {
		t.Errorf("the downloads %q are still there", left)
	}

	do("", "concept:trace", "pack", "add", broken)
	do("", "nothing was installed", "pack", "add", second)
	do("n\n", "concept plane  plane", "pack", "add", second)
	do("y\n", "People read math 2027.1.5 now", "pack", "add", second)
	do("", "math 2026.12.27 comes in the place of 2027.1.5: 1 new name, 0 changed names, 0 names gone", "pack", "back", "math")
	do("", "math 2027.1.5", "pack", "list")
	do("y\n", "People read math 2026.12.27 again", "pack", "back", "math")
	do("", "6 sections, 7 items  people read this one", "pack", "list")
	do("", "People read math 2027.1.5 again", "pack", "back", "math", "--yes")
}

func TestCompareEditions(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{{"2026.12.27", "2026.12.27", 0}, {"2027.1.5", "2026.12.27", 1}, {"2026.12.9", "2026.12.27", -1}, {"2026.12", "2026.12.1", -1}} {
		if got := compareEditions(c.a, c.b); got != c.want {
			t.Errorf("%s and %s give %d", c.a, c.b, got)
		}
	}
}

// started runs a command that has a server until the end of the test, and returns the address and a function that stops it.
func started(t *testing.T, args ...string) (base string, log *screen, stop func() error) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	log, done := new(screen), make(chan error, 1)
	go func() { done <- run(ctx, args, none, nil, io.Discard, log) }()
	stop = func() error { cancel(); return <-done }
	address := regexp.MustCompile(`http://127\.0\.0\.1:\d+`)
	for end := time.Now().Add(20 * time.Second); base == ""; base = address.FindString(log.String()) {
		if time.Now().After(end) {
			t.Fatalf("the server did not start: %s, %v", log, stop())
		}
		time.Sleep(5 * time.Millisecond)
	}
	return base, log, stop
}

// One command is enough for one person, also after a new version brought migrations.
func TestSingle(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	single := []string{"serve", "--single", "--data", dir, "--listen", "127.0.0.1:0"}
	get := func(base, path, want string) {
		t.Helper()
		r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, base+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != http.StatusOK || !strings.Contains(string(b), want) {
			t.Errorf("%s: %d %v %.300s", path, resp.StatusCode, err, b)
		}
	}
	base, _, stop := started(t, single...)
	get(base, "/api/v1/account", `"learner"`)
	// The commands for the content work with the same folder and no more settings, while the server runs.
	small := filepath.Join(t.TempDir(), "small.pack")
	smallPack(t, small)
	if err := run(t.Context(), []string{"pack", "add", small, "--data", dir}, none, nil, io.Discard, io.Discard); err != nil {
		t.Errorf("pack add: %v", err)
	}
	get(base, "/math/L1", "Lines in the plane")
	get(base, "/healthz", "ok")
	if err := stop(); err != nil {
		t.Fatal(err)
	}
	backups := func() []string { list, _ := filepath.Glob(filepath.Join(dir, "backups", "*.zip")); return list }
	if list := backups(); len(list) > 0 {
		t.Errorf("a new site has backups: %v", list)
	}

	// The same person comes back. A feature that was not there before has migrations, and the backup is older than them.
	base, _, stop = started(t, append(single, "--features", strings.Join(full.Parts(), ","))...)
	get(base, "/lists", "Learner")
	if err := stop(); err != nil {
		t.Fatal(err)
	}
	if list := backups(); len(list) != 1 {
		t.Errorf("the backups are %v", list)
	}

	for _, c := range []struct {
		want string
		args []string
	}{
		{"other computers can reach", []string{"--listen", ":0"}},
		{"cannot go together with url", []string{"--url", "https://learn.example"}},
		{"cannot go together with url", []string{"--proxies", "127.0.0.1"}},
	} {
		var out bytes.Buffer
		if err := run(t.Context(), append(single, c.args...), none, nil, io.Discard, &out); err == nil || !strings.Contains(out.String()+err.Error(), c.want) {
			t.Errorf("%v: %v %s", c.args, err, &out)
		}
	}
	if err := run(t.Context(), []string{"user", "add", "lan", "--data", dir}, none, strings.NewReader("a long secret of lan\n"), io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := run(t.Context(), single, none, nil, io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "without --single") {
		t.Errorf("a site of two people: %v", err)
	}
}

func TestReindex(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	do := func(want string, args ...string) {
		t.Helper()
		var out bytes.Buffer
		err := run(t.Context(), append(args, "--data", dir), none, nil, &out, &out)
		if got := fmt.Sprint(&out, err); !strings.Contains(got, want) {
			t.Errorf("%q: got %s, want %q", args, got, want)
		}
	}
	do("Run learn3 migrate", "reindex")
	do("search 0001", "migrate")
	do("The index is empty.", "reindex")
	do("this site has no search", "reindex", "--features", "account,blog")
}

func TestFeatures(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	var out bytes.Buffer
	if err := run(t.Context(), []string{"migrate", "--data", dir, "--features", "account, blog"}, none, nil, &out, io.Discard); err != nil || !strings.Contains(out.String(), "blog 0001") || strings.Contains(out.String(), "post ") {
		t.Errorf("migrate: %v\n%s", err, &out)
	}
	if err := run(t.Context(), []string{"pack", "list", "--data", dir, "--features", "account,blog"}, none, nil, io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "no library") {
		t.Errorf("pack: %v", err)
	}
	if err := run(t.Context(), []string{"migrate", "--data", dir, "--features", "blog"}, none, nil, io.Discard, &out); err == nil || !strings.Contains(out.String(), "blog needs account") {
		t.Errorf("a feature that needs another: %v\n%s", err, &out)
	}
}
