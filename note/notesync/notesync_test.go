package notesync_test

import (
	"fmt"
	"io/fs"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tamnd/learn3"
	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/account"
	"github.com/tamnd/learn3/account/accountapi"
	"github.com/tamnd/learn3/client"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/note"
	"github.com/tamnd/learn3/note/noteapi"
	"github.com/tamnd/learn3/note/notesync"
)

type world struct {
	*testing.T
	*note.Service
	kim    access.Viewer
	client *client.Client
	db     *db.DB
}

// forget deletes the old versions of a note, and wipe deletes all notes.
func (w *world) forget(n note.Note) { w.exec("DELETE FROM note_version WHERE note = ?", n.ID) }
func (w *world) wipe()              { w.exec("DELETE FROM note_note WHERE id > ?", 0) }

func (w *world) exec(query string, arg any) {
	w.Helper()
	err := w.db.Write(w.Context(), func(tx *db.Tx) error {
		_, err := tx.Exec(query, arg)
		return err
	})
	if err != nil {
		w.Fatal(err)
	}
}

func each(t *testing.T, fn func(w *world)) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		people, err := account.New(d, account.Options{SignUp: account.Open})
		if err != nil {
			t.Fatal(err)
		}
		notes, err := note.New(d, note.Options{People: people})
		if err != nil {
			t.Fatal(err)
		}
		api := accountapi.New(people, accountapi.Options{})
		app, err := learn3.New(learn3.Config{DB: d, Log: slog.New(slog.DiscardHandler), HTTP: httpx.Options{Authenticate: api.Authenticate}}, people, api, notes, noteapi.New(notes))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := app.Migrate(t.Context()); err != nil {
			t.Fatal(err)
		}
		srv := httptest.NewServer(app.Handler())
		t.Cleanup(srv.Close)
		kim, err := people.Add(t.Context(), "kim", "Kim", "a long secret of nobody", account.Member)
		if err != nil {
			t.Fatal(err)
		}
		_, token, err := people.NewToken(t.Context(), kim.ID, "sync", []string{noteapi.Read, noteapi.Write}, 30)
		if err != nil {
			t.Fatal(err)
		}
		c, err := client.New(srv.URL, token)
		if err != nil {
			t.Fatal(err)
		}
		fn(&world{T: t, Service: notes, kim: access.Viewer{User: kim.ID}, client: c, db: d})
	})
}

// folder is one computer of the person.
type folder struct {
	*world
	dir string
}

func (w *world) folder() *folder { return &folder{w, w.TempDir()} }

func (f *folder) write(name, text string) {
	f.Helper()
	p := filepath.Join(f.dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		f.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		f.Fatal(err)
	}
}

func (f *folder) read(name string) string {
	f.Helper()
	b, err := os.ReadFile(filepath.Join(f.dir, filepath.FromSlash(name)))
	if err != nil {
		f.Fatal(err)
	}
	return string(b)
}

func (f *folder) edit(name, from, to string) {
	f.Helper()
	was := f.read(name)
	if !strings.Contains(was, from) {
		f.Fatalf("%s has no %q:\n%s", name, from, was)
	}
	f.write(name, strings.Replace(was, from, to, 1))
}

func (f *folder) remove(names ...string) {
	f.Helper()
	for _, name := range names {
		if err := os.Remove(filepath.Join(f.dir, name)); err != nil {
			f.Fatal(err)
		}
	}
}

