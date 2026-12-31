package path

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/pace"
	"github.com/tamnd/learn3/ref"
)

var (
	kim     = access.Viewer{User: 1}
	lan     = access.Viewer{User: 2}
	visitor = access.Viewer{}

	rows   = ref.Ref{Kind: ref.Section, Key: "math/A1/02/rows"}
	rank   = ref.Ref{Kind: ref.Concept, Key: "math/rank"}
	meet   = ref.Ref{Kind: ref.Exercise, Key: "math/exr:meet"}
	old    = ref.Ref{Kind: ref.Section, Key: "math/A1/01/old"}
	lines  = ref.Ref{Kind: ref.Section, Key: "math/A1/01/lines"} // the new name of old
	gone   = ref.Ref{Kind: ref.Section, Key: "math/A1/09/gone"}
	forest = ref.Ref{Kind: ref.Concept, Key: "math/forest"} // it does not exist
)

type people struct {
	blocked bool
	hidden  []id.ID
}

func (p *people) People(_ context.Context, ids []id.ID) (map[id.ID]access.Person, error) {
	out := map[id.ID]access.Person{}
	for _, x := range ids {
		if x == 1 || x == 2 {
			out[x] = access.Person{ID: x, Handle: []string{"", "kim", "lan"}[x]}
		}
	}
	return out, nil
}
func (p *people) Handles(context.Context, []string) (map[string]id.ID, error) { return nil, nil }
func (p *people) Hidden(_ context.Context, v id.ID) ([]id.ID, error) {
	if p.blocked {
		return []id.ID{3 - v}, nil
	}
	return p.hidden, nil
}
func (p *people) Blocks(context.Context, id.ID, id.ID) (bool, error) { return p.blocked, nil }

type world struct {
	*Service
	t      *testing.T
	ctx    context.Context
	d      *db.DB
	now    time.Time
	people *people
	done   map[Task]bool
	gone   bool // the section gone is gone
	silent bool // nobody may write
}

func each(t *testing.T, fn func(w *world)) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		w := &world{t: t, d: d, ctx: t.Context(), now: time.Date(2027, 3, 1, 9, 0, 0, 0, time.UTC), people: &people{}, done: map[Task]bool{}}
		var err error
		w.Service, err = New(d, Options{
			People: w.people,
			Current: func(_ context.Context, things ...ref.Ref) (map[ref.Ref]ref.Ref, error) {
				out := map[ref.Ref]ref.Ref{}
				for _, r := range things {
					switch {
					case r == old:
						out[r] = lines
					case r != forest && (r != gone || !w.gone):
						out[r] = r
					}
				}
				return out, nil
			},
			Done: func(_ context.Context, v access.Viewer, steps []Step) (map[Task]bool, error) {
				for _, k := range steps {
					if k.Rule == ByHand || k.Rule == "" {
						t.Errorf("the program gets a step with the rule %q", k.Rule)
					}
				}
				if v.User != kim.User {
					return nil, nil
				}
				return w.done, nil
			},
			Way: func(_ context.Context, _ access.Viewer, before bool, goals ...ref.Ref) (Way, error) {
				return Way{Goals: goals, Steps: []Step{{Ref: lines}, {Ref: rows}}, Books: 1, Concepts: 3, Known: 1}, nil
			},
			MayWrite: func(context.Context, access.Viewer) error {
				if w.silent {
					return errs.New(errs.Denied, "you may not write")
				}
				return nil
			},
			Now: func() time.Time { return w.now }, Pace: &pace.Limiter{PerMinute: 1e6, Burst: 1e6},
		})
		if err != nil {
			t.Fatal(err)
		}
		fn(w)
	}, db.Set{Feature: "path", FS: files}, event.Migrations)
}

func (w *world) ok(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) kind(err error, want errs.Kind) {
	w.t.Helper()
	if err == nil || errs.KindOf(err) != want {
		w.t.Errorf("the error is %v, want the kind %v", err, want)
	}
}

func (w *world) make(v access.Viewer, title string, steps ...Step) Path {
	w.t.Helper()
	w.now = w.now.Add(time.Minute)
	p, err := w.Make(w.ctx, v, Change{Title: &title, Steps: &steps})
	w.ok(err)
	return p
}

func (w *world) change(v access.Viewer, p Path, c Change) Path {
	w.t.Helper()
	w.now = w.now.Add(time.Minute)
	p, err := w.Change(w.ctx, v, p.ID, c)
	w.ok(err)
	return p
}

