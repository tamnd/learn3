package discuss

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// The book of the tests has one section and one exercise.
func (w *world) print(edition, text, exr string) {
	w.book = map[ref.Ref]Passage{
		section:  {Edition: edition, Lang: "en", Text: text, Sum: "sum of " + text},
		exercise: {Edition: edition, Lang: "en", Text: exr, Sum: "sum of " + exr},
	}
}

func editor(person id.ID) access.Viewer { return access.Viewer{User: person, Lang: "en", Editor: true} }

// report reports an error, one minute after the last text.
func (w *world) fault(person id.ID, about ref.Ref, quote, text string) Thread {
	w.t.Helper()
	w.now = w.now.Add(time.Minute)
	t, err := w.Report(w.t.Context(), as(person), Fault{About: about, Quote: quote, Text: text, Lang: "en"})
	w.ok(err)
	return t
}

// state returns the state of a report, and the edition with a change.
func (w *world) state(x id.ID) string {
	w.t.Helper()
	t, err := w.Get(w.t.Context(), as(thu), x)
	w.ok(err)
	return strings.TrimSpace(string(t.Error.State) + " " + t.Error.Changed)
}

func to(s State) Sorting { return Sorting{State: &s} }

func TestReport(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		w.print("1", "The rank of $A$ is 2.", "Find it.")
		r := w.fault(kim, section, " rank of\n$A$ ", "# The rank is **3**, see @exr:rank.\n\nCount the columns.")
		if e := r.Error; r.Kind != Erratum || r.Title != "The rank is **3**, see @exr:rank." || r.Author.Handle != "kim" || e == nil || e.State != Open || e.Edition != "1" || e.Lang != "en" || e.Quote != "rank of $A$" || e.QuoteHTML != `rank of <code class="tex">A</code>` || e.Changed != "" {
			t.Errorf("the report is %+v with %+v", r, r.Error)
		}
		x := w.fault(lan, exercise, "", "The answer is 7.")
		if x.Title != "" {
			t.Errorf("the title gives the solution away: %q", x.Title)
		}
		q := w.ask(kim, "Q", exercise)

		w.is(w.lists(thu, Query{}), "Q")
		w.is(w.lists(thu, Query{Errors: true, About: []ref.Ref{section}}), r.Title)
		w.is(w.lists(thu, Query{Both: true, By: kim}), "Q "+r.Title)
		near, err := w.Reports(ctx, as(thu), []ref.Ref{section, exercise}, 5)
		w.ok(err)
		if len(near) != 2 || near[0].ID != x.ID {
			t.Errorf("the reports about the things are %+v", near)
		}
		cards, err := w.Resolve(ctx, as(thu), []ref.Ref{ref.Of(ref.Thread, r.ID), ref.Of(ref.Thread, x.ID)})
		w.ok(err)
		if a, b := cards[ref.Of(ref.Thread, r.ID)].Title, cards[ref.Of(ref.Thread, x.ID)].Title; !strings.HasPrefix(a, "The rank is 3") || b != "Rank" {
			t.Errorf("the cards have the titles %q and %q", a, b)
		}
		card, text, err := w.Copy(ctx, ref.Of(ref.Thread, r.ID))
		w.ok(err)
		if !strings.HasPrefix(card.Title, "The rank is 3") || !strings.HasPrefix(text, "> rank of $A$\n\n# The rank") {
			t.Errorf("the copy is %+v with %q", card, text)
		}

		// People can write below it. There are no hints and no marks.
		c := w.say(minh, r.ID, 0, "Yes.", "")
		w.say(kim, r.ID, c.ID, "Good.", "")
		w.is(w.sees(thu, r.ID), "Yes.(Good.)")
		_, err = w.Say(ctx, as(lan), x.ID, Say{Text: "x", Gives: Hint})
		w.fails(errs.Invalid, err)
		w.fails(errs.NotFound, w.Mark(ctx, as(kim), r.ID, c.ID))

		change := "It is 3."
		_, err = w.Change(ctx, as(lan), r.ID, Change{Text: &change, Version: 1})
		w.fails(errs.Denied, err)
		title := "Another title"
		n, err := w.Change(ctx, as(kim), r.ID, Change{Title: &title, Text: &change, Version: 1})
		w.ok(err)
		if n.Title != "It is 3." || n.Version != 2 || n.Error.Quote == "" {
			t.Errorf("the changed report is %+v", n)
		}
		change = " "
		_, err = w.Change(ctx, as(kim), r.ID, Change{Text: &change, Version: 2})
		w.fails(errs.Invalid, err)
		list, err := w.Versions(ctx, as(thu), r.ID)
		w.ok(err)
		if len(list) != 2 || list[0].Title != "" || !strings.HasPrefix(list[0].Text, "# The rank") || list[1].Title != "" || list[1].Text != "It is 3." {
			t.Errorf("the versions are %+v", list)
		}

		for _, bad := range []Fault{
			{About: section, Text: " "},
			{About: section, Text: "x", Quote: strings.Repeat("a", MaxQuote+1)},
			{About: section, Text: strings.Repeat("a", MaxText+1)},
			{About: before, Text: "x"},
			{About: article, Text: "x"},
			{Text: "x"},
			{About: ref.Ref{Kind: ref.Exercise, Key: "math/exr:gone"}, Text: "x"},
		} {
			_, err := w.Report(ctx, as(kim), bad)
			w.fails(errs.Invalid, err)
		}
		_, err = w.Report(ctx, access.Viewer{}, Fault{About: section, Text: "x"})
		w.fails(errs.SignIn, err)
		_, err = w.Sort(ctx, editor(lan), q.ID, to(Fixed))
		w.fails(errs.NotFound, err)
	})
}

