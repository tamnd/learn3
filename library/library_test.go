package library

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/doc/mathml"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/library/pack"
	"github.com/tamnd/learn3/ref"
)

type world struct {
	*Service
	t   *testing.T
	ctx context.Context
}

func each(t *testing.T, fn func(w *world)) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		math, err := mathml.New(nil)
		if err != nil {
			t.Fatal(err)
		}
		s, err := New(d, Options{Math: math, Now: func() time.Time { return time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC) }})
		if err != nil {
			t.Fatal(err)
		}
		fn(&world{s, t, t.Context()})
	}, db.Set{Feature: "library", FS: files})
}

func (w *world) ok(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

// small returns the small pack with another edition. The changes are pairs of an old text and a new one, for all files and their names.
func (w *world) small(edition string, changes ...string) *pack.Pack {
	w.t.Helper()
	const dir = "pack/testdata/small"
	r := strings.NewReplacer(changes...)
	files := fstest.MapFS{}
	w.ok(fs.WalkDir(os.DirFS(dir), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(dir + "/" + name)
		if !strings.HasPrefix(name, "figures/") {
			name, b = r.Replace(name), []byte(r.Replace(string(b)))
		}
		files[name] = &fstest.MapFile{Data: b}
		return err
	}))
	p, err := pack.Read(files)
	w.ok(err)
	p.Info.Edition = edition
	files["pack.json"].Data = []byte(strings.Replace(string(files["pack.json"].Data), `"edition": "2026.12.27"`, `"edition": "`+edition+`"`, 1))
	return p
}

func (w *world) add(p *pack.Pack) Added {
	w.t.Helper()
	a, err := w.Add(w.ctx, p, AddOptions{})
	if bad, ok := errors.AsType[*BadPack](err); ok {
		w.t.Fatal(bad.Problems)
	}
	w.ok(err)
	return a
}

func (w *world) now() *Edition {
	w.t.Helper()
	e, err := w.Current(w.ctx, "math")
	w.ok(err)
	return e
}

// find returns the title, the second line and the address of a reference.
func (w *world) find(s string) string {
	w.t.Helper()
	r, err := ref.Parse(s)
	w.ok(err)
	found, err := w.Find(w.ctx, []ref.Ref{r}, "en")
	w.ok(err)
	f, ok := found[r]
	if !ok {
		return ""
	}
	out := []string{f.Title, f.Subtitle, f.URL}
	if f.Gone != "" {
		out = append(out, "gone after "+f.Gone)
	}
	return strings.Join(out, " | ")
}

// rows counts the rows of all tables.
func (w *world) rows() map[string]int {
	w.t.Helper()
	out := map[string]int{}
	w.ok(w.db.Read(w.ctx, func(tx *db.Tx) (err error) {
		for _, t := range []string{"library_edition", "library_data", "library_file", "library_item", "library_use"} {
			if out[t], err = tx.One[int]("SELECT COUNT(*) FROM " + t); err != nil {
				return err
			}
		}
		return nil
	}))
	return out
}

