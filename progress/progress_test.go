package progress

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"maps"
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
	kim = access.Viewer{User: 1}
	lan = access.Viewer{User: 2}

	lines = ref.Ref{Kind: ref.Section, Key: "math/A1/01-lines"}
	// ways is the name that the section lines gets in a new edition.
	ways  = ref.Ref{Kind: ref.Section, Key: "math/A1/01-ways"}
	other = ref.Ref{Kind: ref.Section, Key: "math/A1/02-other"} // it defines nothing

	line = ref.Ref{Kind: ref.Concept, Key: "math/line"}
	rank = ref.Ref{Kind: ref.Concept, Key: "math/rank"}
	// height is the name that the concept rank gets in a new edition.
	height = ref.Ref{Kind: ref.Concept, Key: "math/height"}
)

type world struct {
	*Service
	t       *testing.T
	ctx     context.Context
	d       *db.DB
	bus     *event.Bus
	now     time.Time
	renamed bool
}

// moved returns the current name.
func (w *world) moved(r ref.Ref) ref.Ref {
	if w.renamed {
		switch r {
		case lines:
			return ways
		case rank:
			return height
		}
	}
	return r
}

func each(t *testing.T, fn func(w *world)) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		w := &world{t: t, d: d, ctx: t.Context(), now: time.Date(2027, 3, 1, 9, 0, 0, 0, time.UTC)}
		opt := Options{
			Section: func(_ context.Context, r ref.Ref) (Section, error) {
				switch r = w.moved(r); {
				case r == other:
					return Section{Ref: r}, nil
				case r == w.moved(lines):
					return Section{r, []ref.Ref{line, w.moved(rank)}}, nil
				}
				return Section{}, errs.New(errs.NotFound, "there is no such section")
			},
			Ties: func(_ context.Context, x ref.Ref) ([]Tie, error) {
				switch {
				case strings.HasPrefix(x.Key, "math/exr:rank"):
					return []Tie{{w.moved(rank), Direct}}, nil
				case x.Key == "math/exr:both":
					return []Tie{{line, Near}, {w.moved(rank), Near}}, nil
				}
				return nil, errs.New(errs.NotFound, "there is no such exercise")
			},
			Current: func(_ context.Context, refs ...ref.Ref) (map[ref.Ref]ref.Ref, error) {
				out := map[ref.Ref]ref.Ref{}
				for _, r := range refs {
					if to := w.moved(r); to == line || to == w.moved(rank) {
						out[r] = to
					}
				}
				return out, nil
			},
			Names: func(_ context.Context, refs ...ref.Ref) (map[ref.Ref]ref.Ref, error) {
				out := map[ref.Ref]ref.Ref{}
				for _, r := range refs {
					out[r] = r
					switch {
					case w.renamed && r == ways:
						out[lines] = r
					case w.renamed && r == height:
						out[rank] = r
					}
				}
				return out, nil
			},
			Now: func() time.Time { return w.now }, Pace: &pace.Limiter{PerMinute: 1e6, Burst: 1e6},
		}
		var err error
		if w.Service, err = New(d, opt); err != nil {
			t.Fatal(err)
		}
		w.bus = event.NewBus(d, nil)
		w.Subscribe(w.bus)
		fn(w)
	}, db.Set{Feature: "progress", FS: files}, event.Migrations)
}

func (w *world) ok(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) bad(err error, kind errs.Kind) {
	w.t.Helper()
	if errs.KindOf(err) != kind {
		w.t.Fatalf("the error is %v, want the kind %v", err, kind)
	}
}

// done sends the event of an attempt.
func (w *world) done(v access.Viewer, attempt int, exercise, verdict string, hint, looked bool) {
	w.t.Helper()
	w.send(event.Event{Kind: "practice.done", Actor: v.User, Object: ref.Of(ref.Attempt, id.ID(attempt)), About: []ref.Ref{{Kind: ref.Exercise, Key: "math/exr:" + exercise}}, Author: v.User, At: w.now},
		map[string]any{"verdict": verdict, "hint": hint, "looked": looked})
}