func TestSort(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		w.print("1", "Two and two are five.", "Find it.")
		r := w.fault(kim, section, "are five", "It is four.")
		_, err := w.Sort(ctx, as(kim), r.ID, to(Fixed))
		w.fails(errs.Denied, err)
		address := " https://github.com/tamnd/book/issues/12 "
		accepted := Accepted
		n, err := w.Sort(ctx, editor(lan), r.ID, Sorting{&accepted, &address})
		w.ok(err)
		if n.Error.State != Accepted || n.Error.Issue != "https://github.com/tamnd/book/issues/12" {
			t.Errorf("the report is %+v", n.Error)
		}
		w.is(w.lists(thu, Query{Errors: true, Open: true}), "It is four.")
		for _, bad := range []string{"http://example.org/1", "javascript:alert(1)", "https://me@example.org/", "https://example.org/" + strings.Repeat("a", 500), "12"} {
			_, err := w.Sort(ctx, editor(lan), r.ID, Sorting{Issue: &bad})
			w.fails(errs.Invalid, err)
		}
		_, err = w.Sort(ctx, editor(lan), r.ID, to("later"))
		w.fails(errs.Invalid, err)
		_, err = w.Sort(ctx, editor(lan), r.ID, to(Declined))
		w.ok(err)
		w.is(w.lists(thu, Query{Errors: true, Open: true}), "")
		w.is(w.lists(thu, Query{Errors: true}), "It is four.")
		near, err := w.Reports(ctx, as(thu), []ref.Ref{section}, 5)
		w.ok(err)
		w.is(titles(near), "")

		// A finished report does not follow the book. A report that is open again waits for a change of the text of that day.
		w.print("2", "Two and two are 5.", "Find it.")
		w.ok(w.Revise(ctx))
		w.is(w.state(r.ID), "declined")
		_, err = w.Sort(ctx, editor(lan), r.ID, to(Open))
		w.ok(err)
		w.ok(w.Revise(ctx))
		w.is(w.state(r.ID), "open")
		w.print("3", "Two and two are four.", "Find it.")
		w.ok(w.Revise(ctx))
		w.is(w.state(r.ID), "open 3")
		_, err = w.Sort(ctx, editor(lan), r.ID, to(Fixed))
		w.ok(err)
		w.is(w.state(r.ID), "fixed")
	})
}

