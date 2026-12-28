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
			want := Reading{Volume: ref.Ref{Kind: ref.Volume, Key: "math/L1"}, Read: read, All: 6}
			if next != "" {
				want.Next = section(next)
			}
			if len(list) != 1 || list[0] != want {
				t.Errorf("after %q: got %+v, want %+v", sections, list, want)
			}
		}
		check(1, "L1/01-lines/01-equations", "L1/01-lines")
		// The first one is the last that the person read.
		check(2, "L1/01-lines/works", "L1/01-lines/exercises", "L1/01-lines")
		check(2, "L1/01-lines/01-equations", "L1/01-lines", "L1/01-lines/exercises")
		check(1, "L1/front/preface", "L1/01-lines/works")
		check(1, "L1/01-lines/exercises", "L1/01-lines/02-meeting") // an old name
		check(1, "L1/01-lines/exercises", "L1/01-lines/02-meeting", "L1/01-lines/02-two-lines", "L1/nothing")
		check(6, "", "L1/01-lines/works", "L1/front/preface", "L1/01-lines", "L1/01-lines/01-equations", "L1/01-lines/02-two-lines", "L1/01-lines/exercises")

		if list, err := w.Reading(w.ctx, nil); err != nil || len(list) != 0 {
			t.Errorf("nothing gives %v, %v", list, err)
		}
	})
}