func TestAdd(t *testing.T) {
	each(t, func(w *world) {
		if _, err := w.Current(w.ctx, "math"); errs.KindOf(err) != errs.NotFound {
			t.Errorf("a subject without a pack gives %v", err)
		}
		if got := w.find("stmt:math/thm:one-point"); got != "" {
			t.Errorf("a theorem without a pack is %q", got)
		}
		calls, last := 0, 0
		a, err := w.Add(w.ctx, w.small("2026.12.27"), AddOptions{
			Accept:   func(c Change) bool { calls++; return c.From == "" && c.To == "2026.12.27" && c.New > 0 },
			Progress: func(done, all int) { last = all - done },
		})
		w.ok(err)
		if calls != 1 || last != 0 || a.Same != 0 || len(a.Warnings) > 0 || len(a.Gone) > 0 {
			t.Errorf("%d calls, %d files left, %+v", calls, last, a)
		}

		e := w.now()
		if e.Info.Title["en"] == "" || len(e.Shelves) == 0 || e.Volume("L1") == nil || e.Volume("L2") != nil || e.Concept("line").Term["vi"] != "đường thẳng" {
			t.Errorf("the edition is %+v", e.Info)
		}
		if got := e.Graph.Way(func(string) bool { return false }, "determinant"); !slices.Equal(got, []string{"line", "determinant"}) {
			t.Errorf("the way to the determinant is %q", got)
		}
		p, ok := e.Section("sec:two-lines")
		if !ok || p.Section.Path != "L1/01-lines/02-two-lines" || p.Chapter.Number != "1" || p.Volume.Code != "L1" {
			t.Errorf("the section is %+v", p)
		}
		prev, next := e.Around(p)
		if prev.Section.Number != "1.1" || next.Section.Kind != "exercises" {
			t.Errorf("around it are %+v and %+v", prev.Section, next.Section)
		}
		first, _ := e.Section("L1/front/preface")
		if prev, _ := e.Around(first); prev.Section != nil {
			t.Errorf("before the first section is %+v", prev.Section)
		}

		for _, c := range []struct{ path, lang, in, want string }{
			{"L1/01-lines/01-equations", "en", "en", "Take a sheet of squared paper"},
			{"L1/01-lines/01-equations", "vi", "vi", "đường thẳng"},
			{"L1/01-lines/02-two-lines", "vi", "en", "exactly one common point"},
		} {
			text, in, err := w.Section(w.ctx, e, c.path, c.lang)
			if err != nil || in != c.in || !strings.Contains(text, c.want) {
				t.Errorf("%s in %s is in %q, %v:\n%s", c.path, c.lang, in, err, text)
			}
		}
		if _, _, err := w.Section(w.ctx, e, "L1/01-lines/09-no", "en"); errs.KindOf(err) != errs.NotFound {
			t.Errorf("a section that is not there gives %v", err)
		}
		if text, in, err := w.Answer(w.ctx, e, "exr:meet", pack.Hint, "vi"); err != nil || in != "en" || !strings.Contains(text, "Solve the second equation") {
			t.Errorf("the hint is %q in %q, %v", text, in, err)
		}
		if _, in, err := w.Answer(w.ctx, e, "exr:meet", pack.Solution, "vi"); err != nil || in != "vi" {
			t.Errorf("the solution is in %q, %v", in, err)
		}
		if b, kind, err := w.Figure(w.ctx, "5fcdd66e53837497.svg"); err != nil || kind != "image/svg+xml" || !strings.Contains(string(b), "<svg") {
			t.Errorf("the figure is %q %.40s, %v", kind, b, err)
		}
		for _, name := range []string{"0000000000000000.svg", "pack.json", "../5fcdd66e53837497.svg"} {
			if _, _, err := w.Figure(w.ctx, name); errs.KindOf(err) != errs.NotFound {
				t.Errorf("the figure %s gives %v", name, err)
			}
		}

		i, err := w.Item(w.ctx, e, "thm:one-point")
		if err != nil || i.Number != "1.2" || len(i.Formal) != 1 || i.Formal[0].Name != "Small.one_point" {
			t.Errorf("the theorem is %+v, %v", i, err)
		}
		if _, err := w.Item(w.ctx, e, "thm:no"); errs.KindOf(err) != errs.NotFound {
			t.Errorf("a theorem that is not there gives %v", err)
		}
		list, err := w.Items(w.ctx, e, "L1/01-lines/exercises")
		if err != nil || len(list) != 2 || list[0].Label != "exr:meet" || !list[1].Lean {
			t.Errorf("the exercises are %+v, %v", list, err)
		}
		// The first exercise says what it trains, and the second one only names a concept.
		w.ok(w.db.Read(w.ctx, func(tx *db.Tx) error {
			got, err := tx.All[string]("SELECT label || ' ' || name FROM library_use WHERE trains = 1 ORDER BY label")
			if !slices.Equal(got, []string{"exr:meet concept:determinant", "exr:three-lines concept:line"}) {
				t.Errorf("the exercises train %q", got)
			}
			return err
		}))
		editions, err := w.Editions(w.ctx)
		if err != nil || len(editions) != 1 || !editions[0].Current || editions[0].Counts.Items != 7 {
			t.Errorf("the editions are %+v, %v", editions, err)
		}
	})
}

