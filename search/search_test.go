package search

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

const (
	kim id.ID = 1 + iota
	lan
	minh
)

type world struct {
	*Service
	t       *testing.T
	d       *db.DB
	bus     *event.Bus
	texts   map[ref.Ref]access.Text
	hidden  map[id.ID][]id.ID
	secret  map[ref.Ref]bool // things without a card
	edition string
	books   []access.Text
	calls   int
	stop    int  // the call of the books that fails
	any     bool // each thing has a card
}

func (w *world) People(_ context.Context, ids []id.ID) (map[id.ID]access.Person, error) {
	out := map[id.ID]access.Person{}
	for _, i := range ids {
		out[i] = access.Person{ID: i, Name: fmt.Sprintf("person %d", i)}
	}
	return out, nil
}
func (w *world) Handles(context.Context, []string) (map[string]id.ID, error) { return nil, nil }
func (w *world) Hidden(_ context.Context, p id.ID) ([]id.ID, error)          { return w.hidden[p], nil }
func (w *world) Blocks(context.Context, id.ID, id.ID) (bool, error)          { return false, nil }

func (w *world) source(kind ref.Kind) Source {
	return func(_ context.Context, from, to id.ID, limit int) (out []access.Text, err error) {
		for _, x := range w.texts {
			if i, _ := x.Ref.ID(); x.Ref.Kind == kind && from <= i && i <= to {
				out = append(out, x)
			}
		}
		slices.SortFunc(out, func(a, b access.Text) int { return int(a.At - b.At) })
		return out[:min(len(out), limit)], nil
	}
}

func (w *world) cards(ctx context.Context, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
	out := map[ref.Ref]ref.Card{}
	v := access.From(ctx)
	for _, r := range refs {
		if w.any {
			out[r] = ref.Card{Ref: r, Title: r.Key, URL: "/" + r.Key}
			continue
		}
		x, ok := w.texts[r]
		if !w.secret[r] && (!ok && r.Kind != ref.Post && r.Kind != ref.Note || ok && v.CanRead(x.Author, x.Audience)) {
			out[r] = ref.Card{Ref: r, Title: r.Key, URL: "/" + r.Key, Author: x.Author}
		}
	}
	return out, nil
}

func each(t *testing.T, fn func(w *world)) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		w := &world{t: t, d: d, bus: event.NewBus(d, slog.New(slog.DiscardHandler)), texts: map[ref.Ref]access.Text{}, hidden: map[id.ID][]id.ID{}, secret: map[ref.Ref]bool{}}
		s, err := New(d, Options{
			Sources: map[ref.Kind]Source{ref.Post: w.source(ref.Post), ref.Note: w.source(ref.Note)},
			Books: &Books{
				Editions: func(context.Context) (map[string]string, error) {
					if w.edition == "" {
						return nil, nil
					}
					return map[string]string{"math": w.edition}, nil
				},
				Texts: func(_ context.Context, _, _ string, from int) ([]access.Text, int, error) {
					if w.calls++; w.calls == w.stop {
						return nil, 0, errs.New(errs.Internal, "stop")
					}
					end := min(from+2, len(w.books))
					next := end
					if end == len(w.books) {
						next = 0
					}
					return w.books[from:end], next, nil
				},
			},
			Cards: w.cards, People: w,
			Names: func(_ context.Context, words string) (out []ref.Card, err error) {
				if words == "rank" {
					out = append(out, ref.Card{Title: "rank", URL: "/concept"})
				}
				return out, nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		s.Subscribe(w.bus)
		w.Service = s
		fn(w)
	}, event.Migrations, db.Set{Feature: "search", FS: files})
}

