package note

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/pace"
	"github.com/tamnd/learn3/ref"
)

var (
	kim = access.Viewer{User: 1}
	lan = access.Viewer{User: 2}
)

type world struct {
	*Service
	t   *testing.T
	ctx context.Context
	d   *db.DB
	now time.Time

	people people
}

type others = access.People

// people are the open accounts.
type people struct {
	others
	closed id.ID
}

func (p *people) People(_ context.Context, ids []id.ID) (map[id.ID]access.Person, error) {
	out := map[id.ID]access.Person{}
	for _, x := range ids {
		if x != p.closed {
			out[x] = access.Person{ID: x, Handle: fmt.Sprint("person", x)}
		}
	}
	return out, nil
}

func each(t *testing.T, fn func(w *world)) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		w := &world{t: t, d: d, ctx: t.Context(), now: time.Date(2027, 3, 1, 9, 0, 0, 0, time.UTC)}
		var err error
		// The library of this test has one concept.
		cards := func(_ context.Context, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
			out := map[ref.Ref]ref.Card{}
			for _, r := range refs {
				if r == (ref.Ref{Kind: ref.Concept, Key: "math/kernel"}) {
					out[r] = ref.Card{Ref: r, Title: "kernel", URL: "/math/concept/kernel"}
				}
			}
			return out, nil
		}
		w.Service, err = New(d, Options{People: &w.people, Cards: cards, Subject: "math", Now: func() time.Time { return w.now }, Pace: &pace.Limiter{PerMinute: 1e6, Burst: 1e6}})
		if err != nil {
			t.Fatal(err)
		}
		fn(w)
	}, db.Set{Feature: "note", FS: files}, event.Migrations, access.Migrations)
}

func (w *world) create(title, text string) Note {
	w.t.Helper()
	w.now = w.now.Add(time.Second)
	n, err := w.Create(w.ctx, kim, Draft{Title: title, Text: text})
	if err != nil {
		w.t.Fatal(err)
	}
	return n
}

func (w *world) save(n Note, version int, text string) Note {
	w.t.Helper()
	w.now = w.now.Add(time.Second)
	n, err := w.Save(w.ctx, kim, n.ID, Save{Version: version, Text: &text})
	if err != nil {
		w.t.Fatal(err)
	}
	return n
}

func (w *world) kind(err error, want errs.Kind) {
	w.t.Helper()
	if err == nil || errs.KindOf(err) != want {
		w.t.Errorf("the error is %v, want the kind %v", err, want)
	}
}

func titles(notes []Note) string {
	var out []string
	for _, n := range notes {
		out = append(out, n.Title)
	}
	return strings.Join(out, ", ")
}

func TestCreate(t *testing.T) {
	each(t, func(w *world) {
		n := w.create("  Rank  of a matrix ", "The rank is $r$. #linear-algebra")
		if n.Title != "Rank of a matrix" || n.Name != "rank-of-a-matrix" || n.Kind != Page || n.Version != 1 || n.Start != `The rank is <code class="tex">r</code>. #linear-algebra` {
			t.Errorf("the note is %+v", n)
		}
		if n := w.create("", "# The kernel\n\nIt is a subspace."); n.Title != "The kernel" {
			t.Errorf("the title from the text is %q", n.Title)
		}
		_, err := w.Create(w.ctx, kim, Draft{Title: "???"})
		w.kind(err, errs.Invalid)
		_, err = w.Create(w.ctx, kim, Draft{Title: "long", Text: strings.Repeat("a", MaxText+1)})
		w.kind(err, errs.Invalid)
		_, err = w.Create(w.ctx, access.Viewer{}, Draft{Title: "rank"})
		w.kind(err, errs.SignIn)

		got, err := w.Get(w.ctx, kim, n.ID)
		if err != nil || got.Text != "The rank is $r$. #linear-algebra" || !strings.Contains(got.HTML, "linear-algebra") {
			t.Errorf("Get gives %+v, %v", got, err)
		}
		for _, v := range []access.Viewer{lan, {}, {User: 3, Staff: true}} {
			_, err = w.Get(w.ctx, v, n.ID)
			w.kind(err, errs.NotFound)
		}
		cards, err := w.Resolve(w.ctx, lan, []ref.Ref{ref.Of(ref.Note, n.ID)})
		if err != nil || len(cards) != 0 {
			t.Errorf("another person gets the card %v, %v", cards, err)
		}
	})
}

