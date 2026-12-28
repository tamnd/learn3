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
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

const proofText = "Let $A$ be a matrix.\n\n1. It has two rows.\n2. They are not equal.\n\nSo the rank is 2."

// submit gives a proof with four steps to the readers. The number is the one of the attempt.
func (w *world) submit(person, attempt id.ID, hint bool) Thread {
	w.t.Helper()
	w.now = w.now.Add(time.Minute)
	if w.work == nil {
		w.work = map[id.ID]Attempt{}
	}
	w.work[attempt] = Attempt{Exercise: exercise, Text: proofText, Hint: hint}
	t, err := w.Submit(w.t.Context(), as(person), Submission{Attempt: attempt, Tried: "Look at the end."})
	w.ok(err)
	return t
}

// checks writes the check of a person, or changes it.
func (w *world) checks(person, x id.ID, verdict Verdict, text string, remarks ...Remark) Comment {
	w.t.Helper()
	w.now = w.now.Add(time.Minute)
	t, err := w.Get(w.t.Context(), as(person), x)
	w.ok(err)
	n := Checking{Verdict: verdict, Text: text, Remarks: remarks, Proof: t.Proof.Version}
	mine, err := w.MyCheck(w.t.Context(), as(person), x)
	w.ok(err)
	if mine != nil {
		n.Version = mine.Version
	}
	c, err := w.Check(w.t.Context(), as(person), x, n)
	w.ok(err)
	return c
}

// stands returns the stage and the verdict of a proof, and the people with a confirmed check.
func (w *world) stands(x id.ID) string {
	w.t.Helper()
	talk, err := w.Talk(w.t.Context(), as(thu), x, 1)
	w.ok(err)
	p := talk.Thread.Proof
	out := string(p.Stage)
	if p.Verdict != "" {
		out += " " + string(p.Verdict)
	}
	for _, a := range talk.Answers {
		if a.Check != nil && a.Check.Confirmed {
			out += " " + a.Author.Handle
		}
	}
	return out
}

// counted returns the tally of a proof as text: the version, the stage, the verdict, and the readers on both sides.
func (w *world) counted(x id.ID) string {
	w.t.Helper()
	t, err := w.Tally(w.t.Context(), x)
	w.ok(err)
	out := fmt.Sprint(t.Version, " ", t.Stage, " ", t.Verdict)
	if t.Agreed {
		out += " agreed"
	}
	names := map[id.ID]string{}
	for handle, i := range w.names {
		names[i] = handle
	}
	with, against := t.Sides()
	for _, side := range [][]Vote{with, against} {
		out += " |"
		for _, v := range side {
			out += " " + names[v.Person]
		}
	}
	return out
}

func TestSubmit(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		p := w.submit(kim, 70, true)
		if p.Kind != Proof || p.Title != "" || p.About != exercise || p.Text != proofText || p.Tried == "" || p.Proof == nil || p.Proof.Stage != Waiting || !p.Proof.Hint || p.Proof.Version != 1 {
			t.Fatalf("the proof is %+v with %+v", p, p.Proof)
		}
		w.ok(w.Finish(access.With(ctx, as(lan)), doc.View{}, []*Thread{&p}))
		if len(p.Proof.Steps) != 4 || !strings.Contains(p.Proof.Steps[2], `<ol start="2">`) || strings.Contains(p.HTML, "<!--") || p.HTML != strings.Join(p.Proof.Steps, "") {
			t.Errorf("the steps are %q, and the text is %q", p.Proof.Steps, p.HTML)
		}
		x, err := w.Submitted(ctx, as(kim), 70)
		w.ok(err)
		y, err := w.Submitted(ctx, as(lan), 70)
		w.ok(err)
		if x != p.ID || y != 0 {
			t.Errorf("the proof of the attempt is %s for its author and %s for another person", x, y)
		}

		_, err = w.Submit(ctx, as(kim), Submission{Attempt: 70})
		w.fails(errs.Conflict, err)
		_, err = w.Submit(ctx, as(kim), Submission{Attempt: 71})
		w.fails(errs.NotFound, err)
		_, err = w.Submit(ctx, access.Viewer{}, Submission{Attempt: 70})
		w.fails(errs.SignIn, err)
		w.work[72] = Attempt{Exercise: exercise, Text: " "}
		_, err = w.Submit(ctx, as(kim), Submission{Attempt: 72})
		w.fails(errs.Invalid, err)

		// It is not a question.
		w.is(w.lists(thu, Query{}), "")
		for _, c := range []struct {
			q    Query
			want int
		}{{Query{Proofs: true}, 1}, {Query{Proofs: true, Open: true}, 1}, {Query{All: true, By: kim}, 1}, {Query{Errors: true}, 0}} {
			l, err := w.List(ctx, as(thu), c.q)
			w.ok(err)
			if len(l.Threads) != c.want {
				t.Errorf("the list %+v has %d proofs, want %d", c.q, len(l.Threads), c.want)
			}
		}
		for person, want := range map[id.ID]int{kim: 0, lan: 1} {
			l, err := w.Unchecked(ctx, as(person), []ref.Ref{exercise}, 5)
			w.ok(err)
			if len(l) != want {
				t.Errorf("the person %d can check %d proofs, want %d", person, len(l), want)
			}
		}
		cards, err := w.Resolve(ctx, as(thu), []ref.Ref{ref.Of(ref.Thread, p.ID)})
		w.ok(err)
		w.is(cards[ref.Of(ref.Thread, p.ID)].Title, "Rank")

		// The same attempt can come back after its proof was deleted.
		w.ok(w.Delete(ctx, as(kim), p.ID))
		w.submit(kim, 70, false)
	})
}

