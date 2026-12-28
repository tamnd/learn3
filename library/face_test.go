package library

import (
	"slices"
	"strings"
	"testing"

	"github.com/tamnd/learn3/ref"
)

func TestFaces(t *testing.T) {
	each(t, func(w *world) {
		w.add(w.small("2027.01.01"))
		refs := func(list ...string) (out []ref.Ref) {
			for _, s := range list {
				r, err := ref.Parse(s)
				w.ok(err)
				out = append(out, r)
			}
			return out
		}
		check, theorem, line, determinant := "exercise:math/chk:parallel", "stmt:math/thm:one-point", "concept:math/line", "concept:math/determinant"

		list, err := w.Questions(w.ctx, w.now(), "L1/01-lines/02-two-lines")
		w.ok(err)
		if !slices.Equal(list, refs(check, determinant, theorem)) {
			t.Errorf("the section has the questions %v", list)
		}
		if list, err = w.Questions(w.ctx, w.now(), "L1/01-lines/exercises"); err != nil || len(list) != 0 {
			t.Errorf("the exercises give the questions %v, %v", list, err)
		}

		// A concept without a place or without a definition in its section, an exercise, a definition and a thing that is not there have no question.
		all := refs(check, theorem, line, determinant, "stmt:math/thm:lines-meet", "concept:math/plane", "exercise:math/exr:meet", "stmt:math/def:line", "concept:math/nothing")
		faces, err := w.Faces(w.ctx, "vi", all...)
		w.ok(err)
		if len(faces) != 4 {
			t.Errorf("there are %d faces", len(faces))
		}
		for s, want := range map[string][3]string{
			check:                      {"have a common point?", "No. Two times", "en"},
			theorem:                    {"<p><strong>Two lines meet in one point</strong></p>", "have exactly one common point", "en"},
			"stmt:math/thm:lines-meet": {"<p><strong>Two lines meet in one point</strong></p>", "have exactly one common point", "en"},
			line:                       {"<p><strong>đường thẳng</strong></p>", "", "vi"},
		} {
			f := faces[refs(s)[0]]
			if !strings.Contains(f.Front, want[0]) || !strings.Contains(f.Back, want[1]) || f.Lang != want[2] || f.Back == "" {
				t.Errorf("%s has the face %+v", s, f)
			}
			if strings.Contains(f.Front+f.Back, ` id="`) || strings.Contains(f.Back, `href="#`) {
				t.Errorf("%s has a name of a place: %s", s, f.Back)
			}
		}
		if f := faces[refs("stmt:math/thm:lines-meet")[0]]; f.Ref.String() != theorem || !strings.HasSuffix(f.URL, "/math/L1/01-lines/02-two-lines#thm:one-point") {
			t.Errorf("the old name leads to %v at %s", f.Ref, f.URL)
		}
	})
}