func (w *world) send(e event.Event, details any) {
	w.t.Helper()
	w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return event.Append(tx, e, details) }))
	w.ok(w.bus.Drain(w.ctx))
}

func (w *world) state(v access.Viewer, concept ref.Ref, want State, evidence int) Concept {
	w.t.Helper()
	c, err := w.Get(w.ctx, v, concept)
	w.ok(err)
	if c.State != want || len(c.Evidence) != evidence {
		w.t.Fatalf("%s is %s with %d reasons, want %s with %d", concept, c.State, len(c.Evidence), want, evidence)
	}
	return c
}

func TestRead(t *testing.T) {
	each(t, func(w *world) {
		w.state(kim, rank, Fresh, 0)
		w.ok(w.Finish(w.ctx, kim, lines))
		first := w.now
		w.now = w.now.Add(time.Hour)
		w.ok(w.Finish(w.ctx, kim, lines)) // nothing changes
		w.ok(w.Finish(w.ctx, kim, other))
		c := w.state(kim, rank, Met, 1)
		if e := c.Evidence[0]; e.Kind != Read || e.About != lines || !e.At.Equal(first) || !c.Since.Equal(first) {
			t.Errorf("the reason is %+v", e)
		}
		w.state(kim, line, Met, 1)
		w.state(lan, rank, Fresh, 0)

		read, err := w.Sections(w.ctx, kim)
		w.ok(err)
		if want := []Done{{other, w.now}, {lines, first}}; !slices.EqualFunc(read, want, func(a, b Done) bool { return a.Section == b.Section && a.At.Equal(b.At) }) {
			t.Errorf("the sections are %v", read)
		}
		times, err := w.WhenRead(w.ctx, kim, lines, ways)
		w.ok(err)
		if len(times) != 1 || !times[lines].Equal(first) {
			t.Errorf("the times are %v", times)
		}

		// A new edition gives new names. What the person did stays.
		w.renamed = true
		if times, err = w.WhenRead(w.ctx, kim, ways); err != nil || !times[ways].Equal(first) {
			t.Errorf("after the new name the times are %v, %v", times, err)
		}
		w.state(kim, height, Met, 1)
		w.state(kim, rank, Met, 1)
		w.ok(w.Finish(w.ctx, kim, ways))
		w.state(kim, height, Met, 1)
		w.ok(w.Undo(w.ctx, kim, ways))
		w.state(kim, height, Fresh, 0)
		if times, err = w.WhenRead(w.ctx, kim, ways); err != nil || len(times) != 0 {
			t.Errorf("after the undo the times are %v, %v", times, err)
		}

		w.bad(w.Finish(w.ctx, access.Viewer{}, lines), errs.SignIn)
		w.bad(w.Finish(w.ctx, kim, ref.Ref{Kind: ref.Section, Key: "math/A9"}), errs.NotFound)
		_, err = w.Get(w.ctx, kim, ref.Ref{Kind: ref.Concept, Key: "math/nothing"})
		w.bad(err, errs.NotFound)
	})
}

func TestTogether(t *testing.T) {
	each(t, func(w *world) {
		w.ok(w.Finish(w.ctx, kim, lines))
		w.now = w.now.Add(time.Hour)
		w.ok(w.Finish(w.ctx, lan, other))
		w.now = w.now.Add(time.Hour)
		w.ok(w.Finish(w.ctx, lan, lines))
		check := func(people []id.ID, want ...Reached) {
			t.Helper()
			got, err := w.Together(w.ctx, people, lines, other)
			w.ok(err)
			if !slices.EqualFunc(got, want, func(a, b Reached) bool { return a.Person == b.Person && a.Section == b.Section }) {
				t.Errorf("they read %v, want %v", got, want)
			}
		}
		check([]id.ID{kim.User, lan.User}, Reached{Person: lan.User, Section: lines}, Reached{Person: lan.User, Section: other}, Reached{Person: kim.User, Section: lines})
		check([]id.ID{kim.User}, Reached{Person: kim.User, Section: lines})
		check(nil)
	})
}

