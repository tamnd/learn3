package library

import (
	"slices"
	"testing"

	"github.com/tamnd/learn3/errs"
)

func TestTies(t *testing.T) {
	each(t, func(w *world) {
		w.add(w.small("2027.01.01"))
		ties := func(label string) (list []string) {
			t.Helper()
			e, err := w.Current(w.ctx, "math")
			w.ok(err)
			found, err := w.Ties(w.ctx, e, label)
			w.ok(err)
			for _, x := range found {
				name := x.Concept
				if x.Direct {
					name += " direct"
				}
				list = append(list, name)
			}
			return list
		}
		check := func(label string, want ...string) {
			t.Helper()
			if got := ties(label); !slices.Equal(got, want) {
				t.Errorf("%s: got %q, want %q", label, got, want)
			}
		}
		check("exr:meet", "determinant direct")
		check("exr:three-lines", "line direct")
		check("chk:parallel", "determinant") // its own section defines it

		// Nothing names a concept for the exercises now. The statement gives one of them, and the word "lines" gives the other one.
		w.add(w.small("2027.01.02", `"concepts": ["determinant"], `, "", `, "concept:line"]`, "]"))
		check("exr:meet", "determinant")
		check("exr:three-lines", "line", "determinant")

		// Without the statement, the words are left.
		w.add(w.small("2027.01.03", `"concepts": ["determinant"], `, "", `"uses": ["thm:one-point"]}`, `"uses": []}`, `"uses": ["thm:one-point", "concept:line"]`, `"uses": []`))
		check("exr:meet")
		check("exr:three-lines", "line")

		e, err := w.Current(w.ctx, "math")
		w.ok(err)
		if _, err := w.Ties(w.ctx, e, "exr:nothing"); errs.KindOf(err) != errs.NotFound {
			t.Errorf("an exercise that is not there gives %v", err)
		}
	})
}

func TestInWords(t *testing.T) {
	for text, want := range map[string]string{
		"": "",
		"<p>A <em>half-open</em> line<math><mi>rank</mi></math></p>": " a half open line ",
		"Đường thẳng": " đường thẳng ",
	} {
		if got := inWords(text); got != want {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
}