// steps writes the steps in short: the number, the last part of the name or the words, and + for done.
func steps(p Path) string {
	var out []string
	for _, k := range p.Steps {
		x := string(rune('0'+k.ID)) + ":" + k.Ref.Key[strings.LastIndexAny(k.Ref.Key, "/")+1:]
		if k.Ref.IsZero() {
			x += k.Note
		}
		if k.Done {
			x += "+"
		}
		out = append(out, x)
	}
	return strings.Join(out, " ")
}

func TestSteps(t *testing.T) {
	each(t, func(w *world) {
		p := w.make(kim, "  To the\n rank ", Step{Ref: old}, Step{Ref: rank, Rule: Known}, Step{Note: "Read the paper"}, Step{Ref: meet, Due: "2027-03-10", Note: "only the first part"})
		if got := steps(p); got != "1:lines 2:rank 3:Read the paper 4:exr:meet" || p.Title != "To the rank" || p.Public || p.Version != 1 || p.Size != 4 || p.Done != 0 {
			t.Fatalf("the path is %+v with the steps %s", p, got)
		}
		if k := p.Steps; k[0].Rule != Read || k[1].Rule != Known || k[2].Rule != ByHand || k[3].Rule != Practised || k[3].Due != "2027-03-10" {
			t.Errorf("the rules are not right: %+v", k)
		}

		// The rules and the ticks.
		w.done[Task{lines, Read}] = true
		w.done[Task{rank, Practised}] = true // it is not enough for this step
		w.ok(w.Tick(w.ctx, kim, p.ID, 3, true))
		w.ok(w.Tick(w.ctx, kim, p.ID, 3, true))
		w.kind(w.Tick(w.ctx, kim, p.ID, 9, true), errs.NotFound)
		w.kind(w.Tick(w.ctx, lan, p.ID, 3, true), errs.NotFound)
		p, err := w.Get(w.ctx, kim, p.ID)
		w.ok(err)
		if got := steps(p); got != "1:lines+ 2:rank 3:Read the paper+ 4:exr:meet" || p.Done != 2 || p.Next == nil || p.Next.ID != 2 || p.Finished() || p.Steps[0].Ticked || !p.Steps[2].Ticked {
			t.Errorf("after some work, the path is %+v with the steps %s", p, got)
		}

		// Another order, one step less and a new one. The tick stays with its step.
		list := []Step{p.Steps[2], {Ref: rows}, p.Steps[0], p.Steps[3]}
		_, err = w.Change(w.ctx, kim, p.ID, Change{Steps: &list})
		w.kind(err, errs.Invalid) // no version
		p = w.change(kim, p, Change{Steps: &list, Version: 1})
		if got := steps(p); got != "3:Read the paper+ 5:rows 1:lines+ 4:exr:meet" || p.Version != 2 {
			t.Errorf("after the change, the steps are %s", got)
		}
		_, err = w.Change(w.ctx, kim, p.ID, Change{Steps: &list, Version: 1})
		w.kind(err, errs.Conflict)

		for _, bad := range [][]Step{
			{{}},
			{{Ref: rows}, {Ref: rows}},
			{{Ref: lines}, {Ref: old}},
			{{Ref: forest}},
			{{Ref: rows, Rule: Known}},
			{{Ref: rows, Due: "10 March"}},
			{{ID: 77, Ref: rows}},
			{{ID: 1, Ref: rows}, {ID: 1, Ref: rank}},
			{{Ref: ref.Of(ref.Note, 4)}},
			{{Note: strings.Repeat("a", MaxNote+1)}},
			make([]Step, MaxSteps+1),
		} {
			_, err := w.Change(w.ctx, kim, p.ID, Change{Steps: &bad, Version: 2})
			w.kind(err, errs.Invalid)
		}
		_, err = w.Make(w.ctx, kim, Change{})
		w.kind(err, errs.Invalid) // no title
		_, err = w.Make(w.ctx, visitor, Change{Title: new("A")})
		w.kind(err, errs.SignIn)

		// All done.
		w.done[Task{rows, Read}], w.done[Task{meet, Practised}] = true, true
		if p, err = w.Get(w.ctx, kim, p.ID); err != nil || !p.Finished() || p.Next != nil {
			t.Errorf("a path with all steps done is %+v, %v", p, err)
		}
		if list, err := w.Active(w.ctx, kim); err != nil || len(list) != 0 {
			t.Errorf("a finished path is active: %+v, %v", list, err)
		}
		w.ok(w.Tick(w.ctx, kim, p.ID, 3, false))
		if list, err := w.Active(w.ctx, kim); err != nil || len(list) != 1 || list[0].Next.ID != 3 || len(list[0].Steps) != 4 {
			t.Errorf("the active paths are %+v, %v", list, err)
		}
	})
}