func TestCheck(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		p := w.submit(kim, 70, false)
		w.say(minh, p.ID, 0, "A comment.", "")
		c := w.checks(lan, p.ID, Wrong, "", Remark{Step: 4, Text: "Why?"}, Remark{Step: 3, Text: "Equal to **what**?"}, Remark{Step: 1, Text: " "})
		k := c.Check
		if k == nil || k.Verdict != Wrong || k.Version != 1 || k.Old || k.Confirmed || len(k.Remarks) != 2 || k.Remarks[0].Step != 3 || !strings.Contains(k.Remarks[0].HTML, "<strong>what</strong>") {
			t.Fatalf("the check is %+v with %+v", c, k)
		}
		w.is(w.stands(p.ID), "checked wrong")
		talk, err := w.Talk(ctx, as(thu), p.ID, 1)
		w.ok(err)
		if len(talk.Answers) != 2 || talk.Answers[0].Check == nil || talk.Answers[1].Text != "A comment." {
			t.Errorf("a check is not the first text: %+v", talk.Answers)
		}

		bad := func(kind errs.Kind, person id.ID, n Checking) {
			t.Helper()
			_, err := w.Check(ctx, as(person), p.ID, n)
			w.fails(kind, err)
		}
		bad(errs.Denied, kim, Checking{Verdict: Correct, Proof: 1})
		bad(errs.SignIn, 0, Checking{Verdict: Correct, Proof: 1})
		bad(errs.Conflict, thu, Checking{Verdict: Correct, Proof: 2})
		bad(errs.Invalid, thu, Checking{Verdict: "good", Proof: 1})
		bad(errs.Invalid, thu, Checking{Verdict: Gap, Text: " ", Proof: 1})
		bad(errs.Invalid, thu, Checking{Verdict: Gap, Proof: 1, Remarks: []Remark{{Step: 5, Text: "x"}}})
		bad(errs.Invalid, thu, Checking{Verdict: Gap, Proof: 1, Remarks: []Remark{{Step: 0, Text: "x"}}})
		bad(errs.Invalid, thu, Checking{Verdict: Gap, Proof: 1, Remarks: []Remark{{Step: 2, Text: "x"}, {Step: 2, Text: "y"}}})
		bad(errs.Invalid, thu, Checking{Verdict: Gap, Proof: 1, Remarks: []Remark{{Step: 2, Text: strings.Repeat("a", MaxReply+1)}}})
		bad(errs.Conflict, lan, Checking{Verdict: Correct, Proof: 1}) // the person has a check
		q := w.ask(kim, "Q", exercise)
		_, err = w.Check(ctx, as(lan), q.ID, Checking{Verdict: Correct, Proof: 1})
		w.fails(errs.NotFound, err)

		// A check changes only with its verdict, and its history has the remarks.
		_, err = w.Edit(ctx, as(lan), c.ID, Edit{Text: "x", Version: 1})
		w.fails(errs.Invalid, err)
		n := w.checks(lan, p.ID, Correct, "I see it now.")
		if n.ID != c.ID || n.Version != 2 || n.Check.Verdict != Correct || len(n.Check.Remarks) != 0 {
			t.Errorf("the changed check is %+v with %+v", n, n.Check)
		}
		w.is(w.stands(p.ID), "checked correct")
		list, err := w.CommentVersions(ctx, as(thu), c.ID)
		w.ok(err)
		if len(list) != 2 || list[0].Verdict != Wrong || list[0].Title != "" || list[0].Text != "**3**\n\nEqual to **what**?\n\n**4**\n\nWhy?" || list[1].Verdict != Correct || list[1].Text != "I see it now." {
			t.Errorf("the versions are %+v", list)
		}
		if same := w.checks(lan, p.ID, Correct, "I see it now."); same.Version != 2 {
			t.Errorf("a change of nothing made the version %d", same.Version)
		}
	})
}