func TestRevise(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		w.print("1", "Two and two are five. More.", "Find it.")
		words := w.fault(kim, section, "are five", "It is four.")
		whole := w.fault(kim, section, "", "A picture is not there.")
		task := w.fault(lan, exercise, "", "It has no solution.")
		gone := w.fault(lan, exercise, "", "Deleted.")
		w.ok(w.Delete(ctx, as(lan), gone.ID))
		all := func() string { return w.state(words.ID) + ", " + w.state(whole.ID) + ", " + w.state(task.ID) }
		w.ok(w.Revise(ctx))
		w.is(all(), "open, open, open")
		w.print("2", "Two and two are five. More words.", "Find it.")
		w.ok(w.Revise(ctx))
		w.is(all(), "open, open 2, open")

		_, err := w.Right(ctx, as(minh), whole.ID, true)
		w.fails(errs.Denied, err)
		_, err = w.Right(ctx, access.Viewer{}, whole.ID, true)
		w.fails(errs.Denied, err)
		_, err = w.Right(ctx, as(kim), words.ID, true) // nothing changed
		w.ok(err)
		_, err = w.Right(ctx, as(kim), whole.ID, false)
		w.ok(err)
		w.ok(w.Revise(ctx))
		w.is(all(), "open, open, open")

		// The exercise is not in the next edition.
		w.print("3", "Two and two are four. More words.", "")
		w.book[exercise] = Passage{Edition: "3"}
		w.ok(w.Revise(ctx))
		w.is(all(), "open 3, open 3, open 3")
		_, err = w.Right(ctx, as(kim), words.ID, true)
		w.ok(err)
		_, err = w.Right(ctx, editor(minh), whole.ID, true)
		w.ok(err)
		_, err = w.Right(ctx, as(lan), task.ID, false)
		w.ok(err)
		w.ok(w.Revise(ctx))
		w.is(all(), "fixed, fixed, open")

		// Without the book, nothing changes.
		w.book = nil
		w.ok(w.Revise(ctx))
		w.is(all(), "fixed, fixed, open")
	})
}

// The job goes through many reports in pages.
func TestReviseMany(t *testing.T) {
	each(t, func(w *world) {
		w.print("1", "Old.", "Old.")
		var last id.ID
		for i := range 450 {
			about := section
			if i%2 == 0 {
				about = exercise
			}
			last = w.fault(kim, about, "", "Wrong.").ID
		}
		w.print("2", "New.", "Old.")
		w.ok(w.Revise(w.t.Context()))
		n := map[string]int{}
		w.ok(w.d.Read(w.t.Context(), func(tx *db.Tx) error {
			for e, err := range tx.Rows[erratum](errata) {
				if err != nil {
					return err
				}
				n[e.Changed]++
			}
			return nil
		}))
		if n["2"] != 225 || n[""] != 225 || w.state(last) != "open 2" {
			t.Errorf("the changes are %v", n)
		}
	})
}

func TestReportEvents(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		var got []string
		bus := event.NewBus(w.d, nil)
		bus.On("test", []string{"thread.created", "thread.sorted", "thread.revised", "thread.deleted"}, func(_ context.Context, e event.Event) error {
			d, err := e.Decode[Details]()
			got = append(got, fmt.Sprintf("%s of %d by %d: %s %s %s level %d", e.Kind, e.Author, e.Actor, d.Kind, d.State, d.Edition, e.Level))
			return err
		})
		w.print("1", "Five.", "")
		r := w.fault(kim, section, "", "It is four.")
		_, err := w.Sort(ctx, editor(lan), r.ID, to(Accepted))
		w.ok(err)
		address := "https://example.org/1"
		_, err = w.Sort(ctx, editor(lan), r.ID, Sorting{Issue: &address})
		w.ok(err)
		w.print("2", "Four.", "")
		w.ok(w.Revise(ctx))
		w.ok(w.Revise(ctx))
		_, err = w.Right(ctx, as(kim), r.ID, true)
		w.ok(err)
		w.ok(w.Delete(ctx, as(kim), r.ID))
		w.ok(bus.Drain(ctx))
		want := []string{
			"thread.created of 1 by 1: erratum open  level 2",
			"thread.sorted of 1 by 2: erratum accepted  level 2",
			"thread.revised of 1 by 0: erratum accepted 2 level 2",
			"thread.sorted of 1 by 1: erratum fixed  level 2",
			"thread.deleted of 1 by 1: erratum   level 2",
		}
		if !slices.Equal(got, want) {
			t.Errorf("the events are\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
		w.empty()
	})
}