func TestFind(t *testing.T) {
	each(t, func(w *world) {
		w.add(w.small("2026.12.27"))
		for in, want := range map[string]string{
			"volume:math/L1":                         "Lines in the plane | L1 | /math/L1",
			"section:math/sec:two-lines":             "Two lines | 1.2 · Lines in the plane | /math/L1/01-lines/02-two-lines",
			"section:math/L1/01-lines/exercises":     "Exercises | 1 Lines · Lines in the plane | /math/L1/01-lines/exercises",
			"section:math/L1/01-lines/02-meeting":    "Two lines | 1.2 · Lines in the plane | /math/L1/01-lines/02-two-lines",
			"concept:math/determinant":               "determinant | Lines in the plane | /math/concepts/determinant",
			"concept:math/plane":                     "plane |  | /math/concepts/plane",
			"concept:math/đường-thẳng":               "line | Lines in the plane | /math/concepts/line",
			"concept:math/lines":                     "line | Lines in the plane | /math/concepts/line",
			"concept:math/duong-thang":               "",
			"concept:math/straight-line":             "line | Lines in the plane | /math/concepts/line",
			"stmt:math/thm:one-point":                "Two lines meet in one point | Theorem 1.2 · Lines in the plane | /math/L1/01-lines/02-two-lines#thm:one-point",
			"stmt:math/thm:lines-meet":               "Two lines meet in one point | Theorem 1.2 · Lines in the plane | /math/L1/01-lines/02-two-lines#thm:one-point",
			"stmt:math/eq:line":                      "Equation 1.1 | Lines in the plane | /math/L1/01-lines/01-equations#eq:line",
			"exercise:math/exr:three-lines":          "Exercise 1.2 | Lines in the plane | /math/L1/01-lines/exercises#exr:three-lines",
			"stmt:math/thm:no":                       "",
			"stmt:physics/thm:one-point":             "",
			"section:math/sec:" + "no":               "",
			"concept:determinant":                    "",
			"tag:lines":                              "",
			"volume:math/L1/01-lines/02-two-lines":   "",
			"concept:math/L1/01-lines/02-two-lines":  "",
			"section:math/thm:one-point":             "Two lines meet in one point | Theorem 1.2 · Lines in the plane | /math/L1/01-lines/02-two-lines#thm:one-point",
			"stmt:math/L1/01-lines/02-two-lines":     "",
			"exercise:math/exr:meet":                 "Find the point | Exercise 1.1 · Lines in the plane | /math/L1/01-lines/exercises#exr:meet",
			"stmt:math/" + strings.Repeat("a", 100):  "",
			"concept:math/" + strings.Repeat("a", 9): "",
		} {
			if got := w.find(in); got != want {
				t.Errorf("%s is\n%q, and not\n%q", in, got, want)
			}
		}
		// The card of an old name has the current name.
		old := ref.Ref{Kind: ref.Statement, Key: "math/thm:lines-meet"}
		cards, err := w.Resolve(w.ctx, access.Viewer{Lang: "vi"}, []ref.Ref{old, {Kind: ref.Concept, Key: "math/line"}})
		w.ok(err)
		if got := cards[old]; got.Ref.String() != "stmt:math/thm:one-point" || got.Subtitle != "Định lý 1.2 · Đường thẳng trong mặt phẳng" {
			t.Errorf("the card is %+v", got)
		}
		if len(cards) != 2 {
			t.Errorf("the cards are %+v", cards)
		}
	})
}

func TestStarts(t *testing.T) {
	each(t, func(w *world) {
		w.add(w.small("2026.12.27"))
		all := map[string]string{
			"stmt:math/thm:one-point":             "The lines ax+by=c",
			"stmt:math/thm:lines-meet":            "The lines ax+by=c",
			"stmt:math/eq:line":                   "ax+by=c.",
			"exercise:math/exr:three-lines":       "Three lines are given. When do they have one common point? Write the condition with Theorem 1.2.",
			"concept:math/line":                   "Let a,b,c",
			"concept:math/plane":                  "",
			"concept:math/determinant":            "",
			"stmt:math/fig:two-lines":             "",
			"stmt:math/thm:no":                    "",
			"volume:math/L1":                      "",
			"section:math/sec:two-lines":          "",
			"section:math/L1/01-lines/exercises":  "",
			"section:math/L1/01-lines/02-meeting": "",
		}
		var refs []ref.Ref
		for in := range all {
			r, err := ref.Parse(in)
			w.ok(err)
			refs = append(refs, r)
		}
		for range 2 { // the second time they come from the memory
			got, err := w.Starts(w.ctx, refs, "en")
			w.ok(err)
			for _, r := range refs {
				want := all[r.String()]
				if text := plain(got[r]); (want == "") != (text == "") || !strings.HasPrefix(text, want) {
					t.Errorf("%s starts with %q, and not with %q", r, text, want)
				}
				if strings.Contains(got[r], "<a ") || strings.Contains(got[r], " id=") || strings.Contains(got[r], "lang=") {
					t.Errorf("%s has a link, a place or a language: %s", r, got[r])
				}
			}
		}
		// A text with no translation says its language.
		theorem, line := ref.Ref{Kind: ref.Statement, Key: "math/thm:one-point"}, ref.Ref{Kind: ref.Concept, Key: "math/line"}
		got, err := w.Starts(w.ctx, []ref.Ref{theorem, line}, "vi")
		w.ok(err)
		if !strings.HasPrefix(got[theorem], `<span lang="en">The lines`) || got[line] == "" || strings.Contains(got[line], "lang=") {
			t.Errorf("the starts are %v", got)
		}
		// The next edition has another text.
		w.add(w.small("2027.1.5", "The lines <l3-math>", "Both lines <l3-math>"))
		got, err = w.Starts(w.ctx, []ref.Ref{theorem}, "en")
		w.ok(err)
		if !strings.HasPrefix(got[theorem], "Both lines") {
			t.Errorf("the new start is %q", got[theorem])
		}
	})
}

