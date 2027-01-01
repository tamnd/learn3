package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/blob"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/id"
)

// command runs a command and returns its output with its error.
func command(t *testing.T, input string, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	err := run(t.Context(), args, none, strings.NewReader(input), &out, &out)
	return fmt.Sprint(&out, err)
}

func has(t *testing.T, got string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Fatalf("got %s, want %q", got, w)
		}
	}
}

func put(t *testing.T, name, text string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestSettingsFile(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "site.toml")
	read := func(text string, env map[string]string, args ...string) (settings, string) {
		put(t, file, text)
		var out bytes.Buffer
		s, err := settingsFrom("serve", append(args, "--config", file), func(k string) string { return env[k] }, &out)
		return s, fmt.Sprint(&out, err)
	}
	s, text := read("data = 'here'\nname = 'Study'\nlisten = ':1'\nlog = 'json'\ninsecure = true\nproxies = ['10.0.0.0/8', '::1']\nbackups = ''", map[string]string{"LEARN3_LISTEN": ":2", "LEARN3_LOG": "text"}, "--log", "json")
	if s.data != filepath.Join(dir, "here") || s.name != "Study" || s.listen != ":2" || s.log != "json" || !s.insecure || len(s.nets) != 2 || s.backups != "" {
		t.Errorf("got %+v, %s", s, text)
	}
	for in, want := range map[string]string{
		"sign_up = 'open'":                `no setting "sign_up". The nearest name is "signup"`,
		"databse = 'x'":                   `"database"`,
		"name = 5":                        "the value of name must be a text",
		"name = ":                         "the settings file",
		"insecure = 'maybe'":              "insecure in " + file,
		"[signup]\nmode = 'open'":         "the value of signup",
		"signup = 'all'":                  `not "all"`,
		"proxies = ['10.0.0.0/8','home']": `"home"`,
	} {
		_, got := read(in, nil)
		has(t, got, want)
	}
}

func TestSettingsWithoutRights(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("this user can read each file")
	}
	t.Chdir(t.TempDir())
	put(t, settingsFile, "")
	if err := os.Chmod(settingsFile, 0); err != nil {
		t.Fatal(err)
	}
	has(t, command(t, "", "doctor"), "permission denied", "name the file with --config")
}

func TestInit(t *testing.T) {
	t.Chdir(t.TempDir())
	const secret = "a long secret of nobody\n"
	has(t, command(t, "short\n", "init", "--owner", "kim"), "at least 10 characters")
	if exists(settingsFile) {
		t.Fatal("the file is there after an error")
	}
	has(t, command(t, secret, "init", "--owner", "@kim", "--name", `The "Study" room`, "--proxies", "127.0.0.1, ::1", "--url", "https://Learn.example/"),
		"The settings are in learn3.toml", "migrations ran", "@kim has an account and the role owner", "learn3 serve\n")
	b, err := os.ReadFile(settingsFile)
	if err != nil {
		t.Fatal(err)
	}
	has(t, string(b), "# The folder for all files of learn3.\ndata = \"data\"\n", `proxies = ["127.0.0.1", "::1"]`, "insecure = false", `url = "https://learn.example"`)
	s, err := settingsFrom("serve", nil, none, io.Discard)
	if err != nil || !s.found || s.name != `The "Study" room` || s.data != "data" || len(s.nets) != 2 {
		t.Errorf("got %+v, %v", s, err)
	}
	has(t, command(t, secret, "init", "--owner", "lan"), "is there already")
	has(t, command(t, "", "migrate"), "0 migrations ran")
	has(t, command(t, "", "user", "role", "kim", "--role", "member"), "the role member")

	// A file in another folder has the complete path of the data.
	if err := os.Mkdir("etc", 0o700); err != nil {
		t.Fatal(err)
	}
	has(t, command(t, "", "init", "--config", "etc/two.toml", "--data", "two"), "learn3 user add <handle> --role owner --config etc/two.toml")
	has(t, command(t, "", "migrate", "--config", "etc/two.toml"), "0 migrations ran")
	if !exists("two/learn3.db") || exists("etc/two") {
		t.Error("the data is in the wrong folder")
	}
}

