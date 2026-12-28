package note

import (
	"testing"

	"github.com/tamnd/learn3/errs"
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