// next is an edition with other names. The theorem and a section have a new name in redirects.json, and the concept plane is gone.
func (w *world) next(edition string) *pack.Pack {
	return w.small(edition,
		`"labels": {"thm:lines-meet": "thm:one-point"}`, `"labels": {"thm:one-point": "thm:meet"}`,
		`"L1/01-lines/02-meeting": "L1/01-lines/02-two-lines"`, `"L1/01-lines/02-two-lines": "L1/01-lines/02-pairs"`,
		`,
  {"id": "plane", "term": {"en": "plane", "vi": "mặt phẳng"}, "home": "", "needs": ["line"]}`, "",
		`"concepts": 3`, `"concepts": 2`,
		"thm:one-point", "thm:meet", "02-two-lines", "02-pairs", "Take a sheet", "Take one sheet")
}

func TestNextEdition(t *testing.T) {
	each(t, func(w *world) {
		w.add(w.small("2026.12.27"))
		before := w.rows()
		old := w.now()

		a := w.add(w.next("2027.1.5"))
		if a.From != "2026.12.27" || a.To != "2027.1.5" || a.New != 2 {
			t.Errorf("the change is %+v", a.Change)
		}
		if want := []NewName{
			{OldName{LabelName, "thm:one-point", "Two lines meet in one point"}, "thm:meet"},
			{OldName{SectionName, "L1/01-lines/02-two-lines", "Two lines"}, "L1/01-lines/02-pairs"},
		}; !slices.Equal(a.Moved, want) {
			t.Errorf("moved are %+v", a.Moved)
		}
		if want := []OldName{{ConceptName, "plane", "plane"}}; !slices.Equal(a.Gone, want) {
			t.Errorf("gone are %+v", a.Gone)
		}
		if a.Same < 5 || a.Same >= a.Files {
			t.Errorf("%d of %d files are the same", a.Same, a.Files)
		}
		for in, want := range map[string]string{
			"stmt:math/thm:meet":                   "/math/L1/01-lines/02-pairs#thm:meet",
			"stmt:math/thm:one-point":              "/math/L1/01-lines/02-pairs#thm:meet",
			"stmt:math/thm:lines-meet":             "/math/L1/01-lines/02-pairs#thm:meet", // from the pack before
			"section:math/L1/01-lines/02-meeting":  "/math/L1/01-lines/02-pairs",
			"section:math/sec:two-lines":           "/math/L1/01-lines/02-pairs",
			"concept:math/plane":                   "plane |  | /ref/concept:math/plane | gone after 2026.12.27",
			"concept:math/determinant":             "/math/concepts/determinant",
			"section:math/L1/01-lines/02-two-line": "",
		} {
			if got := w.find(in); !strings.HasSuffix(got, want) || (got == "") != (want == "") {
				t.Errorf("%s leads to %q", in, got)
			}
		}
		text, _, err := w.Section(w.ctx, w.now(), "L1/01-lines/01-equations", "en")
		if err != nil || !strings.Contains(text, "Take one sheet") {
			t.Errorf("the new text is %.80q, %v", text, err)
		}
		names, err := w.Names(w.ctx, ref.Ref{Kind: ref.Statement, Key: "math/thm:meet"})
		if got := fmt.Sprint(names); err != nil || got != "[stmt:math/thm:meet stmt:math/thm:lines-meet stmt:math/thm:one-point]" {
			t.Errorf("the theorem has the names %s, %v", got, err)
		}
		// Somebody who has the old edition in the hand can go on with it.
		if text, _, err := w.Section(w.ctx, old, "L1/01-lines/01-equations", "en"); err != nil || !strings.Contains(text, "Take a sheet") {
			t.Errorf("the old text is %.80q, %v", text, err)
		}

		c, err := w.Back(w.ctx, "math", nil)
		if err != nil || c.From != "2027.1.5" || c.To != "2026.12.27" || len(c.Moved) != 0 || len(c.Gone) != 2 {
			t.Errorf("the way back is %+v, %v", c, err)
		}
		if got := w.find("concept:math/plane"); got != "plane |  | /math/concepts/plane" {
			t.Errorf("after the way back, the concept is %q", got)
		}
		if got := w.find("stmt:math/thm:one-point"); !strings.HasSuffix(got, "/math/L1/01-lines/02-two-lines#thm:one-point") {
			t.Errorf("after the way back, the theorem is %q", got)
		}
		names, err = w.Names(w.ctx, ref.Ref{Kind: ref.Statement, Key: "math/thm:meet"})
		if err != nil || len(names) != 1 {
			t.Errorf("after the way back, a theorem has the names %v of another one, %v", names, err)
		}
		if got := w.find("stmt:math/thm:meet"); !strings.HasSuffix(got, "gone after 2027.1.5") {
			t.Errorf("after the way back, the new name is %q", got)
		}
		if _, err := w.Back(w.ctx, "math", nil); err != nil || w.now().Info.Edition != "2027.1.5" {
			t.Errorf("the second way back gives %q, %v", w.now().Info.Edition, err)
		}

		// The third edition is the first one again. Only two editions stay, and no text is there two times.
		a = w.add(w.small("2027.2.1"))
		if want := []OldName{{LabelName, "thm:meet", "Two lines meet in one point"}, {SectionName, "L1/01-lines/02-pairs", "Two lines"}}; !slices.Equal(a.Gone, want) {
			t.Errorf("gone are %+v", a.Gone)
		}
		editions, err := w.Editions(w.ctx)
		w.ok(err)
		if len(editions) != 2 || editions[0].Edition != "2027.2.1" || editions[1].Edition != "2027.1.5" {
			t.Errorf("the editions are %+v", editions)
		}
		after := w.rows()
		if after["library_file"] != 2*before["library_file"] || after["library_data"] >= 2*before["library_data"] {
			t.Errorf("the tables had %v and have %v", before, after)
		}
	})
}