// siteWith makes a site with one person and some pictures, and returns its folder and the names of the pictures.
func siteWith(t *testing.T, texts ...string) (dir string, names []string) {
	t.Helper()
	dir = filepath.Join(t.TempDir(), "data")
	has(t, command(t, "a long secret of nobody\n", "init", "--config", filepath.Join(filepath.Dir(dir), "learn3.toml"), "--data", dir, "--owner", "kim"), "the role owner")
	return dir, pictureIn(t, dir, texts...)
}

func pictureIn(t *testing.T, dir string, texts ...string) (names []string) {
	t.Helper()
	files, err := blob.NewFolder(filepath.Join(dir, pictures))
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	for _, text := range texts {
		info, err := files.Put(t.Context(), strings.NewReader(text))
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, info.Name)
	}
	return names
}

func picturePath(dir, name string) string { return filepath.Join(dir, pictures, name[:2], name) }

func TestBackupAndRestore(t *testing.T) {
	dir, names := siteWith(t, "one", "two")
	got := command(t, "", "backup", "--data", dir, "--verify")
	has(t, got, "has the database and 2 pictures", "The backup is complete")
	backups := filepath.Join(dir, "backups")
	list, err := backupsIn(backups)
	if err != nil || len(list) != 1 {
		t.Fatalf("got %q, %v", list, err)
	}
	file := filepath.Join(backups, list[0])
	rest, err := os.ReadDir(backups)
	if err != nil || len(rest) != 2 {
		t.Errorf("the folder has %v, %v", rest, err)
	}

	has(t, command(t, "", "restore", file, "--data", dir), "there is a database already")
	other := filepath.Join(t.TempDir(), "new", "place")
	has(t, command(t, "", "restore", file, "--data", other), "has the database and 2 pictures", "Run learn3 migrate")
	has(t, command(t, "", "migrate", "--data", other), "0 migrations ran")
	has(t, command(t, "a long secret of nobody", "user", "add", "kim", "--data", other), "somebody has this user name")
	for _, name := range names {
		if !exists(picturePath(other, name)) {
			t.Errorf("the picture %s is not there", name)
		}
	}

	// A picture that is damaged or lost in the backup is an error, and the rest comes back.
	put(t, picturePath(backups, names[0]), "other")
	if err := os.Remove(picturePath(backups, names[1])); err != nil {
		t.Fatal(err)
	}
	if err := verify(t.Context(), file); err == nil || !strings.Contains(err.Error(), "2 of 2 pictures") {
		t.Errorf("verify = %v", err)
	}
	third := filepath.Join(t.TempDir(), "third")
	has(t, command(t, "", "restore", file, "--data", third), "the database is back, but 2 of 2 pictures")
	has(t, command(t, "", "migrate", "--data", third), "0 migrations ran")

	put(t, file, "no zip file")
	has(t, command(t, "", "restore", file, "--data", filepath.Join(t.TempDir(), "x")), "the backup "+file)
}