func TestSave(t *testing.T) {
	each(t, func(w *world) {
		n := w.create("Rank", "one\n\ntwo\n\nthree")
		second := w.save(n, 1, "one\n\ntwo\n\nTHREE")
		if second.Version != 2 || second.Merged || !second.Saved.After(n.Saved) {
			t.Errorf("the second version is %+v", second)
		}
		// Another device still has version 1.
		third := w.save(n, 1, "ONE\n\ntwo\n\nthree")
		if third.Text != "ONE\n\ntwo\n\nTHREE" || !third.Merged || third.Version != 3 {
			t.Errorf("the joined text is %+v", third)
		}
		clash := "one\n\ntwo\n\ndrei"
		_, err := w.Save(w.ctx, kim, n.ID, Save{Version: 1, Text: &clash})
		w.kind(err, errs.Conflict)
		if now, _ := w.Get(w.ctx, kim, n.ID); now.Text != third.Text {
			t.Errorf("a clash changed the text to %q", now.Text)
		}
		// The same text makes no version, and neither does a pin.
		if again := w.save(n, 3, third.Text); again.Version != 3 {
			t.Errorf("the same text has version %d", again.Version)
		}
		yes := true
		pinned, err := w.Save(w.ctx, kim, n.ID, Save{Version: 3, Pinned: &yes})
		if err != nil || !pinned.Pinned || pinned.Version != 3 {
			t.Errorf("the pinned note is %+v, %v", pinned, err)
		}
		if list, err := w.Pinned(w.ctx, kim); err != nil || titles(list) != "Rank" {
			t.Errorf("the pinned notes are %v, %v", list, err)
		}
		_, err = w.Save(w.ctx, kim, n.ID, Save{Version: 9, Text: &clash})
		w.kind(err, errs.Invalid)
		_, err = w.Save(w.ctx, lan, n.ID, Save{Version: 3, Text: &clash})
		w.kind(err, errs.NotFound)

		// A device with an old title does not put it back.
		title, old := "Rank and nullity", "Rank"
		if _, err := w.Save(w.ctx, kim, n.ID, Save{Version: 3, Title: &title}); err != nil {
			t.Fatal(err)
		}
		text := third.Text + "\n\nfour"
		last, err := w.Save(w.ctx, kim, n.ID, Save{Version: 3, Title: &old, Text: &text})
		if err != nil || last.Title != title || last.Text != text || last.Version != 5 {
			t.Errorf("the last version is %+v, %v", last, err)
		}

		versions, err := w.Versions(w.ctx, kim, n.ID)
		if err != nil || len(versions) != 4 || versions[0].N != 4 || versions[3].N != 1 || versions[0].Text != "" {
			t.Errorf("the versions are %+v, %v", versions, err)
		}
		first, err := w.Version(w.ctx, kim, n.ID, 1)
		if err != nil || first.Text != "one\n\ntwo\n\nthree" || first.Title != "Rank" || !first.At.Equal(n.Saved) {
			t.Errorf("version 1 is %+v, %v", first, err)
		}
		_, err = w.Version(w.ctx, lan, n.ID, 1)
		w.kind(err, errs.NotFound)
	})
}

