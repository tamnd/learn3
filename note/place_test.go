package note

import (
	"context"
	"strings"
	"testing"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/ref"
)

var (
	kernel = ref.Ref{Kind: ref.Concept, Key: "math/kernel"}
	nobody = ref.Ref{Kind: ref.Concept, Key: "math/nothing"}
	image  = ref.Ref{Kind: ref.Concept, Key: "math/null-space"} // the old name of the kernel
)

func (w *world) at(p Place, title, text string) Note {
	w.t.Helper()
	n, err := w.Create(w.ctx, kim, Draft{Title: title, Text: text, Place: &p})
	if err != nil {
		w.t.Fatal(err)
	}
	return n
}

func TestPlace(t *testing.T) {
	each(t, func(w *world) {
		words := Place{Ref: kernel, Quote: "the set of all $x$ with $Ax = 0$", Before: "It is ", After: ".", Lang: "en"}
		n := w.at(words, "", "Two [[rank]] words.")
		if n.Kind != Margin || n.Title != "Kernel" || n.Name != "margin-kernel" || n.Place == nil || *n.Place != words {
			t.Errorf("the note is %+v", n)
		}
		if again := w.at(words, "", ""); again.Name != "margin-kernel-2" || !strings.HasPrefix(again.Start, "the set of all ") {
			t.Errorf("the note without a text is %+v", again)
		}
		// The name of the concept still leads to the concept.
		html, err := w.Preview(w.ctx, kim, doc.View{}, "[[kernel]]")
		if err != nil || !strings.Contains(html, "/math/concept/kernel") {
			t.Errorf("the link is %s, %v", html, err)
		}
		if own := w.at(Place{Ref: kernel}, "My kernel", "Zero."); own.Kind != Page || own.Name != "my-kernel" || own.Place.Ref != kernel {
			t.Errorf("the note with its own title is %+v", own)
		}

		// A new text leaves the title. A new title makes a note as the others.
		saved := w.save(n, 1, "Three words.")
		if saved.Kind != Margin || saved.Place == nil || saved.Place.Quote != words.Quote {
			t.Errorf("after a save the note is %+v", saved)
		}
		title := "Zeros"
		saved, err = w.Save(w.ctx, kim, n.ID, Save{Version: saved.Version, Title: &title})
		if err != nil || saved.Kind != Page || saved.Name != "zeros" || saved.Place == nil {
			t.Errorf("with a new title the note is %+v, %v", saved, err)
		}

		if err := w.Finish(w.ctx, kim, doc.View{}, &saved); err != nil {
			t.Fatal(err)
		}
		if p := saved.Place; p.Title != "Kernel" || p.URL != "/math/concept/kernel" || !strings.HasPrefix(p.HTML, "the set of all ") {
			t.Errorf("the place is %+v", p)
		}

		for _, p := range []Place{{Ref: nobody}, {Ref: kernel, Quote: strings.Repeat("a", MaxQuote+1)}, {Ref: kernel, Before: strings.Repeat("a", 101)}, {Ref: kernel, Quote: "a\x00"}} {
			_, err := w.Create(w.ctx, kim, Draft{Place: &p})
			w.kind(err, errs.Invalid)
		}
		_, err = w.At(w.ctx, kim, nobody)
		w.kind(err, errs.Invalid)
		if p, err := w.At(w.ctx, kim, kernel); err != nil || p.Title != "Kernel" {
			t.Errorf("the place is %+v, %v", p, err)
		}
	})
}

func TestNotesOnAPage(t *testing.T) {
	each(t, func(w *world) {
		// The library gave the kernel a new name after the first note.
		w.opt.Names = func(_ context.Context, refs ...ref.Ref) (map[ref.Ref]ref.Ref, error) {
			out := map[ref.Ref]ref.Ref{}
			for _, r := range refs {
				if out[r] = r; r == kernel {
					out[image] = r
				}
			}
			return out, nil
		}
		cards := w.opt.Cards
		w.opt.Cards = func(_ context.Context, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
			return map[ref.Ref]ref.Card{refs[0]: {Ref: refs[0], Title: "null space"}}, nil
		}
		w.at(Place{Ref: image, Quote: "old"}, "", "First.")
		w.opt.Cards = cards
		gone := w.at(Place{Ref: kernel}, "", "Second.")
		w.at(Place{Ref: kernel, Quote: "new"}, "", "Third.")
		w.create("Rank", "No place.")

		on := func(v access.Viewer, want string, things ...ref.Ref) {
			t.Helper()
			notes, err := w.On(w.ctx, v, things)
			var got []string
			for _, n := range notes {
				got = append(got, n.Text)
				if n.Place.Ref != kernel {
					t.Errorf("the place of %q is %s", n.Text, n.Place.Ref)
				}
			}
			if err != nil || strings.Join(got, " ") != want {
				t.Errorf("the notes are %q, %v, want %q", got, err, want)
			}
		}
		on(kim, "First. Second. Third.", nobody, kernel)
		on(kim, "", nobody)
		on(kim, "")
		on(lan, "", kernel)
		on(access.Viewer{}, "", kernel)
		if err := w.Delete(w.ctx, kim, gone.ID); err != nil {
			t.Fatal(err)
		}
		on(kim, "First. Third.", kernel)

		l, err := w.About(w.ctx, kim, kernel, 0)
		if err != nil || titles(l.Notes) != "Kernel, Null space" {
			t.Errorf("the notes about it are %s, %v", titles(l.Notes), err)
		}
		if back, err := w.Restore(w.ctx, kim, gone.ID); err != nil || back.Kind != Margin || back.Name != "margin-kernel" {
			t.Errorf("out of the bin the note is %+v, %v", back, err)
		}
	})
}

// A quote is safe HTML, also when it is not one that the script made.
func TestQuote(t *testing.T) {
	s := &Service{}
	for quote, want := range map[string]string{
		"a < b":               "a &lt; b",
		"$x < 1$ and more":    `<code class="tex">x &lt; 1</code> and more`,
		`5\$ and \\ and $\$$`: `5$ and \ and <code class="tex">\$</code>`,
		"<b>$$</b>":           "&lt;b&gt;&lt;/b&gt;",
		"a $x":                `a <code class="tex">x</code>`,
		`a\`:                  `a\`,
	} {
		if got := s.quote(quote); got != want {
			t.Errorf("%q gives %q, want %q", quote, got, want)
		}
	}
}