func (f *folder) try(yes bool) (string, error) {
	root, err := os.OpenRoot(f.dir)
	if err != nil {
		f.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	var steps []string
	err = notesync.Sync(f.Context(), f.client, root, notesync.Options{Yes: yes, Report: func(s notesync.Step) {
		steps = append(steps, strings.TrimSpace(fmt.Sprintf("%s %s %s", s.Do, s.Path, s.Why)))
	}})
	slices.Sort(steps)
	return strings.Join(steps, "\n"), err
}

// sync checks the steps, and that the next sync has nothing to do. A note that waits is the only exception.
func (f *folder) sync(want ...string) {
	f.Helper()
	got, err := f.try(false)
	if err != nil || got != strings.Join(want, "\n") {
		f.Fatalf("the sync did\n%s\nand not\n%s\n%v", got, strings.Join(want, "\n"), err)
	}
	if again, err := f.try(false); err != nil || again != "" && !strings.HasPrefix(again, "waiting ") && !strings.HasPrefix(again, "skipped ") {
		f.Fatalf("the next sync did\n%s\n%v", again, err)
	}
}

func (f *folder) files() string {
	f.Helper()
	var out []string
	err := fs.WalkDir(os.DirFS(f.dir), ".", func(name string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() && d.Name() == ".learn3" {
			return fs.SkipDir
		}
		if err == nil && !d.IsDir() {
			out = append(out, name)
		}
		return err
	})
	if err != nil {
		f.Fatal(err)
	}
	return strings.Join(out, ", ")
}

func (w *world) one(name string) note.Note {
	w.Helper()
	n, err := w.Named(w.Context(), w.kim, name)
	if err != nil {
		w.Fatalf("%s: %v", name, err)
	}
	return n
}

func (w *world) save(name string, s note.Save) {
	w.Helper()
	n := w.one(name)
	if s.Version == 0 {
		s.Version = n.Version
	}
	if _, err := w.Save(w.Context(), w.kim, n.ID, s); err != nil {
		w.Fatal(err)
	}
}

func (w *world) text(name, text string) { w.Helper(); w.save(name, note.Save{Text: &text}) }

const vault = `---
aliases: [Rank of a matrix]
cssclass: wide
---
The rank #linear

two

three
`

func TestTwoComputers(t *testing.T) {
	each(t, func(w *world) {
		home, work := w.folder(), w.folder()
		home.write("algebra/Rank.md", vault)
		home.write("2027-03-01.md", "Today\n")
		home.write("picture.png", "x")
		home.write(".obsidian/notes.md", "x")
		home.sync("added 2027-03-01.md", "added algebra/Rank.md")
		if home.read("algebra/Rank.md") != vault {
			t.Errorf("the first sync changed a file:\n%s", home.read("algebra/Rank.md"))
		}
		if n := w.one("rank-of-a-matrix"); n.Title != "Rank" || n.Front != "cssclass: wide\n" || n.Text != "The rank #linear\n\ntwo\n\nthree" {
			t.Errorf("the note is %+v", n)
		}
		if n := w.one("2027-03-01"); n.Kind != note.Log {
			t.Errorf("the day is %+v", n)
		}
		work.sync("got 2027-03-01.md", "got Rank.md")
		if s := work.read("Rank.md"); !strings.HasPrefix(s, "---\ncssclass: wide\ntitle: \"Rank\"\nlearn3: ") || !strings.HasSuffix(s, "three\n") {
			t.Errorf("the file is\n%s", s)
		}

		// Both computers change other lines, and the site joins them.
		home.edit("algebra/Rank.md", "two", "TWO")
		home.sync("sent algebra/Rank.md")
		work.edit("Rank.md", "three", "THREE")
		work.sync("sent Rank.md")
		if s := work.read("Rank.md"); !strings.Contains(s, "TWO\n\nTHREE\n") {
			t.Errorf("the joined file is\n%s", s)
		}
		home.sync("got algebra/Rank.md")
		if s := home.read("algebra/Rank.md"); !strings.Contains(s, "TWO\n\nTHREE\n") || !strings.Contains(s, `aliases: ["Rank of a matrix"]`) {
			t.Errorf("the joined file is\n%s", s)
		}

		// The lines at the top, the title and a pin.
		home.edit("algebra/Rank.md", "cssclass: wide", "cssclass: small")
		home.edit("algebra/Rank.md", `title: "Rank"`, `title: "Rank and nullity"`)
		home.sync("sent algebra/Rank.md")
		yes := true
		w.save("rank", note.Save{Pinned: &yes})
		work.sync("got Rank.md")
		if s := work.read("Rank.md"); !strings.Contains(s, "cssclass: small\ntitle: \"Rank and nullity\"\n") || !strings.Contains(s, "pinned: true\naliases: [\"Rank\"]\n") {
			t.Errorf("the file is\n%s", s)
		}
		work.edit("Rank.md", "pinned: true", "pinned: false")
		work.sync("sent Rank.md")
		if w.one("rank").Pinned {
			t.Error("the note still has its pin")
		}

		// A move, also with an edit, is not a new note.
		if err := os.Rename(filepath.Join(work.dir, "Rank.md"), filepath.Join(work.dir, "Other.md")); err != nil {
			t.Fatal(err)
		}
		work.edit("Other.md", "TWO", "2")
		work.sync("sent Other.md")
		if err := os.Rename(filepath.Join(home.dir, "2027-03-01.md"), filepath.Join(home.dir, "algebra/day.md")); err != nil {
			t.Fatal(err)
		}
		home.sync("got algebra/Rank.md", "sent algebra/day.md")
		if n := w.one("day"); n.Text != "Today" || n.ID != w.one("2027-03-01").ID {
			t.Errorf("the note that moved is %+v", n)
		}
	})
}

func TestConflict(t *testing.T) {
	each(t, func(w *world) {
		f := w.folder()
		f.write("Rank.md", "one\n\ntwo\n")
		f.sync("added Rank.md")
		w.text("rank", "one\n\nSITE")
		f.write("Rank.md", "one\n\nFILE\n")
		f.sync("conflict Rank.md Rank (server).md")
		if s := f.read("Rank (server).md"); !strings.Contains(s, "one\n\nSITE\n") || strings.Contains(s, "learn3:") {
			t.Errorf("the second file is\n%s", s)
		}
		if f.read("Rank.md") != "one\n\nFILE\n" || w.one("rank").Text != "one\n\nSITE" {
			t.Error("a conflict changed a text")
		}
		// It waits, also when the site goes on.
		w.text("rank", "zero\n\none\n\nSITE")
		f.sync("waiting Rank.md Rank (server).md")
		f.write("Rank.md", "one\n\nBOTH\n")
		f.remove("Rank (server).md")
		f.sync("sent Rank.md")
		if s := w.one("rank").Text; s != "zero\n\none\n\nBOTH" || !strings.HasSuffix(f.read("Rank.md"), "\n"+s+"\n") {
			t.Errorf("the text is %q, and the file is\n%s", s, f.read("Rank.md"))
		}
		if f.files() != "Rank.md" {
			t.Errorf("the files are %s", f.files())
		}
	})
}

// The site forgets some old versions, but the folder knows the text of the last sync.
func TestOldBase(t *testing.T) {
	each(t, func(w *world) {
		f := w.folder()
		f.write("Rank.md", "one\n\ntwo\n\nthree\n")
		f.sync("added Rank.md")
		n := w.one("rank")
		for i := range 3 {
			w.text("rank", fmt.Sprintf("one %d\n\ntwo\n\nthree", i))
		}
		w.forget(n)
		f.write("Rank.md", "one\n\ntwo\n\nthree\n\nfour\n")
		f.sync("sent Rank.md")
		if s := w.one("rank").Text; s != "one 2\n\ntwo\n\nthree\n\nfour" {
			t.Errorf("the text is %q", s)
		}
	})
}

func TestDelete(t *testing.T) {
	each(t, func(w *world) {
		f := w.folder()
		for _, name := range []string{"a", "b", "c", "d", "e", "g", "h", "i"} {
			f.write(name+".md", "text of "+name+"\n")
		}
		if _, err := f.try(false); err != nil {
			t.Fatal(err)
		}
		gone := func(name string) {
			t.Helper()
			if err := w.Delete(t.Context(), w.kim, w.one(name).ID); err != nil {
				t.Fatal(err)
			}
		}
		f.remove("a.md", "b.md")
		w.text("b", "new")
		gone("c")
		gone("d")
		f.write("d.md", "text of d\n\nmore\n")
		f.sync("binned a.md", "got b.md", "removed c.md", "sent d.md")
		if s := f.read(".learn3/bin/c.md"); s != "text of c\n" {
			t.Errorf("the file in the bin is %q", s)
		}
		if n := w.one("d"); n.Text != "text of d\n\nmore" || !n.Deleted.IsZero() {
			t.Errorf("the note is %+v", n)
		}
		if _, err := w.Named(t.Context(), w.kim, "a"); err == nil {
			t.Error("the note a is still there")
		}

		// The site forgot everything, and only one file is new.
		w.wipe()
		f.write("e.md", "text of e\n\nmore\n")
		if _, err := f.try(false); err == nil || !strings.Contains(err.Error(), "are not on the site any more") {
			t.Errorf("the error is %v", err)
		}
		if got, err := f.try(true); err != nil || got != "added e.md\nremoved b.md\nremoved d.md\nremoved g.md\nremoved h.md\nremoved i.md" {
			t.Errorf("the sync did\n%s\n%v", got, err)
		}
		f.write("g.md", "x\n")
		f.sync("added g.md")
		f.remove("e.md", "g.md")
		if _, err := f.try(false); err == nil || !strings.Contains(err.Error(), "2 of 2 notes have no file") {
			t.Errorf("the error is %v", err)
		}
		if got, err := f.try(true); err != nil || got != "binned e.md\nbinned g.md" {
			t.Errorf("the sync did\n%s\n%v", got, err)
		}
	})
}

// A folder that lost its state finds its notes again.
func TestAgain(t *testing.T) {
	each(t, func(w *world) {
		f := w.folder()
		f.write("plain.md", "no lines at the top\n")
		f.write("2027-03-01.md", "Today\n")
		if _, err := w.Create(t.Context(), w.kim, note.Draft{Title: "Kernel", Text: "k"}); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Create(t.Context(), w.kim, note.Draft{Title: "Image", Text: "i"}); err != nil {
			t.Fatal(err)
		}
		f.sync("added 2027-03-01.md", "added plain.md", "got Image.md", "got Kernel.md")
		if err := os.RemoveAll(filepath.Join(f.dir, ".learn3")); err != nil {
			t.Fatal(err)
		}
		f.edit("Kernel.md", "\nk\n", "\nK\n")
		f.sync("added plain.md", "conflict Kernel.md Kernel (server).md")
		if w.one("kernel").Text != "k" {
			t.Error("the note changed")
		}
	})
}

func TestSkipped(t *testing.T) {
	each(t, func(w *world) {
		f := w.folder()
		f.write("long.md", strings.Repeat("x", note.MaxText+1))
		f.write("huge.md", strings.Repeat("x", 1<<20+1))
		f.write("a.md", "---\ntitle: Same\n---\ntext\n")
		f.write("b.md", "---\ntitle: Same\n---\ntext\n")
		got, err := f.try(false)
		if err != nil || !strings.Contains(got, "added a.md\nadded b.md\nskipped huge.md a file has at most 1 MB\nskipped long.md ") {
			t.Errorf("the sync did\n%s\n%v", got, err)
		}
		f.write("c.md", "---\ntitle: Same\n---\ntext\n")
		f.write("a.md", strings.Repeat("x", 1<<20+1))
		got, err = f.try(false)
		if err != nil || !strings.HasPrefix(got, "skipped a.md a file has at most 1 MB\nskipped c.md it has the same title and the same text as ") {
			t.Errorf("the sync did\n%s\n%v", got, err)
		}
		if n := w.one("same"); !n.Deleted.IsZero() {
			t.Error("a file that is too large put its note in the bin")
		}
	})
}

func TestOtherSite(t *testing.T) {
	each(t, func(w *world) {
		f := w.folder()
		f.write("a.md", "x\n")
		f.sync("added a.md")
		root, err := os.OpenRoot(f.dir)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = root.Close() }()
		if site, err := notesync.Site(root); err != nil || site != w.client.Site() {
			t.Errorf("the site is %q, %v", site, err)
		}
		other, err := client.New("https://other.example", "")
		if err != nil {
			t.Fatal(err)
		}
		if err := notesync.Sync(t.Context(), other, root, notesync.Options{}); err == nil || !strings.Contains(err.Error(), "belongs to") {
			t.Errorf("the error is %v", err)
		}
	})
}

func TestFileName(t *testing.T) {
	long := strings.Repeat("ộ", 100)
	for title, want := range map[string]string{
		"Rank: the idea": "Rank the idea",
		"a/b\\c":         "a b c",
		"..":             "other",
		"???":            "other",
		".hidden":        "hidden",
		"CON":            "_CON",
		"com1.x":         "_com1.x",
		"Hạng của A":     "Hạng của A",
		long:             long[:150],
	} {
		if got := notesync.FileName(title, "other"); got != want {
			t.Errorf("%q gives %q and not %q", title, got, want)
		}
	}
}