func TestVerdicts(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		p := w.submit(kim, 70, false)
		w.is(w.stands(p.ID), "waiting")
		w.checks(lan, p.ID, Unsure, "It is too hard for me.")
		w.is(w.stands(p.ID), "waiting")
		w.checks(lan, p.ID, Correct, "")
		w.is(w.stands(p.ID), "checked correct")
		w.is(w.counted(p.ID), "1 checked correct | lan |")
		m := w.checks(minh, p.ID, Wrong, "No.")
		w.is(w.stands(p.ID), "disputed")
		w.is(w.counted(p.ID), "1 disputed  | | lan minh")
		w.checks(thu, p.ID, Gap, "Nearly.")
		w.is(w.stands(p.ID), "checked gap lan thu")

		// The author agrees with a fault, and this decides.
		w.ok(w.Mark(ctx, as(kim), p.ID, m.ID))
		w.is(w.stands(p.ID), "checked wrong minh")
		w.is(w.counted(p.ID), "1 checked wrong agreed | minh | lan thu")
		if talk, err := w.Talk(ctx, as(thu), p.ID, 1); err != nil || talk.Answers[0].Author.Handle != "lan" {
			t.Errorf("the mark changed the order of the checks: %v", err)
		}
		w.ok(w.Mark(ctx, as(kim), p.ID, 0))
		w.is(w.stands(p.ID), "checked gap lan thu")
		w.fails(errs.Denied, w.Mark(ctx, as(lan), p.ID, m.ID))
		l, err := w.MyCheck(ctx, as(lan), p.ID)
		w.ok(err)
		w.fails(errs.Invalid, w.Mark(ctx, as(kim), p.ID, l.ID)) // nobody can agree with "correct"
		c := w.say(thu, p.ID, 0, "A comment.", "")
		w.fails(errs.Invalid, w.Mark(ctx, as(kim), p.ID, c.ID))

		// Another verdict takes the agreement away.
		w.ok(w.Mark(ctx, as(kim), p.ID, m.ID))
		w.checks(minh, p.ID, Correct, "")
		w.is(w.stands(p.ID), "checked correct lan minh thu")
		w.ok(w.DeleteComment(ctx, as(minh), m.ID))
		w.is(w.stands(p.ID), "checked gap lan thu")

		// A hidden check does not count.
		w.ok(w.d.Write(ctx, func(tx *db.Tx) error { return w.Hide(tx, ref.Of(ref.Comment, l.ID), true) }))
		w.is(w.stands(p.ID), "checked gap")
		w.is(w.counted(p.ID), "1 checked gap | thu |")
		w.ok(w.d.Write(ctx, func(tx *db.Tx) error { return w.Hide(tx, ref.Of(ref.Comment, l.ID), false) }))
		w.is(w.stands(p.ID), "checked gap lan thu")
		w.ok(w.Delete(ctx, as(kim), p.ID))
		w.is(w.counted(p.ID), "0   | |")
	})
}

func TestProofAgain(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		p := w.submit(kim, 70, false)
		c := w.checks(lan, p.ID, Wrong, "", Remark{Step: 4, Text: "Why?"})
		w.ok(w.Mark(ctx, as(kim), p.ID, c.ID))
		w.is(w.stands(p.ID), "checked wrong lan")

		// A new note to the readers is not a new proof.
		look, body := "Look at step 4.", "It has two rows.\n\nSo the rank is 2."
		_, err := w.Change(ctx, as(kim), p.ID, Change{Tried: &look, Version: 1})
		w.ok(err)
		w.is(w.stands(p.ID), "checked wrong lan")
		n, err := w.Change(ctx, as(kim), p.ID, Change{Text: &body, Version: 2})
		w.ok(err)
		if n.Proof.Version != 3 || n.Proof.Verdict != "" || n.Marked != 0 {
			t.Errorf("the new version is %+v with %+v", n, n.Proof)
		}
		w.is(w.stands(p.ID), "waiting lan")
		talk, err := w.Talk(ctx, as(thu), p.ID, 1)
		w.ok(err)
		if k := talk.Answers[0].Check; !k.Old || k.Version != 1 || len(k.Remarks) != 1 {
			t.Errorf("the old check is %+v", k)
		}
		w.fails(errs.Invalid, w.Mark(ctx, as(kim), p.ID, c.ID))
		_, err = w.Check(ctx, as(lan), p.ID, Checking{Verdict: Correct, Proof: 1, Version: 1})
		w.fails(errs.Conflict, err)
		if k := w.checks(lan, p.ID, Correct, "").Check; k.Old || k.Version != 3 {
			t.Errorf("the new check is %+v", k)
		}
		w.is(w.stands(p.ID), "checked correct")

		empty := " "
		_, err = w.Change(ctx, as(kim), p.ID, Change{Text: &empty, Version: 3})
		w.fails(errs.Invalid, err)
		long := strings.Repeat("a", MaxText+1)
		_, err = w.Change(ctx, as(kim), p.ID, Change{Text: &long, Version: 3})
		w.ok(err)
		list, err := w.Versions(ctx, as(thu), p.ID)
		w.ok(err)
		if len(list) != 4 || list[0].Text != proofText || strings.Contains(list[3].HTML, "<!--") {
			t.Errorf("there are %d versions", len(list))
		}
	})
}

