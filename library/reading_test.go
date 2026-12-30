package library

import (
	"testing"

	"github.com/tamnd/learn3/ref"
)

func TestReading(t *testing.T) {
	each(t, func(w *world) {
		w.add(w.small("2027.01.01"))
		section := func(path string) ref.Ref { return ref.Ref{Kind: ref.Section, Key: "math/" + path} }
		check := func(read int, next string, sections ...string) {
			t.Helper()
			var refs []ref.Ref
			for _, path := range sections {
				refs = append(refs, section(path))
			}
			list, err := w.Reading(w.ctx, refs)
			w.ok(err)
			want := Reading{Volume: ref.Ref{Kind: ref.Volume, Key: "math/L1"}, Read: read, All: 2}
			if next != "" {
				want.Next = section(next)
			}
			if len(list) != 1 || list[0] != want {
				t.Errorf("after %q: got %+v, want %+v", sections, list, want)
			}
		}
		// Only the two numbered sections count, but each page can be the last one.
		check(0, "L1/01-lines/01-equations", "L1/01-lines")
		check(0, "L1/01-lines/01-equations", "L1/01-lines/works")
		check(1, "L1/01-lines/02-two-lines", "L1/01-lines/01-equations", "L1/front/preface")
		check(1, "L1/01-lines/02-two-lines", "L1/01-lines/exercises", "L1/01-lines/01-equations")
		check(1, "L1/01-lines/01-equations", "L1/01-lines/02-meeting") // an old name
		check(1, "L1/01-lines/01-equations", "L1/01-lines/02-two-lines", "L1/nothing")
		check(2, "", "L1/01-lines/02-two-lines", "L1/01-lines/01-equations")

		if list, err := w.Reading(w.ctx, nil); err != nil || len(list) != 0 {
			t.Errorf("nothing gives %v, %v", list, err)
		}
	})
}