// A report that is gone or hidden has no words of its author, and the comments below it stay.
func TestReportGone(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		w.print("1", "Two and two are five.", "Find it.")
		r := w.fault(kim, section, "are five", "It is four.")
		c := w.say(lan, r.ID, 0, "Yes.", "")
		w.ok(w.d.Write(ctx, func(tx *db.Tx) error { return w.Hide(tx, ref.Of(ref.Thread, r.ID), true) }))
		look := func(person id.ID) string {
			n, err := w.Get(ctx, as(person), r.ID)
			w.ok(err)
			return n.Text + "|" + n.Error.Quote
		}
		w.is(look(kim), "It is four.|are five")
		w.is(look(thu), "|")
		w.is(w.lists(thu, Query{Errors: true}), "")
		w.ok(w.d.Write(ctx, func(tx *db.Tx) error { return w.Hide(tx, ref.Of(ref.Thread, r.ID), false) }))
		second := w.fault(kim, exercise, "", "No rank.")
		if all := w.export(kim); !strings.Contains(all, "are five") || !strings.Contains(all, "No rank.") || !strings.Contains(all, `"state"`) {
			t.Errorf("the export is %s", all)
		}
		w.ok(w.d.Write(ctx, func(tx *db.Tx) error { return w.Erase(tx, kim) }))
		_, err := w.Get(ctx, as(thu), second.ID)
		w.fails(errs.NotFound, err)
		w.is(look(thu), "|")
		_, err = w.Sort(ctx, editor(lan), r.ID, to(Fixed))
		w.fails(errs.NotFound, err)
		w.is(w.sees(thu, r.ID), "Yes.")
		w.ok(w.DeleteComment(ctx, as(lan), c.ID))
		w.empty()
	})
}

func TestCaption(t *testing.T) {
	long := strings.Repeat("word ", 30)
	for body, want := range map[string]string{
		"One.\nTwo.":                    "One.",
		"\n\n> - The **sign** is wrong": "The **sign** is wrong",
		"$$\nx\n$$":                     "x",
		"::: proof\nNo.\n:::":           "No.",
		long:                            strings.TrimSpace(strings.Repeat("word ", 20)) + "…",
		"In $" + long + "$ it":          "In…",
		"$" + long + "$":                "",
		`Costs \$5 ` + long:             `Costs \$5 ` + strings.TrimSpace(strings.Repeat("word ", 18)) + "…",
	} {
		if got := caption(section, body); got != want {
			t.Errorf("the title of %q is %q, want %q", body, got, want)
		}
	}
	if got := caption(exercise, "It is 7."); got != "" {
		t.Errorf("the title is %q", got)
	}
}

// A program without books has no reports.
func TestNoReports(t *testing.T) {
	each(t, func(w *world) {
		s, err := New(w.d, Options{People: w.crowd})
		w.ok(err)
		_, err = s.Report(w.t.Context(), as(kim), Fault{About: section, Text: "x"})
		w.fails(errs.Off, err)
		if len(s.Jobs()) != 0 || len(w.Jobs()) != 1 {
			t.Error("the job is there without the books")
		}
		near, err := s.Reports(w.t.Context(), as(kim), []ref.Ref{section}, 5)
		if err != nil || near != nil {
			t.Errorf("the reports are %v, %v", near, err)
		}
	})
}