// Many devices save at the same time, and each one adds its own line in its own place.
func TestSaveAtOnce(t *testing.T) {
	each(t, func(w *world) {
		const devices = 8
		var lines []string
		for i := range devices {
			lines = append(lines, fmt.Sprintf("place %d", i), "")
		}
		n := w.create("Rank", strings.Join(lines, "\n"))
		var wg sync.WaitGroup
		for i := range devices {
			wg.Go(func() {
				text := strings.Replace(n.Text, fmt.Sprintf("place %d", i), fmt.Sprintf("device %d", i), 1)
				if _, err := w.Save(w.ctx, kim, n.ID, Save{Version: 1, Text: &text}); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		got, err := w.Get(w.ctx, kim, n.ID)
		if err != nil || got.Text != strings.ReplaceAll(n.Text, "place", "device") || got.Version != devices+1 {
			t.Errorf("version %d has the text %q, %v", got.Version, got.Text, err)
		}
	})
}

func TestDay(t *testing.T) {
	each(t, func(w *world) {
		n, err := w.Day(w.ctx, kim, "2027-03-01")
		if err != nil || n.Kind != Log || n.Title != "2027-03-01" {
			t.Fatalf("the page of the day is %+v, %v", n, err)
		}
		w.save(n, 1, "I read about the rank.")
		again, err := w.Day(w.ctx, kim, "2027-03-01")
		if err != nil || again.ID != n.ID || again.Text != "I read about the rank." {
			t.Errorf("the page of the same day is %+v, %v", again, err)
		}
		if other, err := w.Day(w.ctx, lan, "2027-03-01"); err != nil || other.ID == n.ID {
			t.Errorf("another person gets %+v, %v", other, err)
		}
		for _, bad := range []string{"", "2027-02-30", "today", "2027-3-1"} {
			_, err = w.Day(w.ctx, kim, bad)
			w.kind(err, errs.Invalid)
		}
	})
}

func TestLinks(t *testing.T) {
	each(t, func(w *world) {
		rank := w.create("Rank", "See [[kernel]] and [[image]] and [[physics/force]].")
		show := func(n Note) string {
			t.Helper()
			n, err := w.Get(w.ctx, kim, n.ID)
			if err != nil {
				t.Fatal(err)
			}
			if err := w.Finish(w.ctx, kim, doc.View{}, &n); err != nil {
				t.Fatal(err)
			}
			return n.HTML
		}
		html := show(rank)
		for _, want := range []string{`<a class="ref concept" href="/math/concept/kernel">kernel</a>`, `<a class="ref new" href="/notes/new?title=Image">image</a>`, `<span class="ref none">physics/force</span>`} {
			if !strings.Contains(html, want) {
				t.Errorf("the note has no %s: %s", want, html)
			}
		}
		// Your own note wins over the concept.
		kernel := w.create("Kernel", "What [[rank|the rank]] loses.")
		if html := show(rank); !strings.Contains(html, `<a class="ref note" href="/notes/`+kernel.ID.String()+`">kernel</a>`) {
			t.Errorf("the link does not go to the note: %s", html)
		}
		if l, err := w.Back(w.ctx, kim, kernel.ID, 0); err != nil || titles(l.Notes) != "Rank" {
			t.Errorf("the links to Kernel come from %v, %v", l, err)
		}
		// A link with the old title still works.
		title := "Null space"
		renamed, err := w.Save(w.ctx, kim, kernel.ID, Save{Version: 1, Title: &title})
		if err != nil || renamed.Name != "null-space" {
			t.Fatalf("the note with a new title is %+v, %v", renamed, err)
		}
		if n, err := w.Named(w.ctx, kim, "Kernel"); err != nil || n.ID != kernel.ID {
			t.Errorf("the old name gives %+v, %v", n, err)
		}
		if l, err := w.Back(w.ctx, kim, kernel.ID, 0); err != nil || titles(l.Notes) != "Rank" {
			t.Errorf("after the new title, the links come from %v, %v", l, err)
		}
		// A new note can take an old name, but not a name in use.
		if n := w.create("Kernel", ""); n.Name != "kernel" {
			t.Errorf("the new note has the name %q", n.Name)
		}
		if n := w.create("kernel!", ""); n.Name != "kernel-2" {
			t.Errorf("the second note has the name %q", n.Name)
		}
		_, err = w.Named(w.ctx, lan, "rank")
		w.kind(err, errs.NotFound)
		_, err = w.Back(w.ctx, lan, rank.ID, 0)
		w.kind(err, errs.NotFound)
	})
}

func TestList(t *testing.T) {
	each(t, func(w *world) {
		first := w.create("Note 0", "")
		for i := 1; i <= PageSize; i++ {
			w.create(fmt.Sprintf("Note %d", i), "text")
		}
		w.save(first, 1, "new")
		l, err := w.Notes(w.ctx, kim, 0)
		if err != nil || len(l.Notes) != PageSize || l.Notes[0].ID != first.ID || l.Notes[0].Text != "" || l.Notes[0].Start != "new" {
			t.Fatalf("the first part starts with %+v, %v", l.Notes[0], err)
		}
		if l, err = w.Notes(w.ctx, kim, l.Next); err != nil || titles(l.Notes) != "Note 1" || l.Next != 0 {
			t.Errorf("the second part is %v, next %v, %v", titles(l.Notes), l.Next, err)
		}
		if l, err := w.Notes(w.ctx, lan, 0); err != nil || len(l.Notes) != 0 {
			t.Errorf("another person sees %v, %v", l, err)
		}
		_, err = w.Notes(w.ctx, access.Viewer{}, 0)
		w.kind(err, errs.SignIn)
	})
}

func (w *world) count(table string) int {
	w.t.Helper()
	var n int
	err := w.d.Read(w.ctx, func(tx *db.Tx) (err error) {
		n, err = tx.One[int]("SELECT COUNT(*) FROM " + table)
		return err
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return n
}

func TestBin(t *testing.T) {
	each(t, func(w *world) {
		n := w.create("Rank", "See [[kernel]].")
		n = w.save(n, 1, "See [[kernel]] and [[image]].")
		w.kind(w.Delete(w.ctx, lan, n.ID), errs.NotFound)
		if err := w.Delete(w.ctx, kim, n.ID); err != nil {
			t.Fatal(err)
		}
		if l, _ := w.Notes(w.ctx, kim, 0); len(l.Notes) != 0 {
			t.Errorf("the list still has %v", titles(l.Notes))
		}
		if l, err := w.Bin(w.ctx, kim, 0); err != nil || titles(l.Notes) != "Rank" {
			t.Errorf("the bin has %v, %v", titles(l.Notes), err)
		}
		text := "new"
		_, err := w.Save(w.ctx, kim, n.ID, Save{Version: 2, Text: &text})
		w.kind(err, errs.Conflict)

		w.create("Rank", "")
		back, err := w.Restore(w.ctx, kim, n.ID)
		if err != nil || back.Name != "rank-2" || !back.Deleted.IsZero() {
			t.Errorf("the note from the bin is %+v, %v", back, err)
		}

		if err := w.Delete(w.ctx, kim, n.ID); err != nil {
			t.Fatal(err)
		}
		run := w.Jobs()[0].Run
		w.now = w.now.Add(29 * 24 * time.Hour)
		if err := run(w.ctx); err != nil || w.count("note_note") != 2 {
			t.Errorf("after 29 days there are %d notes, %v", w.count("note_note"), err)
		}
		w.now = w.now.Add(2 * 24 * time.Hour)
		if err := run(w.ctx); err != nil || w.count("note_note") != 1 || w.count("note_version") != 0 || w.count("note_link") != 0 || w.count("note_name") != 1 {
			t.Errorf("after 31 days there are %d notes, %d versions, %d links and %d names, %v", w.count("note_note"), w.count("note_version"), w.count("note_link"), w.count("note_name"), err)
		}
		_, err = w.Restore(w.ctx, kim, n.ID)
		w.kind(err, errs.NotFound)
	})
}

func TestThin(t *testing.T) {
	now := time.Date(2027, 3, 1, 9, 0, 0, 0, time.UTC)
	var list []version
	n := 100_000
	for at := now; at.After(now.AddDate(-2, 0, 0)); at = at.Add(-7 * time.Minute) {
		list = append(list, version{N: n, At: at})
		n--
	}
	drop := surplus(now, list)
	gone := map[id.ID]bool{}
	for _, n := range drop {
		gone[n] = true
	}
	var left []version
	for _, o := range list {
		if !gone[id.ID(o.N)] {
			left = append(left, o)
		}
	}
	if len(left) < 600 || len(left) > 750 {
		t.Errorf("%d of %d versions are left", len(left), len(list))
	}
	for i, o := range left[1:] {
		gap, age := left[i].At.Sub(o.At), now.Sub(o.At)
		if age <= time.Hour && gap > 7*time.Minute || age <= 24*time.Hour && gap > 20*time.Minute || age <= 7*24*time.Hour && gap > 2*time.Hour || age <= 365*24*time.Hour && gap > 48*time.Hour || gap > 60*24*time.Hour {
			t.Errorf("there is nothing for %v before %v", gap, left[i].At)
		}
	}
	if again := surplus(now, left); len(again) != 0 {
		t.Errorf("the second time deletes %d more", len(again))
	}

	each(t, func(w *world) {
		n := w.create("Rank", "0")
		for i := range 2 * thinEvery {
			w.now = w.now.Add(time.Minute)
			n = w.save(n, n.Version, fmt.Sprint(i+1))
		}
		w.now = w.now.Add(3 * time.Hour)
		for i := range thinEvery {
			n = w.save(n, n.Version, fmt.Sprint(i+100))
		}
		versions, err := w.Versions(w.ctx, kim, n.ID)
		if err != nil || len(versions) < thinEvery || len(versions) > thinEvery+8 {
			t.Errorf("%d versions are left of %d, %v", len(versions), n.Version-1, err)
		}
	})
}

// export returns the files with the notes of kim.
func (w *world) export() map[string]string {
	w.t.Helper()
	files := map[string]string{}
	for _, f := range w.zip().File {
		r, err := f.Open()
		if err != nil {
			w.t.Fatal(err)
		}
		text, _ := io.ReadAll(r)
		files[f.Name] = string(text)
	}
	return files
}

func (w *world) zip() *zip.Reader {
	w.t.Helper()
	var b bytes.Buffer
	a := archive.New(&b)
	if err := w.Export(w.ctx, kim.User, a.Folder("note")); err != nil {
		w.t.Fatal(err)
	}
	if err := a.Close("test"); err != nil {
		w.t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if err != nil {
		w.t.Fatal(err)
	}
	return z
}

func TestKeep(t *testing.T) {
	each(t, func(w *world) {
		n := w.create("Hạng của ma trận", "Xem [[kernel]]. #đại-số")
		w.save(n, 1, "Xem [[image]]. #đại-số")
		gone := w.create("Old", "")
		if err := w.Delete(w.ctx, kim, gone.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Create(w.ctx, lan, Draft{Title: "Mine"}); err != nil {
			t.Fatal(err)
		}
		files := w.export()
		want := "---\ntitle: \"Hạng của ma trận\"\nlearn3: \"" + n.ID.String() + "\"\ncreated: 2027-03-01T09:00:01Z\nsaved: 2027-03-01T09:00:02Z\ntags: [\"đại-số\"]\n---\n\nXem [[image]]. #đại-số\n"
		if got := files["note/hạng-của-ma-trận.md"]; got != want {
			t.Errorf("the file is %q, want %q", got, want)
		}
		if len(files) != 4 || files["note/bin/old.md"] == "" || !strings.Contains(files["note/versions.json"], "[[kernel]]") {
			t.Errorf("the files are %q", files)
		}

		if err := w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Erase(tx, kim.User) }); err != nil {
			t.Fatal(err)
		}
		if w.count("note_note") != 1 || w.count("note_name") != 1 || w.count("note_version") != 0 || w.count("note_link") != 0 {
			t.Error("Erase leaves something, or takes too much")
		}
	})
}
