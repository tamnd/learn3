package note

import (
	"slices"
	"testing"

	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
)

func TestExtract(t *testing.T) {
	each(t, func(w *world) {
		w.create("Other", "x")
		n := w.create("On rank", "The [[kernel]] as in [[Other|my map]] and [[nothing yet]].\n\n::: card\nWhat?\n---\nThat.\n:::\n")
		copied := func(n Note) Extract {
			w.t.Helper()
			c, err := w.Extract(w.ctx, kim, n.ID)
			if err != nil {
				w.t.Fatal(err)
			}
			return c
		}
		if c := copied(n); c != (Extract{Title: "On rank", Text: "The [[kernel]] as in my map and nothing yet."}) {
			w.t.Errorf("the extract is %+v", c)
		}
		if c := copied(w.at(Place{Ref: kernel, Quote: "all *x* with $a_1x = 0$", Lang: "en"}, "", "Two words.")); c != (Extract{Text: "> all \\*x\\* with $a_1x = 0$\n\nTwo words.", About: kernel}) {
			w.t.Errorf("the extract of a note on a place is %+v", c)
		}
		day, err := w.Day(w.ctx, kim, "2027-03-01")
		if err != nil {
			w.t.Fatal(err)
		}
		if c := copied(day); c.Title != "" || c.Text != "" {
			w.t.Errorf("the extract of a day is %+v", c)
		}
		_, err = w.Extract(w.ctx, lan, n.ID)
		w.kind(err, errs.NotFound)
	})
}

func TestQuoteMarkdown(t *testing.T) {
	for in, want := range map[string]string{
		"a_b $a_b$ *c* [d]": `a\_b $a_b$ \*c\* \[d\]`,
		`costs \$5 and \\`:  `costs \$5 and \\`,
		"- not a list":      `\- not a list`,
	} {
		if got := markdown(in); got != want {
			t.Errorf("%q gives %q", in, got)
		}
	}
}

func TestCards(t *testing.T) {
	each(t, func(w *world) {
		n := w.create("On rank", "Text.\n\n::: card\nWhat?\n---\nThat.\n:::\n\n::: card\nNot ready\n:::\n\n::: card\nAnd?\n\n---\n\nThis.\n:::\n")
		count := func(person, note id.ID, want ...string) {
			w.t.Helper()
			list, err := w.Cards(w.ctx, person, note)
			if err != nil {
				w.t.Fatal(err)
			}
			var got []string
			for _, b := range list {
				front, back := b.Sides()
				got = append(got, front+" "+back)
			}
			if !slices.Equal(got, want) {
				w.t.Errorf("the cards are %q, want %q", got, want)
			}
		}
		count(kim.User, n.ID, "What? That.", "And? This.")
		count(lan.User, n.ID)
		if err := w.Delete(w.ctx, kim, n.ID); err != nil {
			w.t.Fatal(err)
		}
		count(kim.User, n.ID)
	})
}