func TestGone(t *testing.T) {
	each(t, func(w *world) {
		p := w.make(kim, "Old books", Step{Ref: gone}, Step{Ref: rows})
		w.gone = true
		// The author can still change the path, and the step stays until they remove it.
		p = w.change(kim, p, Change{Steps: new([]Step{p.Steps[1], p.Steps[0]}), Version: 1, Public: new(true)})
		if got := steps(p); got != "2:rows 1:gone" {
			t.Errorf("the steps are %s", got)
		}
		_, err := w.Change(w.ctx, kim, p.ID, Change{Steps: new(append(p.Steps, Step{Ref: gone})), Version: 2})
		w.kind(err, errs.Invalid)
		// A copy does not have it.
		c, err := w.Take(w.ctx, lan, p.ID, 0)
		w.ok(err)
		if got := steps(c); got != "1:rows" {
			t.Errorf("the steps of the copy are %s", got)
		}
	})
}

func TestShare(t *testing.T) {
	each(t, func(w *world) {
		p := w.make(kim, "Rank", Step{Ref: rows, Due: "2027-03-10", Note: "slowly"}, Step{Ref: rank})
		hides := func(v access.Viewer) {
			t.Helper()
			_, err := w.Get(w.ctx, v, p.ID)
			w.kind(err, errs.NotFound)
			_, err = w.Take(w.ctx, lan, p.ID, 0)
			w.kind(err, errs.NotFound)
			if l, err := w.Public(w.ctx, v, 0, 0); err != nil || len(l.Paths) != 0 {
				t.Errorf("a private path is in the list: %+v, %v", l, err)
			}
			if cards, err := w.Resolve(w.ctx, v, []ref.Ref{ref.Of(ref.Path, p.ID)}); err != nil || len(cards) != 0 {
				t.Errorf("a private path has a card: %v, %v", cards, err)
			}
		}
		hides(lan)
		hides(visitor)

		w.silent = true
		_, err := w.Change(w.ctx, kim, p.ID, Change{Public: new(true)})
		w.kind(err, errs.Denied)
		w.silent = false
		p = w.change(kim, p, Change{Public: new(true), Goals: new([]ref.Ref{rank, rank})})
		if !p.Public || !slices.Equal(p.Goals, []ref.Ref{rank}) {
			t.Errorf("the public path is %+v", p)
		}
		w.done[Task{rows, Read}] = true
		w.ok(w.Tick(w.ctx, kim, p.ID, 2, true))

		// Another person sees the steps, and not what kim did.
		got, err := w.Get(w.ctx, lan, p.ID)
		w.ok(err)
		if got.Done != 0 || steps(got) != "1:rows 2:rank" || got.Author.Handle != "kim" {
			t.Errorf("lan sees %+v", got)
		}
		_, err = w.Change(w.ctx, lan, p.ID, Change{Title: new("Mine")})
		w.kind(err, errs.NotFound)
		w.kind(w.Delete(w.ctx, lan, p.ID), errs.NotFound)

		c, err := w.Take(w.ctx, lan, p.ID, 0)
		w.ok(err)
		if c.Source != p.ID || c.Public || c.Author.ID != lan.User || c.Steps[0].Due != "" || c.Steps[0].Note != "slowly" || c.Title != "Rank" || !slices.Equal(c.Goals, p.Goals) {
			t.Errorf("the copy is %+v", c)
		}
		if cards, err := w.Resolve(w.ctx, visitor, []ref.Ref{ref.Of(ref.Path, p.ID), ref.Of(ref.Path, c.ID)}); err != nil || len(cards) != 1 || cards[ref.Of(ref.Path, p.ID)].Title != "Rank" {
			t.Errorf("the cards are %v, %v", cards, err)
		}

		w.people.blocked = true
		_, err = w.Get(w.ctx, lan, p.ID)
		w.kind(err, errs.NotFound)
		if l, err := w.Public(w.ctx, lan, 0, 0); err != nil || len(l.Paths) != 0 {
			t.Errorf("the path of a person who blocked lan is in the list: %+v, %v", l, err)
		}
		w.people.blocked = false

		// A moderator hides it, and the author cannot show it again.
		object := ref.Of(ref.Path, p.ID)
		if _, text, err := w.Copy(w.ctx, object); err != nil || !strings.Contains(text, "- slowly") {
			t.Errorf("the text for a moderator is %q, %v", text, err)
		}
		if _, _, err := w.Copy(w.ctx, ref.Of(ref.Path, c.ID)); errs.KindOf(err) != errs.NotFound {
			t.Errorf("a moderator can read a private path: %v", err)
		}
		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Hide(tx, object, true) }))
		hides(visitor)
		p = w.change(kim, p, Change{Public: new(true), Away: new(true)})
		if !p.Hidden || p.Away.IsZero() {
			t.Errorf("for its author, the hidden path is %+v", p)
		}
		hides(visitor)
		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Hide(tx, object, false) }))
		if l, err := w.Public(w.ctx, visitor, kim.User, 0); err != nil || len(l.Paths) != 1 || l.Paths[0].Steps != nil || l.Paths[0].Size != 2 {
			t.Errorf("the public paths are %+v, %v", l, err)
		}
		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Remove(tx, object) }))
		hides(visitor)
		if list, err := w.Mine(w.ctx, lan); err != nil || len(list) != 1 {
			t.Errorf("the copy went away with its source: %+v, %v", list, err)
		}
	})
}