func TestStop(t *testing.T) {
	each(t, func(w *world) {
		empty := w.rows()
		if _, err := w.Add(w.ctx, w.small("2026.12.27"), AddOptions{Accept: func(Change) bool { return false }}); !errors.Is(err, ErrStopped) {
			t.Errorf("a no gives %v", err)
		}
		if _, err := w.Back(w.ctx, "math", nil); errs.KindOf(err) != errs.NotFound {
			t.Errorf("a way back to nothing gives %v", err)
		}
		if got := w.rows(); !maps.Equal(got, empty) {
			t.Errorf("a no leaves %v", got)
		}

		w.add(w.small("2026.12.27"))
		full := w.rows()
		// The person stops the command when the first files are there.
		ctx, stop := context.WithCancel(w.ctx)
		_, err := w.Add(ctx, w.next("2027.1.5"), AddOptions{Accept: func(Change) bool { stop(); return true }})
		if !errors.Is(err, context.Canceled) {
			t.Errorf("a stop gives %v", err)
		}
		if got := w.rows(); !maps.Equal(got, full) {
			t.Errorf("a stop leaves %v, and before it was %v", got, full)
		}

		// The computer stops, so the rows stay until the next installation.
		_, err = w.begin(w.ctx, pack.Info{Subject: "math", Edition: "2027.1.1"})
		w.ok(err)
		w.add(w.next("2027.1.5"))
		if got := w.rows()["library_edition"]; got != 2 {
			t.Errorf("there are %d editions", got)
		}
	})
}

func TestTwoAtTheSameTime(t *testing.T) {
	each(t, func(w *world) {
		w.add(w.small("2026.12.27"))
		_, err := w.Add(w.ctx, w.next("2027.1.5"), AddOptions{Accept: func(Change) bool {
			w.add(w.small("2027.1.1"))
			return true
		}})
		if errs.KindOf(err) != errs.Conflict {
			t.Errorf("the slow one gives %v", err)
		}
		if got := w.now().Info.Edition; got != "2027.1.1" {
			t.Errorf("the edition is %s", got)
		}
	})
}

func TestBadPack(t *testing.T) {
	each(t, func(w *world) {
		_, err := w.Add(w.ctx, w.small("2026.12.27", `href="concept:determinant"`, `href="concept:trace"`), AddOptions{})
		bad, ok := errors.AsType[*BadPack](err)
		if !ok || len(bad.Problems) != 1 || !strings.Contains(err.Error(), "concept:trace") {
			t.Errorf("the error is %v", err)
		}
		if got := w.rows()["library_edition"]; got != 0 {
			t.Errorf("there are %d editions", got)
		}
	})
}

func TestNothingAboutPeople(t *testing.T) {
	each(t, func(w *world) {
		w.ok(w.Export(w.ctx, id.ID(1), nil))
		w.ok(w.db.Write(w.ctx, func(tx *db.Tx) error { return w.Erase(tx, 1) }))
	})
}
