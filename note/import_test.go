package note

import (
	"archive/zip"
	"bytes"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// send imports files, each with its name before its text.
func (w *world) send(files ...string) Imported {
	w.t.Helper()
	var u Upload
	for i := 0; i < len(files); i += 2 {
		if err := u.Add(files[i], strings.NewReader(files[i+1]), int64(len(files[i+1]))); err != nil {
			w.t.Fatal(err)
		}
	}
	return w.bring(&u)
}

func (w *world) bring(u *Upload) Imported {
	w.t.Helper()
	w.now = w.now.Add(time.Second)
	out, err := w.Import(w.ctx, kim, u)
	if err != nil {
		w.t.Fatal(err)
	}
	return out
}

func (w *world) named(name string) Note {
	w.t.Helper()
	n, err := w.Named(w.ctx, kim, name)
	if err != nil {
		w.t.Fatalf("%s: %v", name, err)
	}
	return n
}

var ids = regexp.MustCompile(`"[0-9a-z]{13}"`)

// plain gives each id its number in the order of the list, so the files of two sites are equal when only the ids are not.
func plain(files map[string]string, order []id.ID) string {
	var out []string
	for name, text := range files {
		if name != "index.html" {
			out = append(out, name+"\n"+ids.ReplaceAllStringFunc(text, func(s string) string {
				for i, x := range order {
					if s == `"`+x.String()+`"` {
						return fmt.Sprint("number ", i)
					}
				}
				return s
			}))
		}
	}
	slices.Sort(out)
	return strings.Join(out, "\n")
}

func (w *world) order() (out []id.ID) {
	w.t.Helper()
	if err := w.d.Read(w.ctx, func(tx *db.Tx) (err error) {
		out, err = tx.All[id.ID]("SELECT id FROM note_note WHERE author = ? ORDER BY id", kim.User)
		return err
	}); err != nil {
		w.t.Fatal(err)
	}
	return out
}

// TestThereAndBack takes everything of a person out, and puts it into an empty site.
func TestThereAndBack(t *testing.T) {
	each(t, func(w *world) {
		rank := w.create("Rank", "Look at [[kernel]] and [[old-name]].\n\n")
		rank = w.save(rank, 1, "\nLook at [[image]]. #exam")
		w.save(rank, 2, "Look at [[image]] and [[old name]]. #exam")
		w.create("Rank", "another one with this title")
		w.create("Empty", "")
		w.create("Empty", "")
		if _, err := w.Day(w.ctx, kim, "2027-03-01"); err != nil {
			t.Fatal(err)
		}
		renamed := w.create("Old name", "text")
		title, yes := "New name: \"it\"", true
		if _, err := w.Save(w.ctx, kim, renamed.ID, Save{Version: 1, Title: &title, Pinned: &yes}); err != nil {
			t.Fatal(err)
		}
		at := Place{Ref: ref.Ref{Kind: ref.Concept, Key: "math/kernel"}, Quote: `the  $\ker f$ for \$5`, Before: "of ", After: " is", Lang: "en"}
		for _, text := range []string{"", "why?"} {
			if _, err := w.Create(w.ctx, kim, Draft{Text: text, Place: &at}); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := w.Create(w.ctx, kim, Draft{Title: "My kernel", Place: &at}); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Understand(w.ctx, kim, at.Ref, "It goes to zero."); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err := w.Delete(w.ctx, kim, w.create("Gone", "with a text").ID); err != nil {
				t.Fatal(err)
			}
		}
		w.send("wide.md", "---\ncssclasses: wide\ncreated: 2019-05-01\n---\nfrom another program")

		zipped, before := w.zip(), plain(w.export(), w.order())
		var u Upload
		if err := u.unpack(zipped); err != nil {
			t.Fatal(err)
		}
		if out := w.bring(&u); out.Added != 0 || out.There != 13 || out.Other != 0 {
			t.Errorf("an import into the same notes says %+v", out)
		}
		if got := plain(w.export(), w.order()); got != before {
			t.Errorf("an import into the same notes changed them:\n%s\nbefore:\n%s", got, before)
		}
		if err := w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Erase(tx, kim.User) }); err != nil {
			t.Fatal(err)
		}
		if out := w.bring(&u); out.Added != 13 || out.There != 0 || len(out.Skipped) != 0 {
			t.Errorf("an import into an empty site says %+v", out)
		}
		if got := plain(w.export(), w.order()); got != before {
			t.Errorf("the notes come back as\n%s\nwant\n%s", got, before)
		}
		if n := w.named("old-name"); n.Title != title || !n.Pinned || n.Version != 2 {
			t.Errorf("the old name leads to %+v", n)
		}
		back, err := w.Back(w.ctx, kim, w.named("old-name").ID, 0)
		if err != nil || titles(back.Notes) != "Rank" {
			t.Errorf("the links back are %q, %v", titles(back.Notes), err)
		}
	})
}