func TestLists(t *testing.T) {
	each(t, func(w *world) {
		var all []Path
		for range PageSize + 2 {
			p := w.make(kim, "Path", Step{Ref: rows})
			all = append(all, w.change(kim, p, Change{Public: new(true)}))
		}
		first, err := w.Public(w.ctx, lan, 0, 0)
		w.ok(err)
		second, err := w.Public(w.ctx, lan, 0, first.Next)
		w.ok(err)
		if len(first.Paths) != PageSize || len(second.Paths) != 2 || second.Next != 0 || second.Paths[1].ID != all[0].ID {
			t.Errorf("the parts have %d and %d paths, and the end is %v", len(first.Paths), len(second.Paths), second.Next)
		}

		// The last change is first, and what the person put away is at the end.
		w.change(kim, all[3], Change{Title: new("Changed")})
		w.change(kim, all[4], Change{Away: new(true)})
		mine, err := w.Mine(w.ctx, kim)
		w.ok(err)
		if len(mine) != PageSize+2 || mine[0].ID != all[3].ID || mine[len(mine)-1].ID != all[4].ID {
			t.Errorf("the order of the own paths is not right: first %v, last %v", mine[0], mine[len(mine)-1])
		}
		// The page of a person has their paths, also for a person who muted them.
		w.make(lan, "Of Lan", Step{Ref: rows})
		theirs := func(want int) {
			t.Helper()
			if list, err := w.Public(w.ctx, lan, kim.User, second.Paths[0].ID); err != nil || len(list.Paths) != want {
				t.Errorf("the person has %d paths before the last part, want %d, %v", len(list.Paths), want, err)
			}
		}
		theirs(1)
		w.people.hidden = []id.ID{kim.User}
		theirs(1)
		w.people.blocked = true
		theirs(0)
		w.people.blocked, w.people.hidden = false, nil
		if list, err := w.Active(w.ctx, kim); err != nil || len(list) != PageSize+1 {
			t.Errorf("there are %d active paths, %v", len(list), err)
		}
		_, err = w.Mine(w.ctx, visitor)
		w.kind(err, errs.SignIn)
	})
}

func TestWay(t *testing.T) {
	each(t, func(w *world) {
		w.done[Task{lines, Read}] = true
		way, err := w.Way(w.ctx, kim, false, rank)
		w.ok(err)
		if len(way.Steps) != 2 || !way.Steps[0].Done || way.Steps[1].Done || way.Steps[0].Rule != Read {
			t.Errorf("the way is %+v", way)
		}
		_, err = w.Way(w.ctx, kim, false)
		w.kind(err, errs.Invalid)
	})
}

func TestKeep(t *testing.T) {
	each(t, func(w *world) {
		p := w.make(kim, "Rank", Step{Ref: rows, Due: "2027-03-10"}, Step{Note: "Rest"})
		w.ok(w.Tick(w.ctx, kim, p.ID, 2, true))
		other := w.make(lan, "Other", Step{Ref: rows})
		w.ok(w.Tick(w.ctx, lan, other.ID, 1, true))

		var out bytes.Buffer
		a := archive.New(&out)
		w.ok(w.Export(w.ctx, kim.User, a.Folder("path")))
		w.ok(a.Close(""))
		z, err := zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len()))
		w.ok(err)
		f, err := z.Open("path/" + p.ID.String() + ".md")
		w.ok(err)
		text, err := io.ReadAll(f)
		w.ok(err)
		if want := "# Rank\n\n1. [ ] [[section:math/A1/02/rows]] (2027-03-10)\n2. [x] Rest\n"; string(text) != want {
			t.Errorf("the file is\n%s\nwant\n%s", text, want)
		}

		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Erase(tx, kim.User) }))
		w.ok(w.d.Read(w.ctx, func(tx *db.Tx) error {
			n, err := tx.One[int]("SELECT (SELECT COUNT(*) FROM path_path) * 10 + (SELECT COUNT(*) FROM path_tick)")
			if n != 11 {
				t.Errorf("after the erase, the rows are %d, want one path and one tick of lan", n)
			}
			return err
		}))
	})
}