func TestTiles(t *testing.T) {
	each(t, func(w *world) {
		check := func(v access.Viewer, want map[ref.Ref]Tile) {
			t.Helper()
			got, err := w.Tiles(w.ctx, v, Section{lines, []ref.Ref{line, rank}}, Section{Ref: other})
			w.ok(err)
			if !maps.Equal(got, want) {
				t.Errorf("the tiles are %v, want %v", got, want)
			}
		}
		check(kim, map[ref.Ref]Tile{})
		w.ok(w.Finish(w.ctx, kim, lines))
		w.ok(w.Finish(w.ctx, kim, other))
		check(kim, map[ref.Ref]Tile{lines: TileRead, other: TileRead})
		w.ok(w.Say(w.ctx, kim, rank, Can))
		check(kim, map[ref.Ref]Tile{lines: TilePractised, other: TileRead})
		check(lan, map[ref.Ref]Tile{})
		check(access.Viewer{}, map[ref.Ref]Tile{})

		// A person can know a section before they read it.
		w.ok(w.Say(w.ctx, lan, rank, Can))
		check(lan, map[ref.Ref]Tile{lines: TilePractised})
	})
	for _, x := range []struct {
		states []State
		want   Tile
	}{
		{[]State{Known, Known, Known, Known, Fresh}, TileKnown},
		{[]State{Solid, Known, Known, Practised}, TilePractised},
		{[]State{Practised, Met}, TilePractised},
		{[]State{Known, Met, Met}, TileRead},
		{nil, TileRead},
	} {
		states, list := map[ref.Ref]State{}, []ref.Ref(nil)
		for i, s := range x.states {
			c := ref.Of(ref.Concept, id.ID(i+1))
			states[c], list = s, append(list, c)
		}
		if got := tile(true, list, states); got != x.want {
			t.Errorf("a section with %v has the tile %d, want %d", x.states, got, x.want)
		}
	}
}

func TestSay(t *testing.T) {
	each(t, func(w *world) {
		w.ok(w.Say(w.ctx, kim, rank, Can))
		w.state(kim, rank, Practised, 1)
		w.ok(w.Say(w.ctx, kim, rank, Seen))
		w.state(kim, rank, Met, 1)
		w.renamed = true
		w.ok(w.Say(w.ctx, kim, height, Can))
		w.state(kim, height, Practised, 1)
		w.ok(w.Say(w.ctx, kim, rank, Nothing)) // the old name leads to the new one
		w.state(kim, height, Fresh, 0)
		w.bad(w.Say(w.ctx, kim, height, "perhaps"), errs.Invalid)
		w.bad(w.Say(w.ctx, access.Viewer{}, height, Can), errs.SignIn)
		w.bad(w.Say(w.ctx, kim, ways, Can), errs.NotFound)

		w.ok(w.SayAll(w.ctx, kim, []ref.Ref{height, line}, Can))
		w.state(kim, height, Practised, 1)
		w.state(kim, line, Practised, 1)
		w.bad(w.SayAll(w.ctx, kim, []ref.Ref{height, ways}, Nothing), errs.NotFound)
		w.state(kim, height, Practised, 1)
		w.ok(w.SayAll(w.ctx, kim, nil, Can))
	})
}