// TestRestoreErasesAgain deletes an account after a backup, and brings the backup back. The person must not come back with it.
func TestRestoreErasesAgain(t *testing.T) {
	dir, _ := siteWith(t)
	has(t, command(t, "a long secret of nobody", "user", "add", "lan", "--data", dir), "lan")
	command(t, "", "backup", "--data", dir)
	backups := filepath.Join(dir, "backups")
	list, err := backupsIn(backups)
	if err != nil || len(list) != 1 {
		t.Fatalf("got %q, %v", list, err)
	}
	in := func(dir string, fn func(s settings, site *site)) {
		t.Helper()
		s, err := settingsFrom("serve", []string{"--data", dir}, none, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		site, err := open(t.Context(), s, slog.New(slog.DiscardHandler))
		if err != nil {
			t.Fatal(err)
		}
		defer site.Close()
		fn(s, site)
	}
	var lan id.ID
	in(dir, func(s settings, site *site) {
		who, err := accountsIn(t, site)
		if err != nil {
			t.Fatal(err)
		}
		lan = who["lan"]
		if err := site.App.Erase(t.Context(), lan); err != nil {
			t.Fatal(err)
		}
		if err := site.App.Bus().Drain(t.Context()); err != nil {
			t.Fatal(err)
		}
		if len(s.erased()) != 2 {
			t.Errorf("the file is at %v", s.erased())
		}
		for _, name := range s.erased() {
			if got, err := readErased(name); err != nil || len(got) != 1 || got[0].Person != lan {
				t.Errorf("%s has %v, %v", name, got, err)
			}
		}
	})

	other := filepath.Join(t.TempDir(), "new")
	has(t, command(t, "", "restore", filepath.Join(backups, list[0]), "--data", other), "deletes again the accounts")
	in(other, func(s settings, site *site) {
		if who, err := accountsIn(t, site); err != nil || len(who) != 2 {
			t.Fatalf("the backup has %v, %v", who, err)
		}
		for range 2 { // the second start has nothing to do
			if err := eraseAgain(t.Context(), s, site, slog.New(slog.DiscardHandler)); err != nil {
				t.Fatal(err)
			}
			if who, err := accountsIn(t, site); err != nil || len(who) != 1 || who["lan"] == lan {
				t.Errorf("after the start the site has %v, %v", who, err)
			}
		}
		if got, err := readErased(filepath.Join(other, "backups", erasedFile)); err != nil || len(got) != 1 {
			t.Errorf("next to the new backups is %v, %v", got, err)
		}
	})
}

// accountsIn returns the accounts of a site.
func accountsIn(t *testing.T, site *site) (map[string]id.ID, error) {
	who := map[string]id.ID{}
	return who, site.db.Read(t.Context(), func(tx *db.Tx) error {
		list, err := tx.All[struct {
			ID     id.ID
			Handle string
		}]("SELECT id, handle FROM account_user")
		for _, u := range list {
			who[u.Handle] = u.ID
		}
		return err
	})
}

func TestErasedFile(t *testing.T) {
	name := filepath.Join(t.TempDir(), "backups", erasedFile)
	if err := addErased(name); err != nil || exists(name) {
		t.Errorf("a file without a person: %v", err)
	}
	at := time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC)
	kim, lan := gone{id.At(at), at}, gone{id.At(at.Add(time.Hour)), at.Add(time.Hour)}
	for _, list := range [][]gone{{kim}, {kim, lan}, {{lan.Person, at.Add(time.Minute)}}} {
		if err := addErased(name, list...); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := readErased(name); err != nil || !slices.Equal(got, []gone{kim, lan}) {
		t.Errorf("got %v, %v", got, err)
	}
	// The server must not start with a file that it cannot read, because a person can come back.
	for _, bad := range []string{"kim\n", kim.Person.String() + "\n", kim.Person.String() + " today\n"} {
		put(t, name, erasedHead+bad)
		if _, err := readErased(name); err == nil || !strings.Contains(err.Error(), "line 2 of ") {
			t.Errorf("%q: %v", bad, err)
		}
		if err := addErased(name, lan); err == nil {
			t.Errorf("%q: the file with damage was written again", bad)
		}
	}
	dir, _ := siteWith(t)
	if err := os.MkdirAll(filepath.Join(dir, "backups"), 0o700); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(dir, "backups", erasedFile), "kim\n")
	has(t, command(t, "", "serve", "--data", dir, "--listen", "127.0.0.1:0"), "the accounts that people deleted: line 1 of ")
}