func TestImportFolder(t *testing.T) {
	each(t, func(w *world) {
		w.create("Rank", "mine")
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		for _, f := range [][2]string{
			{"Vault/Rank.md", "theirs"},
			{"Vault/algebra/Kernel of a map.md", "---\naliases: [Null space]\ntags:\n  - algebra\ncreated: 2020-02-02\nupdated: 2027-02-01T10:00:00Z\npublish: false\n---\n# Kernel\nSee [[Rank]]."},
			{"Vault/algebra/2027-02-03.md", "a day"},
			{"Vault/🎉.md", "# Party\n\ntext"},
			{"Vault/🎉/🎉.md", ""},
			{"Vault/long.md", strings.Repeat("a", MaxText+1)},
			{"Vault/versions.json", "{}"},
			{"Vault/picture.png", "x"},
			{"Vault/.obsidian/hidden.md", "x"},
			{"__MACOSX/Vault/._Rank.md", "x"},
			{"../../etc/up.md", "only a name"},
		} {
			out, err := z.Create(f[0])
			if err != nil {
				t.Fatal(err)
			}
			if _, err := out.Write([]byte(f[1])); err != nil {
				t.Fatal(err)
			}
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		out := w.send("vault.zip", b.String())
		if out.Added != 5 || out.There != 0 || out.Other != 2 || len(out.Skipped) != 2 || out.Skipped[0].Path != "Vault/🎉/🎉.md" || out.Skipped[1].Path != "Vault/long.md" {
			t.Errorf("the import says %+v", out)
		}
		if n := w.named("rank"); n.Text != "mine" {
			t.Errorf("the import changed a note: %+v", n)
		}
		if n := w.named("rank-2"); n.Text != "theirs" || n.Title != "Rank" {
			t.Errorf("the other note is %+v", n)
		}
		n := w.named("null space")
		if n.Title != "Kernel of a map" || n.Text != "# Kernel\nSee [[Rank]].\n\n#algebra" || n.Front != "updated: 2027-02-01T10:00:00Z\npublish: false\n" || n.At.Year() != 2020 || n.Saved.Month() != time.February {
			t.Errorf("the note is %+v", n)
		}
		if n := w.named("2027-02-03"); n.Kind != Log {
			t.Errorf("the page of a day is %+v", n)
		}
		if w.named("party").Title != "Party" || w.named("up").Text != "only a name" {
			t.Error("a note is wrong")
		}
		if out := w.send("vault.zip", b.String()); out.Added != 0 || out.There != 5 {
			t.Errorf("the second import says %+v", out)
		}
		l, err := w.Notes(w.ctx, kim, 0)
		if err != nil || !strings.HasSuffix(titles(l.Notes), "Kernel of a map") {
			t.Errorf("the list is %q, %v. The note that was saved in February is the last one", titles(l.Notes), err)
		}
	})
}

// TestImportOld has more notes from before the first id than one page shows.
func TestImportOld(t *testing.T) {
	each(t, func(w *world) {
		var files []string
		for i := range PageSize + 10 {
			files = append(files, fmt.Sprintf("n%d.md", i), "---\ncreated: 2020-01-01\n---\n"+fmt.Sprint(i))
		}
		files = append(files, "later.md", "---\nsaved: 2099-01-01\n---\n")
		if out := w.send(files...); out.Added != PageSize+11 {
			t.Errorf("the import says %+v", out)
		}
		a, err := w.Notes(w.ctx, kim, 0)
		if err != nil {
			t.Fatal(err)
		}
		b, err := w.Notes(w.ctx, kim, a.Next)
		if err != nil || len(a.Notes) != PageSize || len(b.Notes) != 11 || a.Notes[0].Title != "later" || a.Notes[0].Saved.After(w.now) {
			t.Errorf("the pages have %d and %d notes, %v", len(a.Notes), len(b.Notes), err)
		}
	})
}

func TestImportProblems(t *testing.T) {
	each(t, func(w *world) {
		var u Upload
		w.kind(u.Add("a.zip", strings.NewReader("PK\x03\x04 and no more"), 16), errs.Invalid)
		_, err := w.Import(w.ctx, access.Viewer{}, &u)
		w.kind(err, errs.SignIn)
		_, err = w.Import(w.ctx, kim, &u)
		w.kind(err, errs.Invalid)
		for i := range MaxFiles {
			if err := u.Add(fmt.Sprint(i, ".md"), strings.NewReader("a"), 1); err != nil {
				t.Fatal(err)
			}
		}
		w.kind(u.Add("one.md", strings.NewReader("a"), 1), errs.TooLarge)
		u = Upload{size: maxUnpacked}
		w.kind(u.Add("one.md", strings.NewReader("a"), 1), errs.TooLarge)

		out := w.send(
			"a.md", "---\nabout: concept:math/kernel\nquote: \""+strings.Repeat("a", MaxQuote+1)+"\"\n---\n",
			"b.md", "---\nx: "+strings.Repeat("a", maxFront)+"\n---\n",
			"c.md", "---\nabout: concept:math/gone\nmargin: true\n---\n")
		if out.Added != 1 || len(out.Skipped) != 2 || w.named("margin-c").Place == nil {
			t.Errorf("the import says %+v", out)
		}
	})
}
