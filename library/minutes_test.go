package library

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/library/pack"
)

func TestReadingTime(t *testing.T) {
	for text, want := range map[string]time.Duration{
		"":                        0,
		"one two three":           3 * aWord,
		"<p>one <em>two</em></p>": 2 * aWord,
		"<p>if <math><mi>x</mi><mo>=</mo></math> then</p>":                                                            3 * aWord,
		`<div class="display"><math display="block"><mi>x</mi></math><span class="number">(1)</span></div><p>one</p>`: aFormula + 3*aWord,
		"one <": aWord,
	} {
		if got := readingTime(text); got != want {
			t.Errorf("%q takes %v, want %v", text, got, want)
		}
	}
}

func TestMinutes(t *testing.T) {
	each(t, func(w *world) {
		w.add(w.small("2027.01.01", "Two lines", "Two lines "+strings.Repeat("word ", 900)))
		e := w.now()
		first, err := w.Minutes(w.ctx, e, "L1")
		w.ok(err)
		if first["L1/01-lines/01-equations"] != 1 || first["L1/01-lines/works"] != 1 || first["L1/01-lines/02-two-lines"] < 5 {
			t.Errorf("the minutes are %v", first)
		}
		if again, err := w.Minutes(w.ctx, e, "L1"); err != nil || !maps.Equal(again, first) {
			t.Errorf("the second time the minutes are %v, %v", again, err)
		}
		if _, err := w.Minutes(w.ctx, e, "L9"); errs.KindOf(err) != errs.NotFound {
			t.Errorf("a volume that does not exist gives %v", err)
		}
		var steps []string
		for i := range e.Volume("L1").Chapters {
			for _, s := range Steps(&e.Volume("L1").Chapters[i]) {
				steps = append(steps, s.Number)
			}
		}
		if !slices.Equal(steps, []string{"1.1", "1.2"}) {
			t.Errorf("the steps are %q", steps)
		}
	})
}

func TestOutside(t *testing.T) {
	volume := func(code string, sections ...string) pack.Volume {
		v := pack.Volume{Code: code, Chapters: []pack.Chapter{{}}}
		for _, s := range sections {
			v.Chapters[0].Sections = append(v.Chapters[0].Sections, pack.Section{Path: code + "/" + s})
		}
		return v
	}
	e := &Edition{Volumes: []pack.Volume{volume("A1", "one", "two"), volume("A2", "one", "two")}}
	if err := e.index([]pack.Concept{
		{ID: "set", Home: "A1/one"},
		{ID: "map", Home: "A1/two", Needs: []string{"set"}},
		{ID: "late", Home: "A2/two", Needs: []string{"set", "group"}},
		{ID: "group", Home: "A2/one", Needs: []string{"map", "set", "nowhere"}},
		{ID: "nowhere", Needs: []string{"group", "map"}}, // no section defines it
	}); err == nil {
		t.Fatal("a circle in the needs must give an error")
	}
	if err := e.index([]pack.Concept{
		{ID: "set", Home: "A1/one"},
		{ID: "map", Home: "A1/two", Needs: []string{"set"}},
		{ID: "late", Home: "A2/two", Needs: []string{"set", "group"}},
		{ID: "group", Home: "A2/one", Needs: []string{"map", "set", "nowhere"}},
		{ID: "nowhere"},
	}); err != nil {
		t.Fatal(err)
	}
	if got := e.Outside("A1"); len(got) != 0 {
		t.Errorf("the first volume needs %q", got)
	}
	if got := e.Outside("A2"); !slices.Equal(got, []string{"map", "set"}) {
		t.Errorf("the second volume needs %q", got)
	}
}