func TestBackupHasNoSecret(t *testing.T) {
	s, err := settingsFrom("backup", []string{"--database", "postgres://learn3:hidden@db/learn3?sslmode=disable", "--name", "Study", "--url", "https://learn.example", "--smtp", "smtps://post:covert@mail.example.org"}, none, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	s.data = t.TempDir()
	files, err := blob.NewFolder(s.in(pictures))
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	name, a, err := s.writeBackup(t.Context(), files)
	if err != nil || a.Database != "postgres" {
		t.Fatal(a, err)
	}
	z, err := zip.OpenReader(name)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	if len(z.File) != 2 {
		t.Errorf("the backup has %d files", len(z.File))
	}
	f, err := z.Open(partSettings)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	has(t, string(b), `"postgres://learn3@db/learn3?sslmode=disable"`, `name = "Study"`, `"smtps://post@mail.example.org"`)
	if s.server.From() != "learn3@learn.example" {
		t.Errorf("the sender is %s", s.server.From())
	}
	if strings.Contains(string(b), "hidden") || strings.Contains(string(b), "covert") {
		t.Error("the password is in the backup")
	}
	has(t, command(t, "", "restore", name, "--data", t.TempDir()), "no database and 0 pictures", "Use pg_restore")
}

func TestDamagedPicture(t *testing.T) {
	dir, names := siteWith(t, "one", "two")
	put(t, picturePath(dir, names[0]), "other")
	has(t, command(t, "", "backup", "--data", dir, "--verify"), "and 1 picture\n", "leaves out 1 picture with damage", names[0], "The backup is complete")
	has(t, command(t, "", "doctor", "--data", dir, "--quiet"), "the site has 1 picture with damage")
}

func TestKeep(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC) // a Sunday
	var list []string
	for h := range 24 * 60 / 6 { // 60 days with 4 backups a day
		list = append(list, backupName(now.Add(-time.Duration(h)*6*time.Hour)))
	}
	got := slices.Sorted(maps.Keys(keep(list, now)))
	want := []string{
		"learn3-20261206-180000.zip", // the end of the week, three weeks ago
		"learn3-20261213-180000.zip",
		"learn3-20261220-180000.zip",
		"learn3-20261221-180000.zip",
		"learn3-20261222-180000.zip",
		"learn3-20261223-180000.zip",
		"learn3-20261224-180000.zip",
		"learn3-20261225-180000.zip", // from here all of them
		"learn3-20261226-000000.zip",
		"learn3-20261226-060000.zip",
		"learn3-20261226-120000.zip",
		"learn3-20261226-180000.zip",
		"learn3-20261227-000000.zip",
		"learn3-20261227-060000.zip",
		"learn3-20261227-120000.zip",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %s", strings.Join(got, "\n"))
	}
}

