package note

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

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

func TestUnderstood(t *testing.T) {
	each(t, func(w *world) {
		understand := func(text string) Note {
			t.Helper()
			n, err := w.Understand(w.ctx, kim, kernel, text)
			if err != nil {
				t.Fatal(err)
			}
			return n
		}
		stored := func(want ...string) {
			t.Helper()
			list, err := w.Understood(w.ctx, kim, nobody, kernel)
			var got []string
			for _, n := range list {
				got = append(got, n.Text)
			}
			if err != nil || !slices.Equal(got, want) {
				t.Errorf("the person understood %q, %v, want %q", got, err, want)
			}
		}
		stored()
		first := understand("It goes to zero.")
		if first.Kind != Understood || first.Title != "Kernel" || first.Place.Ref != kernel {
			t.Errorf("the note is %+v", first)
		}

		// A second text changes the same note, and the notes of the page do not have it.
		w.at(Place{Ref: kernel}, "", "A note.")
		if n := understand("The map sends it to zero."); n.ID != first.ID || n.Version != 2 {
			t.Errorf("the second text made %+v", n)
		}
		stored("The map sends it to zero.")
		if on, err := w.On(w.ctx, kim, []ref.Ref{kernel}); err != nil || titles(on) != "Kernel" || on[0].Text != "A note." {
			t.Errorf("the page has %+v, %v", on, err)
		}
		if list, err := w.Understood(w.ctx, lan, kernel); err != nil || len(list) != 0 {
			t.Errorf("another person sees %+v, %v", list, err)
		}

		long := strings.Repeat("ế", MaxSentence)
		understand(long)
		for _, d := range []Draft{
			{Kind: Understood, Text: long + "x", Place: &Place{Ref: kernel}},
			{Kind: Understood, Text: " ", Place: &Place{Ref: kernel}},
			{Kind: Understood, Text: "No place."},
			{Kind: Margin, Text: "x", Place: &Place{Ref: kernel}},
		} {
			_, err := w.Create(w.ctx, kim, d)
			w.kind(err, errs.Invalid)
		}
		_, err := w.Understand(w.ctx, kim, kernel, long+"x")
		w.kind(err, errs.Invalid)
		_, err = w.Understand(w.ctx, access.Viewer{}, kernel, "x")
		w.kind(err, errs.SignIn)

		// No text takes the note away, and a new text begins again.
		understand("")
		stored()
		understand("Again.")
		stored("Again.")
	})
}

// The lists of one kind and of some things, the numbers of them, and all sentences with their texts.
func TestFind(t *testing.T) {
	each(t, func(w *world) {
		finds := func(f Filter, want string) {
			t.Helper()
			l, err := w.Find(w.ctx, kim, f, 0)
			if err != nil || titles(l.Notes) != want {
				t.Errorf("%+v finds %q, %v, want %q", f, titles(l.Notes), err, want)
			}
		}
		w.create("Plan", "")
		w.at(Place{Ref: kernel}, "About it", "x")
		if _, err := w.Understand(w.ctx, kim, kernel, "It goes to **zero**."); err != nil {
			t.Fatal(err)
		}
		bin := w.create("Old", "")
		if err := w.Delete(w.ctx, kim, bin.ID); err != nil {
			t.Fatal(err)
		}
		finds(Filter{}, "Kernel, About it, Plan")
		finds(Filter{Kinds: []Kind{Understood}}, "Kernel")
		finds(Filter{Kinds: []Kind{Page, Log}}, "About it, Plan")
		finds(Filter{About: []ref.Ref{kernel}}, "Kernel, About it")
		finds(Filter{About: []ref.Ref{kernel}, Kinds: []Kind{Page}}, "About it")
		finds(Filter{About: []ref.Ref{}}, "")

		counts, err := w.Counts(w.ctx, kim)
		if want := []Count{{Page, ref.Ref{}, 1}, {Page, kernel, 1}, {Understood, kernel, 1}}; err != nil || !slices.Equal(counts, want) {
			t.Errorf("the numbers are %+v, %v", counts, err)
		}
		if counts, err = w.Counts(w.ctx, lan); err != nil || len(counts) != 0 {
			t.Errorf("another person has %+v, %v", counts, err)
		}

		list, err := w.Sentences(w.ctx, kim)
		if err != nil || len(list) != 1 || list[0].Text != "It goes to **zero**." || list[0].Place.Ref != kernel {
			t.Errorf("the sentences are %+v, %v", list, err)
		}
		if list, err = w.Sentences(w.ctx, lan); err != nil || len(list) != 0 {
			t.Errorf("another person has %+v, %v", list, err)
		}
		_, err = w.Counts(w.ctx, access.Viewer{})
		w.kind(err, errs.SignIn)
		_, err = w.Sentences(w.ctx, access.Viewer{})
		w.kind(err, errs.SignIn)
	})
}

func TestReaders(t *testing.T) {
	each(t, func(w *world) {
		lent := false
		w.opt.Lent = func(context.Context, ref.Ref) (bool, error) { return lent, nil }
		n := w.create("Rank", "")
		reads := func(want Readers) {
			t.Helper()
			if got, err := w.Readers(w.ctx, kim, n.ID); err != nil || got != want {
				t.Errorf("the readers are %+v, %v, want %+v", got, err, want)
			}
		}
		reads(Readers{})
		w.share(n, time.Time{})
		lent = true
		reads(Readers{Links: 1, Lent: true})
		_, err := w.Readers(w.ctx, lan, n.ID)
		w.kind(err, errs.NotFound)
		if err := w.Delete(w.ctx, kim, n.ID); err != nil {
			t.Fatal(err)
		}
		reads(Readers{})
	})
}