func TestProofEvents(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		var got []string
		b := event.NewBus(w.d, nil)
		b.On("test", []string{"proof.checked", "check.confirmed"}, func(_ context.Context, e event.Event) error {
			d, err := e.Decode[Details]()
			if err != nil {
				return err
			}
			if len(e.About) != 1 || e.About[0] != exercise {
				return fmt.Errorf("the event %s is about %v", e.Kind, e.About)
			}
			if e.Kind == "proof.checked" {
				got = append(got, fmt.Sprintf("%d:%s/%d/%t", e.Author, d.Verdict, d.Version, d.Hint))
			} else {
				got = append(got, fmt.Sprintf("%d:%t", e.Author, d.Confirmed))
			}
			return nil
		})
		heard := func(want ...string) {
			t.Helper()
			w.ok(b.Drain(ctx))
			if !slices.Equal(got, want) {
				t.Errorf("the events are %q, want %q", got, want)
			}
			got = nil
		}
		p := w.submit(kim, 70, true)
		w.checks(lan, p.ID, Unsure, "Hm.")
		heard()
		w.checks(lan, p.ID, Correct, "")
		heard("1:correct/1/true")
		m := w.checks(minh, p.ID, Correct, "")
		heard("2:true", "3:true")
		w.checks(minh, p.ID, Wrong, "No.")
		heard("2:false", "3:false", "1:/1/true")
		w.ok(w.Mark(ctx, as(kim), p.ID, m.ID))
		heard("3:true", "1:wrong/1/true")
		body := "Another proof."
		_, err := w.Change(ctx, as(kim), p.ID, Change{Text: &body, Version: 1})
		w.ok(err)
		heard()
		w.checks(lan, p.ID, Correct, "")
		heard("1:correct/2/true")
		w.ok(w.DeleteComment(ctx, as(minh), m.ID)) // it was confirmed for the first version
		heard("3:false")
		w.ok(w.Delete(ctx, as(kim), p.ID))
		heard("1:/0/false")
	})
}

func TestProofLeaves(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		p := w.submit(kim, 70, false)
		o := w.submit(minh, 80, false)
		c := w.checks(lan, p.ID, Gap, "Nearly.", Remark{Step: 2, Text: "Which ones?"})
		w.checks(minh, p.ID, Correct, "")
		w.checks(lan, o.ID, Correct, "")
		w.is(w.stands(p.ID), "checked gap lan minh")

		_, text, err := w.Copy(ctx, ref.Of(ref.Comment, c.ID))
		w.ok(err)
		w.is(text, "Nearly.\n\n**2**\n\nWhich ones?")
		card, text, err := w.Copy(ctx, ref.Of(ref.Thread, p.ID))
		w.ok(err)
		if card.Title != "Rank" || !strings.HasPrefix(text, "Let $A$") || !strings.HasSuffix(text, "Look at the end.") {
			t.Errorf("the copy is %+v with %q", card, text)
		}
		if f := w.export(kim); !strings.Contains(f, "So the rank is 2.") || !strings.Contains(f, `"verdict": "gap"`) {
			t.Errorf("the proofs in the export are %s", f)
		}
		if f := w.export(lan); !strings.Contains(f, "Which ones?") || strings.Contains(f, "<p>") {
			t.Errorf("the checks in the export are %s", f)
		}

		// The verdicts of a person go away with the account.
		w.gone = append(w.gone, lan)
		w.ok(w.d.Write(ctx, func(tx *db.Tx) error { return w.Erase(tx, lan) }))
		w.is(w.stands(p.ID), "checked correct")
		w.is(w.stands(o.ID), "waiting")
		for _, person := range []id.ID{kim, minh} {
			w.ok(w.d.Write(ctx, func(tx *db.Tx) error { return w.Erase(tx, person) }))
		}
		w.empty()
	})
}