func (w *world) ok(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

// says makes or changes a text, and tells the search about it when the event has a name.
func (w *world) says(kind ref.Kind, n, author id.ID, aud access.Audience, text, what string) ref.Ref {
	w.t.Helper()
	r := ref.Of(kind, n)
	if what == "deleted" {
		delete(w.texts, r)
	} else {
		w.texts[r] = access.Text{Ref: r, Author: author, Audience: aud, Body: text, At: n}
	}
	if what != "" {
		w.ok(w.d.Write(w.t.Context(), func(tx *db.Tx) error {
			return event.Append(tx, event.Event{Kind: string(kind) + "." + what, Object: r}, nil)
		}))
		w.drain()
	}
	return r
}

func (w *world) drain() {
	w.t.Helper()
	w.ok(w.bus.Drain(w.t.Context()))
}

// finds compares the results with a line as "books: math/a math/b; others: 12".
func (w *world) finds(v access.Viewer, words, want string) Found {
	w.t.Helper()
	f, err := w.Search(w.t.Context(), v, Query{Words: words})
	w.ok(err)
	var parts []string
	for _, p := range f.Parts {
		var keys []string
		for _, h := range p.Hits {
			key := h.Title
			if i, ok := h.Ref.ID(); ok {
				key = fmt.Sprintf("%d", i)
			}
			keys = append(keys, key)
		}
		parts = append(parts, string(p.Group)+": "+strings.Join(keys, " "))
	}
	if got := strings.Join(parts, "; "); got != want {
		w.t.Errorf("%q: %q, want %q", words, got, want)
	}
	return f
}

func book(label, lang, title, body string) access.Text {
	return access.Text{Ref: ref.Ref{Kind: ref.Statement, Key: "math/" + label}, Audience: access.Everybody, Lang: lang, Title: title, Body: body}
}

func (w *world) counts(want int) {
	w.t.Helper()
	w.ok(w.d.Read(w.t.Context(), func(tx *db.Tx) error {
		n, err := tx.One[int]("SELECT COUNT(*) FROM search_doc")
		if n != want {
			w.t.Errorf("%d rows, want %d", n, want)
		}
		return err
	}))
}

func TestPeople(t *testing.T) {
	each(t, func(w *world) {
		all, me, space := access.Everybody, access.Audience{}, access.In(77)
		k, l, nobody := access.Viewer{User: kim}, access.Viewer{User: lan, Spaces: []id.ID{77}}, access.Viewer{}

		w.says(ref.Post, 101, kim, all, "The rank of a matrix", "created")
		w.says(ref.Post, 102, lan, all, "My question about rank", "created")
		w.says(ref.Note, 103, kim, me, "Private rank", "created")
		w.says(ref.Post, 104, kim, space, "The rank for friends", "created")
		w.finds(nobody, "ranks", "others: 102 101")
		w.finds(k, "ranks", "yours: 103 104 101; others: 102")
		w.finds(l, "ranks", "yours: 102; others: 104 101")
		w.finds(access.Viewer{User: minh, Spaces: []id.ID{78}}, "ranks", "others: 102 101")
		many := access.Viewer{User: minh, Spaces: []id.ID{77}}
		for i := range id.ID(maxSpaces) {
			many.Spaces = append(many.Spaces, 1000+i)
		}
		w.finds(many, "friends", "others: 104")

		// A change, a new audience and a delete.
		w.says(ref.Post, 101, kim, all, "The kernel of a matrix", "edited")
		w.finds(nobody, "ranks", "others: 102")
		w.finds(nobody, "kernel", "others: 101")
		w.says(ref.Post, 101, kim, me, "The kernel of a matrix", "edited")
		w.finds(nobody, "kernel", "")
		w.finds(k, "kernel", "yours: 101")
		w.says(ref.Post, 101, 0, me, "", "deleted")
		w.finds(k, "kernel", "")
		w.counts(3)

		// The people whom lan does not see, and a thing without a card.
		w.hidden[lan] = []id.ID{kim}
		w.finds(l, "rank", "names: rank; yours: 102")
		w.secret[ref.Of(ref.Post, 102)] = true
		w.finds(l, "ranks", "")

		// A text without words has no row.
		w.says(ref.Post, 105, kim, all, "", "created")
		w.counts(3)

		w.ok(w.d.Write(t.Context(), func(tx *db.Tx) error { return w.Erase(tx, kim) }))
		w.counts(1)
		w.finds(k, "friends", "")
	})
}

func TestWordsOfQuestion(t *testing.T) {
	each(t, func(w *world) {
		all, v := access.Everybody, access.Viewer{}
		w.says(ref.Post, 101, kim, all, "Hạng của một ma trận", "created")
		w.says(ref.Post, 102, kim, all, "Hàng của một ma trận", "created")
		w.says(ref.Post, 103, kim, all, `Look at $\ker T$ in the space`, "created")
		w.says(ref.Post, 104, kim, all, "A vector space with a kernel", "created")
		w.says(ref.Post, 105, kim, all, "The space has a vector", "created")
		w.finds(v, "hạng", "others: 101 102")
		w.finds(v, "hang", "others: 102 101")
		w.finds(v, "hàng ma trận", "others: 102 101")
		w.finds(v, `\ker`, "others: 103")
		w.finds(v, "ker", "others: 103")
		w.finds(v, "vector spaces", "others: 104 105")
		w.finds(v, `"vector spaces"`, "others: 104")
		w.finds(v, "", "")
		w.finds(v, "...", "")
		for _, x := range []string{`"`, `'`, `a' OR 'b`, `NEAR(a b)`, `words:rank`, `rank*`, `-rank`, `\`, `§§p`, `$`, `a & b | !c`, "\x00", "\xff"} {
			if _, err := w.Search(t.Context(), v, Query{Words: x}); err != nil {
				t.Errorf("%q: %v", x, err)
			}
		}

		f := w.finds(v, "vector space kernel banana", "others: 104")
		if f.Match != Most {
			t.Errorf("match %q", f.Match)
		}
		f = w.finds(v, "kernel banana", "others: 104")
		if f.Match != Some {
			t.Errorf("match %q", f.Match)
		}
		h := f.Parts[0].Hits[0]
		if h.HTML != "A vector space with a <mark>kernel</mark>" || h.Author == nil || h.Author.ID != kim || h.At.IsZero() {
			t.Errorf("%+v", h)
		}
		if f = w.finds(v, "banana", ""); f.Match != All {
			t.Errorf("match %q", f.Match)
		}
	})
}

func TestPages(t *testing.T) {
	each(t, func(w *world) {
		for i := range id.ID(30) {
			w.says(ref.Post, 100+i, kim, access.Everybody, "rank", "")
		}
		w.ok(w.Fill(t.Context()))
		w.drain()
		f := w.finds(access.Viewer{}, "ranks", "others: 129 128 127 126 125")
		if !f.Parts[0].More {
			t.Error("no more")
		}
		for page, want := range []int{20, 10, 0} {
			f, err := w.Search(t.Context(), access.Viewer{}, Query{Words: "ranks", In: Others, Page: page + 1})
			w.ok(err)
			n := 0
			if len(f.Parts) > 0 {
				n = len(f.Parts[0].Hits)
				if f.Parts[0].More != (page == 0) {
					t.Errorf("page %d: more %v", page, f.Parts[0].More)
				}
			}
			if n != want {
				t.Errorf("page %d: %d results", page, n)
			}
		}
		for _, q := range []Query{{Words: "a", In: "x"}, {Words: "a", In: Names}, {Words: "a", In: Others, Page: 11}} {
			if _, err := w.Search(t.Context(), access.Viewer{}, q); errs.KindOf(err) != errs.Invalid {
				t.Errorf("%+v: %v", q, err)
			}
		}
	})
}

// The texts from before the search come in steps, and a change during the filling wins.
func TestFill(t *testing.T) {
	each(t, func(w *world) {
		for i := range id.ID(step + 50) {
			w.says(ref.Post, 100+i, kim, access.Everybody, "old", "")
		}
		w.ok(w.Fill(t.Context()))
		w.says(ref.Post, 100, kim, access.Everybody, "new", "edited")
		w.counts(step + 50)
		w.finds(access.Viewer{}, "new", "others: 100")
		w.ok(w.Fill(t.Context()))
		w.drain()
		w.counts(step + 50)
		w.ok(w.Reset(t.Context()))
		w.counts(0)
		w.finds(access.Viewer{}, "old", "")
		w.ok(w.Fill(t.Context()))
		w.drain()
		w.counts(step + 50)
	})
}

func TestBooks(t *testing.T) {
	each(t, func(w *world) {
		w.books = []access.Text{
			book("thm:a", "en", "Rank and nullity", "The rank is a number."),
			book("thm:a", "vi", "Hạng và số khuyết", "Số $\\rank T$ là hạng."),
			book("thm:b", "en", "", "A map with rank one."),
			book("thm:c", "en", "", "A map with rank one."),
			book("thm:d", "en", "Lines", "Two lines meet."),
		}
		v := access.Viewer{Lang: "en"}
		w.ok(w.Fill(t.Context()))
		w.finds(v, "lines", "")
		w.edition = "1"
		w.stop = 2
		if err := w.Fill(t.Context()); err == nil {
			t.Error("no error")
		}
		if f := w.finds(v, "lines", ""); !f.Filling { // the edition is not complete
			t.Error("the answer does not say that the books are not there yet")
		}
		w.ok(w.Fill(t.Context()))
		if w.calls != 4 {
			t.Errorf("%d calls: the work did not go on from its place", w.calls)
		}
		w.counts(5)
		f := w.finds(v, "ranks", "books: math/thm:a math/thm:b math/thm:c")
		if h := f.Parts[0].Hits[0]; h.Lang != "en" || h.HTML != "The <mark>rank</mark> is a number." || !h.At.IsZero() || h.Author != nil {
			t.Errorf("%+v", h)
		}
		f = w.finds(access.Viewer{User: kim, Lang: "vi"}, "rank", "names: rank; books: math/thm:a math/thm:b math/thm:c")
		if h := f.Parts[1].Hits[0]; h.Lang != "vi" {
			t.Errorf("%+v", h)
		}
		w.finds(v, "hạng", "books: math/thm:a")

		// A new edition takes the place of the old one at its end.
		w.edition, w.books = "2", []access.Text{book("thm:d", "en", "Lines", "Three lines meet."), book("thm:e", "en", "", "A plane."), book("thm:f", "en", "", "A point.")}
		w.stop = w.calls + 2
		if err := w.Fill(t.Context()); err == nil {
			t.Error("no error")
		}
		if f := w.finds(v, "two lines", "books: math/thm:d"); f.Filling {
			t.Error("the old edition is there, and the answer says that the books are not")
		}
		w.finds(v, "plane", "")
		w.ok(w.Fill(t.Context()))
		w.counts(3)
		w.finds(v, "three lines", "books: math/thm:d")
		w.finds(v, "ranks", "")

		// Without the books, nothing is left.
		w.edition = ""
		w.ok(w.Fill(t.Context()))
		w.counts(0)
	})
}

// The words of a deleted text are not in the index of SQLite.
func TestDeletedWords(t *testing.T) {
	d := dbtest.SQLite(t)
	if _, err := d.Migrate(t.Context(), event.Migrations, db.Set{Feature: "search", FS: files}); err != nil {
		t.Fatal(err)
	}
	err := d.Write(t.Context(), func(tx *db.Tx) error {
		x := access.Text{Ref: ref.Of(ref.Post, 5), Author: kim, Audience: access.Everybody, Body: "rank"}
		if err := put(tx, x, 5, scopes(x)); err != nil {
			return err
		}
		if err := remove(tx, x.Ref); err != nil {
			return err
		}
		if n, err := tx.One[int](`SELECT COUNT(*) FROM search_word WHERE search_word MATCH '"rank"'`); err != nil || n != 0 {
			t.Errorf("%d, %v", n, err)
		}
		_, err := tx.Exec("INSERT INTO search_word (search_word) VALUES ('integrity-check')")
		return err
	})
	if err != nil {
		t.Error(err)
	}
}