func TestExercises(t *testing.T) {
	each(t, func(w *world) {
		w.done(kim, 1, "rank-one", "right", false, false)
		w.state(kim, rank, Practised, 1)
		w.now = w.now.Add(24 * time.Hour)
		w.done(kim, 2, "both", "right", false, false)
		w.state(kim, line, Practised, 1)
		c := w.state(kim, rank, Known, 2)
		if e := c.Evidence[0]; e.Kind != Exercise || e.About.Key != "math/exr:both" || e.Source != ref.Of(ref.Attempt, 2) || e.Score != Right || e.Weight != Near {
			t.Errorf("the newest reason is %+v", e)
		}

		// The person changes the result of the same attempt.
		w.done(kim, 2, "both", "wrong", false, false)
		w.state(kim, rank, Practised, 2)
		w.state(kim, line, Met, 1)
		w.done(kim, 2, "both", "right", true, false)
		if c = w.state(kim, rank, Practised, 2); c.Evidence[0].Score != WithHint {
			t.Errorf("the score with a hint is %v", c.Evidence[0].Score)
		}
		// The solution before a try shows nothing, and an exercise that is gone has no concept.
		w.done(kim, 3, "rank-two", "", false, true)
		w.done(kim, 4, "gone", "right", false, false)
		w.state(kim, rank, Practised, 2)
		w.send(event.Event{Kind: "practice.deleted", Actor: kim.User, Object: ref.Of(ref.Attempt, 2), Author: kim.User}, nil)
		w.state(kim, rank, Practised, 1)
		w.state(kim, line, Fresh, 0)

		// The person takes a reason away.
		c = w.state(kim, rank, Practised, 1)
		w.bad(w.Remove(w.ctx, lan, c.Evidence[0].ID), errs.NotFound)
		w.ok(w.Remove(w.ctx, kim, c.Evidence[0].ID))
		w.bad(w.Remove(w.ctx, kim, c.Evidence[0].ID), errs.NotFound)
		w.state(kim, rank, Fresh, 0)
	})
}

func TestAll(t *testing.T) {
	each(t, func(w *world) {
		w.ok(w.Finish(w.ctx, kim, lines))
		w.now = w.now.Add(time.Hour)
		w.done(kim, 1, "rank-one", "right", false, false)
		w.ok(w.Say(w.ctx, lan, rank, Can))
		check := func(concept ref.Ref) {
			t.Helper()
			all, err := w.All(w.ctx, kim)
			w.ok(err)
			if len(all) != 2 || all[0].Ref != concept || all[0].State != Practised || all[1].Ref != line || all[1].State != Met || all[0].Evidence != nil {
				t.Errorf("the concepts are %+v", all)
			}
			states, err := w.States(w.ctx, kim, line, concept, ways)
			w.ok(err)
			if want := map[ref.Ref]State{line: Met, concept: Practised}; !maps.Equal(states, want) {
				t.Errorf("the states are %v", states)
			}
		}
		check(rank)
		w.renamed = true
		check(height)
		if states, err := w.States(w.ctx, access.Viewer{}, line); err != nil || len(states) != 0 {
			t.Errorf("a visitor has %v, %v", states, err)
		}
		_, err := w.All(w.ctx, access.Viewer{})
		w.bad(err, errs.SignIn)

		var b bytes.Buffer
		a := archive.New(&b)
		w.ok(w.Export(w.ctx, kim.User, a.Folder("progress")))
		w.ok(a.Close("learn3"))
		z, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
		w.ok(err)
		text := ""
		for _, f := range z.File {
			r, err := f.Open()
			w.ok(err)
			part, err := io.ReadAll(r)
			w.ok(err)
			w.ok(r.Close())
			text += f.Name + "\n" + string(part)
		}
		for _, want := range []string{"progress/sections.json", "progress/evidence.json", lines.String(), "math/exr:rank-one", rank.String()} {
			if !strings.Contains(text, want) {
				t.Errorf("the export has no %s:\n%s", want, text)
			}
		}

		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Erase(tx, kim.User) }))
		w.state(kim, height, Fresh, 0)
		w.state(lan, height, Practised, 1)
		// A result that was on its way does not stay.
		w.done(kim, 5, "rank-one", "right", false, false)
		w.send(event.Event{Kind: "account.erased", Actor: kim.User, Object: ref.Of(ref.User, kim.User), Author: kim.User}, nil)
		w.state(kim, height, Fresh, 0)
		w.state(lan, height, Practised, 1)
	})
}

