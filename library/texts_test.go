package library

import (
	"slices"
	"strings"
	"testing"
)

func TestTexts(t *testing.T) {
	each(t, func(w *world) {
		w.add(w.small("2026.12.27"))
		e, err := w.Current(w.ctx, "math")
		w.ok(err)
		texts := map[string]string{}
		var refs []string
		list, next, err := w.Texts(w.ctx, e, 0)
		w.ok(err)
		if next != 0 {
			t.Errorf("a small book goes on at %d", next)
		}
		for _, x := range list {
			key := x.Lang + " " + x.Ref.String()
			if _, ok := texts[key]; ok {
				t.Errorf("%s is there twice", key)
			}
			texts[key] = x.Title + "|" + x.Body
			if x.Lang == "en" {
				refs = append(refs, x.Ref.String())
			}
		}
		for key, want := range map[string]string{
			"en stmt:math/thm:one-point":       "Two lines meet in one point|The lines $ax + by = c$ and $dx + ey = f$ have exactly one common point if and only if the determinant $ae - bd$ is not zero.",
			"en exercise:math/exr:meet":        "Find the point|Find the common point of $x + 2y = 4$ and $3x - y = 5$.",
			"en exercise:math/exr:three-lines": "|Three lines are given.\nWhen do they have one common point?\nWrite the condition with Theorem 1.2.",
		} {
			if texts[key] != want {
				t.Errorf("%s\ngot  %q\nwant %q", key, texts[key], want)
			}
		}
		section := texts["en section:math/L1/01-lines/02-two-lines"]
		for _, s := range []string{"Two lines that meet.", "Proof. Multiply", `$(ae - bd)\,x = ce - bf,$`, "det := a*e - b*d", "$|ae - bd| < 10^{-12}$"} {
			if !strings.Contains(section, s) {
				t.Errorf("the section has no %q: %q", s, section)
			}
		}
		for _, s := range []string{"Theorem 1.2 (", "l3-item", "exactly one common point", "<"} {
			if strings.Contains(strings.ReplaceAll(section, "$|ae - bd| < 10^{-12}$", ""), s) {
				t.Errorf("the section has %q: %q", s, section)
			}
		}
		if i := slices.Index(refs, "section:math/L1/01-lines/02-two-lines"); i < 0 || i > slices.Index(refs, "section:math/L1/01-lines/exercises") {
			t.Errorf("the order is %q", refs)
		}
		// A section without a number has a title in the book, but not in the search.
		if s := e.sections["L1/01-lines/exercises"].Section; !strings.HasPrefix(texts["en section:math/L1/01-lines/exercises"], "|") || len(s.Title) == 0 {
			t.Errorf("the title of the exercises is %v, and the text %q", s.Title, texts["en section:math/L1/01-lines/exercises"])
		}
		if _, ok := texts["vi exercise:math/exr:meet"]; ok {
			t.Error("a page without a translation is there twice")
		}
		for key, text := range texts {
			if strings.Contains(text, "7x = 14") {
				t.Errorf("%s has a solution: %q", key, text)
			}
		}
	})
}