func TestCleanBackups(t *testing.T) {
	dir, names := siteWith(t, "one", "two")
	files, err := blob.NewFolder(filepath.Join(dir, pictures))
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	s, err := settingsFrom("serve", []string{"--data", dir}, none, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	backups := s.in(s.backups)
	first, _, err := s.writeBackup(t.Context(), files)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	old := filepath.Join(backups, backupName(now.AddDate(-1, 0, 0)))
	if err := os.Rename(first, old); err != nil {
		t.Fatal(err)
	}
	// The site loses a picture, and the newer backups are of a time without it.
	if err := os.Remove(picturePath(dir, names[0])); err != nil {
		t.Fatal(err)
	}
	last, _, err := s.writeBackup(t.Context(), files)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(last)
	if err != nil {
		t.Fatal(err)
	}
	for week := range 4 {
		put(t, filepath.Join(backups, backupName(now.AddDate(0, 0, -7*week-7))), string(b))
	}
	for day := range 7 {
		put(t, filepath.Join(backups, backupName(now.AddDate(0, 0, -day-1))), string(b))
	}
	past := now.Add(-48 * time.Hour)
	work := filepath.Join(backups, workFolder+"1")
	mine := filepath.Join(backups, "mine.zip")
	put(t, mine, "")
	if err := os.Mkdir(work, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{work, picturePath(backups, names[0]), picturePath(backups, names[1])} {
		if err := os.Chtimes(f, past, past); err != nil {
			t.Fatal(err)
		}
	}
	if err := cleanBackups(t.Context(), backups, now); err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]bool{old: false, last: true, mine: true, work: false, picturePath(backups, names[0]): false, picturePath(backups, names[1]): true} {
		if exists(file) != want {
			t.Errorf("%s is there: %v, want %v", file, !want, want)
		}
	}
	if err := verify(t.Context(), last); err != nil {
		t.Error(err)
	}
}

func TestNightly(t *testing.T) {
	dir, _ := siteWith(t, "one")
	s, err := settingsFrom("serve", []string{"--data", dir}, none, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	log := new(screen)
	site, err := open(t.Context(), s, newLog("text", log))
	if err != nil {
		t.Fatal(err)
	}
	defer site.Close()
	jobs := nightly{s, site.files, newLog("text", log)}.Jobs()
	if len(jobs) != 1 {
		t.Fatalf("got %d jobs", len(jobs))
	}
	if err := jobs[0].Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	has(t, log.String(), "backup is ready", "pictures=1")
	s.backups = ""
	if jobs := (nightly{s: s}).Jobs(); len(jobs) != 0 {
		t.Errorf("got %d jobs without a folder", len(jobs))
	}
}

func TestDoctor(t *testing.T) {
	ready := true
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/readyz" || !ready {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer server.Close()
	listen := strings.TrimPrefix(server.URL, "http://")
	dir, _ := siteWith(t)
	look := func(more ...string) string {
		t.Helper()
		return command(t, "", append([]string{"doctor", "--data", dir, "--listen", listen}, more...)...)
	}
	change := func(q string, args ...any) {
		t.Helper()
		s := settings{data: dir, database: "sqlite:learn3.db"}
		addr, _ := s.address()
		d, err := db.Open(t.Context(), addr)
		if err != nil {
			t.Fatal(err)
		}
		defer d.Close()
		err = d.Write(t.Context(), func(tx *db.Tx) error { _, err := tx.Exec(q, args...); return err })
		if err != nil {
			t.Fatal(err)
		}
	}
	for line := range strings.Lines(look()) {
		// The disk of the computer that runs the test can be full.
		if strings.HasPrefix(line, "problem") && !strings.HasPrefix(line, "problem  disk") {
			t.Error(line)
		}
	}
	has(t, look(), "ok       database", "ok       events", "ok       jobs", "the site is new", "ok       server")
	has(t, look("--insecure", "--listen", "0.0.0.0:1"), "passwords go over the network", "problem  server")
	has(t, look(), "because the setting url is empty")
	has(t, look("--url", "http://learn.example"), "is not HTTPS with a name")
	has(t, look("--url", "https://learn.example"), "they belong to https://learn.example", "ok       database") // learn3 migrate does not know the address, and it made all tables
	has(t, look("--backups", ""), "there is no folder for backups")
	has(t, look(), "because the setting smtp is empty")
	has(t, look("--url", "https://learn.example", "--smtp", "smtp://post:covert@127.0.0.1:1"), "problem  mail", "the mail server 127.0.0.1:1")

	ready = false
	has(t, look("--quiet"), "is not ready")
	has(t, look("--server"), "is not ready")
	ready = true
	if got := look("--server"); strings.TrimSpace(got) != "<nil>" {
		t.Error(got)
	}

	change("UPDATE migration SET at = ?", time.Now().Add(-48*time.Hour))
	has(t, look(), "there is no backup in")
	has(t, command(t, "", "backup", "--data", dir), "has the database")
	has(t, look(), "ok       backup")

	change("INSERT INTO event (kind, actor, object, about, author, aud, aud_id, at, data) VALUES ('post.created', 1, 'post:1', '', 1, 2, 0, ?, '{}')", time.Now().Add(-time.Hour))
	has(t, look(), "did not read 2 events, and the oldest waits for 60 minutes")
	change("INSERT INTO event_failed (reader, seq, error, at) SELECT 'moderate.filter', 1, 'x', 0")
	has(t, look(), "moderate.filter gave up on 1 event.")
	change("INSERT INTO job (name, next, until, last, tries, error) VALUES ('backup.night', 0, 0, 0, 3, 'the disk is full')")
	has(t, look(), "backup.night failed 3 times: the disk is full")
	change("UPDATE account_user SET role = 0")
	has(t, look(), "there is no owner")
	change("DELETE FROM migration WHERE feature = 'tag'")
	has(t, look(), "Run learn3 migrate")

	dir = filepath.Join(t.TempDir(), "nothing")
	has(t, look(), "Is this the right folder?")
	if exists(dir) {
		t.Error("doctor made a folder")
	}
	dir = t.TempDir()
	has(t, look(), "there is no file")
}