// The answer to a card about a concept is direct evidence, and an answer that the person takes back is none.
func TestCards(t *testing.T) {
	each(t, func(w *world) {
		send := func(kind string, card int, about ref.Ref, details map[string]any) {
			w.send(event.Event{Kind: kind, Actor: kim.User, Object: ref.Of(ref.Flashcard, id.ID(card)), About: []ref.Ref{about}, Author: kim.User, At: w.now}, details)
		}
		send("review.done", 1, rank, map[string]any{"grade": "good"})
		c := w.state(kim, rank, Met, 1)
		if e := c.Evidence[0]; e.Kind != Card || e.About != rank || e.Score != Right || e.Weight != Direct {
			t.Errorf("the reason is %+v", e)
		}
		// The next answer to the card takes the place of the first.
		w.now = w.now.Add(24 * time.Hour)
		send("review.done", 1, rank, map[string]any{"grade": "again"})
		if c = w.state(kim, rank, Met, 1); c.Evidence[0].Score != Wrong {
			t.Errorf("the reason is %+v", c.Evidence[0])
		}
		wrong := func(days int, want ...ref.Ref) {
			t.Helper()
			got, err := w.Wrong(w.ctx, kim, w.now.AddDate(0, 0, -days))
			w.ok(err)
			if !slices.Equal(got, want) {
				t.Errorf("in %d days %v were wrong, want %v", days, got, want)
			}
		}
		w.now = w.now.AddDate(0, 0, 3)
		wrong(2)
		wrong(4, rank)
		if _, err := w.Wrong(w.ctx, access.Viewer{}, w.now); errs.KindOf(err) != errs.SignIn {
			t.Errorf("a visitor gets %v", err)
		}
		send("review.deleted", 1, rank, nil)
		w.state(kim, rank, Fresh, 0)

		send("review.done", 2, ref.Ref{Kind: ref.Exercise, Key: "math/exr:both"}, map[string]any{"grade": "hard"})
		if c = w.state(kim, line, Met, 1); c.Evidence[0].Weight != Near || c.Evidence[0].Score != WithHint {
			t.Errorf("the reason from a check is %+v", c.Evidence[0])
		}
		send("review.done", 3, ref.Ref{Kind: ref.Concept, Key: "math/nothing"}, map[string]any{"grade": "good"})

		// The last one is first, and a concept has its name of today.
		send("review.done", 4, line, map[string]any{"grade": "again"})
		w.now = w.now.Add(time.Hour)
		w.done(kim, 9, "rank", "wrong", false, false)
		wrong(1, rank, line)
		w.renamed = true
		wrong(1, height, line)
	})
}

func TestPeers(t *testing.T) {
	each(t, func(w *world) {
		send := func(kind string, object ref.Ref, details map[string]any) {
			w.now = w.now.Add(24 * time.Hour)
			w.send(event.Event{Kind: kind, Actor: 9, Object: object, About: []ref.Ref{{Kind: ref.Exercise, Key: "math/exr:rank"}}, Author: kim.User, At: w.now}, details)
		}
		wrote := w.now
		proof, check := ref.Of(ref.Thread, id.At(wrote)), ref.Of(ref.Comment, id.At(wrote.Add(time.Hour)))
		for _, c := range []struct {
			verdict string
			version int
			hint    bool
			want    float64
		}{{"correct", 1, false, Right}, {"gap", 1, false, WithGap}, {"correct", 1, true, WithHint}, {"correct", 2, false, WithHint}, {"gap", 2, true, WithGap}} {
			send("proof.checked", proof, map[string]any{"verdict": c.verdict, "version": c.version, "hint": c.hint})
			if e := w.state(kim, rank, Practised, 1).Evidence[0]; e.Kind != Peer || e.Score != c.want || !e.At.Equal(wrote) {
				t.Errorf("%+v gives %+v", c, e)
			}
		}
		send("proof.checked", proof, map[string]any{"verdict": "wrong", "version": 2})
		w.state(kim, rank, Fresh, 0)
		send("proof.checked", proof, map[string]any{"verdict": "correct", "version": 1})
		send("proof.checked", proof, nil)
		w.state(kim, rank, Fresh, 0)

		send("check.confirmed", check, map[string]any{"confirmed": true})
		if e := w.state(kim, rank, Practised, 1).Evidence[0]; e.Kind != Peer || e.Score != InPart {
			t.Errorf("a check gives %+v", e)
		}
		send("check.confirmed", check, map[string]any{})
		w.state(kim, rank, Fresh, 0)
	})
}
