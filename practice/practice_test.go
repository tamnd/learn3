package practice

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/pace"
	"github.com/tamnd/learn3/ref"
)

var (
	kim = access.Viewer{User: 1}
	lan = access.Viewer{User: 2}

	rank   = ref.Ref{Kind: ref.Exercise, Key: "math/exr:rank"}
	kernel = ref.Ref{Kind: ref.Exercise, Key: "math/exr:kernel"}
	// image is the name that the exercise kernel gets in a new edition.
	image = ref.Ref{Kind: ref.Exercise, Key: "math/exr:image"}
)

type world struct {
	*Service
	t       *testing.T
	ctx     context.Context
	d       *db.DB
	now     time.Time
	renamed bool
}

func each(t *testing.T, fn func(w *world)) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		w := &world{t: t, d: d, ctx: t.Context(), now: time.Date(2027, 3, 1, 9, 0, 0, 0, time.UTC)}
		opt := Options{
			Find: func(_ context.Context, r ref.Ref) (Exercise, error) {
				switch {
				case r == rank:
					return Exercise{Ref: r, Hint: true}, nil
				case r == kernel && !w.renamed:
					return Exercise{Ref: r}, nil
				case w.renamed && (r == kernel || r == image):
					return Exercise{Ref: image}, nil
				}
				return Exercise{}, errs.New(errs.NotFound, "there is no such exercise")
			},
			Names: func(_ context.Context, refs ...ref.Ref) (map[ref.Ref]ref.Ref, error) {
				out := map[ref.Ref]ref.Ref{}
				for _, r := range refs {
					out[r] = r
					if r == image {
						out[kernel] = r
					}
				}
				return out, nil
			},
			Now: func() time.Time { return w.now }, Pace: &pace.Limiter{PerMinute: 1e6, Burst: 1e6},
		}
		var err error
		if w.Service, err = New(d, opt); err != nil {
			t.Fatal(err)
		}
		fn(w)
	}, db.Set{Feature: "practice", FS: files}, event.Migrations)
}

// do does a step with a text. The text "-" leaves it as it is.
func (w *world) do(x ref.Ref, text string, version int, do Action) Attempt {
	w.t.Helper()
	w.now = w.now.Add(time.Minute)
	step := Step{Version: version, Do: do}
	if text != "-" {
		step.Text = &text
	}
	a, err := w.Do(w.ctx, kim, x, step)
	if err != nil {
		w.t.Fatal(err)
	}
	return a
}

func (w *world) judge(a Attempt, verdict Verdict) Attempt {
	w.t.Helper()
	w.now = w.now.Add(time.Minute)
	a, err := w.Judge(w.ctx, kim, a.ID, verdict)
	if err != nil {
		w.t.Fatal(err)
	}
	return a
}

func (w *world) kind(err error, want errs.Kind) {
	w.t.Helper()
	if err == nil || errs.KindOf(err) != want {
		w.t.Errorf("the error is %v, want the kind %v", err, want)
	}
}

// events returns the events of a kind with their details.
func (w *world) events(kind string) (list []event.Event, about []Details) {
	w.t.Helper()
	bus := event.NewBus(w.d, nil)
	bus.On("test."+kind+"."+w.now.String(), []string{kind}, func(_ context.Context, e event.Event) error {
		d, err := e.Decode[Details]()
		list, about = append(list, e), append(about, d)
		return err
	})
	if err := bus.Drain(w.ctx); err != nil {
		w.t.Fatal(err)
	}
	return list, about
}

func TestOrder(t *testing.T) {
	each(t, func(w *world) {
		a := w.do(rank, "The rank is $r$.\r\n", 0, Save)
		if a.Text != "The rank is $r$.\n" || a.Version != 1 || a.State() != Started || a.Exercise != rank {
			t.Errorf("the first attempt is %+v", a)
		}
		_, err := w.Judge(w.ctx, kim, a.ID, Right)
		w.kind(err, errs.Conflict) // the solution is not open yet

		b := w.do(rank, "The rank is $r$, because the kernel is zero.", 1, Hint)
		if b.ID != a.ID || !b.Hint || b.Version != 2 || !b.Finished.IsZero() {
			t.Errorf("after the hint, the attempt is %+v", b)
		}
		c := w.do(rank, "-", 0, Compare)
		if c.Finished != w.now || !c.Ended.IsZero() || c.Version != 2 || c.Text != b.Text {
			t.Errorf("after the end of the work, the attempt is %+v", c)
		}
		text := "I knew it"
		_, err = w.Do(w.ctx, kim, rank, Step{Text: &text, Version: 2})
		w.kind(err, errs.Conflict)
		_, err = w.Judge(w.ctx, kim, a.ID, "perfect")
		w.kind(err, errs.Invalid)
		_, err = w.Judge(w.ctx, lan, a.ID, Right)
		w.kind(err, errs.NotFound)
		if list, _ := w.events("practice.done"); len(list) != 0 {
			t.Errorf("there are events before the verdict: %v", list)
		}

		j := w.judge(c, Wrong)
		if j.Verdict != Wrong || j.Ended != w.now || j.State() != NotRight {
			t.Errorf("after the verdict, the attempt is %+v", j)
		}
		if again := w.judge(c, Part); again.Verdict != Part || again.Ended != j.Ended {
			t.Errorf("after a change of the verdict, the attempt is %+v", again)
		}
		w.judge(c, Part) // the same one is no news
		list, about := w.events("practice.done")
		if len(list) != 2 || about[0] != (Details{Verdict: Wrong, Hint: true}) || about[1].Verdict != Part || list[1].Object != ref.Of(ref.Attempt, a.ID) || list[1].About[0] != rank || !list[1].At.Equal(j.Ended) {
			t.Errorf("the events are %+v, %+v", list, about)
		}

		if d := w.do(rank, "Now with less words", 0, Compare); d.ID == a.ID || d.Hint || d.Version != 1 {
			t.Errorf("the second attempt is %+v", d)
		}
		h, err := w.History(w.ctx, kim, rank)
		if err != nil || len(h) != 2 || h[0].Text != "Now with less words" || h[1].ID != a.ID {
			t.Errorf("the history is %+v, %v", h, err)
		}
		if h, err := w.History(w.ctx, lan, rank); err != nil || len(h) != 0 {
			t.Errorf("another person sees %+v, %v", h, err)
		}
	})
}

func TestNoText(t *testing.T) {
	each(t, func(w *world) {
		empty := " \n"
		for _, do := range []Action{Save, Compare} {
			_, err := w.Do(w.ctx, kim, rank, Step{Text: &empty, Do: do})
			w.kind(err, errs.Invalid)
		}
		if list, err := w.Recent(w.ctx, kim, 0); err != nil || len(list.Attempts) != 0 {
			t.Errorf("a step with a mistake started an attempt: %v, %v", list, err)
		}
		if a := w.judge(w.do(rank, "", 0, Paper), Right); !a.Paper || a.Verdict != Right || a.State() != Solved {
			t.Errorf("the attempt on paper is %+v", a)
		}

		a := w.do(rank, "", 0, Look)
		if !a.Looked || a.Ended.IsZero() || a.State() != Seen {
			t.Errorf("the attempt with no try is %+v", a)
		}
		_, err := w.Judge(w.ctx, kim, a.ID, Right)
		w.kind(err, errs.Conflict)
		if _, about := w.events("practice.done"); len(about) != 2 || about[1] != (Details{Looked: true}) {
			t.Errorf("the events are %+v", about)
		}

		_, err = w.Do(w.ctx, kim, kernel, Step{Do: Hint})
		w.kind(err, errs.NotFound)
		_, err = w.Do(w.ctx, kim, rank, Step{Do: "win"})
		w.kind(err, errs.Invalid)
		_, err = w.Do(w.ctx, access.Viewer{}, rank, Step{Do: Look})
		w.kind(err, errs.SignIn)
		_, err = w.Do(w.ctx, kim, ref.Ref{Kind: ref.Exercise, Key: "math/exr:none"}, Step{Do: Look})
		w.kind(err, errs.NotFound)
		long := strings.Repeat("ộ", MaxText+1)
		_, err = w.Do(w.ctx, kim, rank, Step{Text: &long})
		w.kind(err, errs.Invalid)
	})
}

func TestTwoDevices(t *testing.T) {
	each(t, func(w *world) {
		a := w.do(rank, "one", 0, Save)
		w.do(rank, "one two", a.Version, Save)
		late := "one three"
		_, err := w.Do(w.ctx, kim, rank, Step{Text: &late, Version: a.Version, Do: Compare})
		w.kind(err, errs.Conflict)
		_, err = w.Do(w.ctx, kim, rank, Step{Text: &late}) // a form from the time before the attempt
		w.kind(err, errs.Conflict)
		if b := w.do(rank, "one two", 1, Save); b.Version != 2 || !b.Finished.IsZero() {
			t.Errorf("the same text again gives %+v", b)
		}

		var wg sync.WaitGroup
		for range 6 {
			wg.Go(func() {
				text := "at the same moment"
				if _, err := w.Do(w.ctx, kim, kernel, Step{Text: &text}); err != nil && errs.KindOf(err) != errs.Conflict {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		if list, err := w.History(w.ctx, kim, kernel); err != nil || len(list) != 1 {
			t.Errorf("there are %d open attempts, %v", len(list), err)
		}
	})
}

func TestNewName(t *testing.T) {
	each(t, func(w *world) {
		w.judge(w.do(kernel, "first", 0, Compare), Wrong)
		w.do(kernel, "second", 0, Save)
		w.renamed = true
		if h, err := w.History(w.ctx, kim, image); err != nil || len(h) != 2 {
			t.Errorf("under the new name there are %+v, %v", h, err)
		}
		if st, err := w.States(w.ctx, kim, image, rank); err != nil || len(st) != 1 || st[image] != Started {
			t.Errorf("the states are %v, %v", st, err)
		}
		// The old name in an old link still leads to the open attempt.
		a := w.do(kernel, "-", 0, Compare)
		if a.Text != "second" {
			t.Errorf("the open attempt is %+v", a)
		}
		w.judge(a, Right)
		if a := w.judge(w.do(image, "third", 0, Compare), Right); a.Exercise != image {
			t.Errorf("the new attempt is %+v", a)
		}
		if list, err := w.Again(w.ctx, kim); err != nil || len(list) != 0 {
			t.Errorf("a solved exercise is still on the list: %+v, %v", list, err)
		}
		if list, err := w.Recent(w.ctx, kim, 0); err != nil || slices.ContainsFunc(list.Attempts, func(a Attempt) bool { return a.Exercise != image }) {
			t.Errorf("the attempts have old names: %+v, %v", list, err)
		}
	})
}

func TestLists(t *testing.T) {
	each(t, func(w *world) {
		w.judge(w.do(rank, "a", 0, Compare), Wrong)
		w.do(kernel, "", 0, Look)
		again, err := w.Again(w.ctx, kim)
		if err != nil || len(again) != 2 || again[0].Exercise != rank || again[0].Text != "" || again[1].State() != Seen {
			t.Errorf("Again gives %+v, %v", again, err)
		}
		w.do(rank, "b", 0, Save)
		if again, err = w.Again(w.ctx, kim); err != nil || len(again) != 1 || again[0].Exercise != kernel {
			t.Errorf("with an open attempt, Again gives %+v, %v", again, err)
		}
		if open, err := w.Open(w.ctx, kim); err != nil || len(open) != 1 || open[0].Exercise != rank || open[0].Text != "" {
			t.Errorf("Open gives %+v, %v", open, err)
		}
		if seen, err := w.Opened(w.ctx, kim, rank, kernel); err != nil || len(seen) != 2 {
			t.Errorf("Opened gives %v, %v", seen, err)
		}
		if seen, err := w.Opened(w.ctx, lan, rank, kernel); err != nil || len(seen) != 0 {
			t.Errorf("for another person, Opened gives %v, %v", seen, err)
		}
		for range pageSize {
			w.do(kernel, "", 0, Look)
		}
		first, err := w.Recent(w.ctx, kim, 0)
		if err != nil || len(first.Attempts) != pageSize || first.Next == 0 {
			t.Fatalf("the first page has %d attempts, %v", len(first.Attempts), err)
		}
		if second, err := w.Recent(w.ctx, kim, first.Next); err != nil || len(second.Attempts) != 3 || second.Next != 0 {
			t.Errorf("the second page has %+v, %v", second, err)
		}
		for _, v := range []access.Viewer{{}, lan} {
			list, err := w.Recent(w.ctx, v, 0)
			if len(list.Attempts) != 0 || (v.User == 0) != (errs.KindOf(err) == errs.SignIn) {
				t.Errorf("%v sees %+v, %v", v, list, err)
			}
		}
	})
}

func TestDelete(t *testing.T) {
	each(t, func(w *world) {
		a := w.judge(w.do(rank, "a", 0, Compare), Right)
		w.kind(w.Delete(w.ctx, lan, a.ID), errs.NotFound)
		if err := w.Delete(w.ctx, kim, a.ID); err != nil {
			t.Fatal(err)
		}
		w.kind(w.Delete(w.ctx, kim, a.ID), errs.NotFound)
		if list, _ := w.events("practice.deleted"); len(list) != 1 || list[0].Object != ref.Of(ref.Attempt, a.ID) {
			t.Errorf("the events are %+v", list)
		}
	})
}

func TestHTML(t *testing.T) {
	each(t, func(w *world) {
		html, err := w.HTML(w.ctx, kim, doc.View{}, "It is **zero**. <script>x</script>")
		if err != nil || !strings.Contains(html, "<strong>zero</strong>") || strings.Contains(html, "<script") {
			t.Errorf("the HTML is %q, %v", html, err)
		}
	})
}

func TestExportErase(t *testing.T) {
	each(t, func(w *world) {
		w.judge(w.do(rank, "my own words", 0, Compare), Right)
		text := "of Lan"
		if _, err := w.Do(w.ctx, lan, rank, Step{Text: &text}); err != nil {
			t.Fatal(err)
		}
		var b bytes.Buffer
		a := archive.New(&b)
		if err := w.Export(w.ctx, kim.User, a.Folder("practice")); err != nil {
			t.Fatal(err)
		}
		if err := a.Close("test"); err != nil {
			t.Fatal(err)
		}
		r, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
		if err != nil {
			t.Fatal(err)
		}
		f, err := r.Open("practice/attempts.json")
		if err != nil {
			t.Fatal(err)
		}
		all, err := io.ReadAll(f)
		if err != nil || !bytes.Contains(all, []byte("my own words")) || bytes.Contains(all, []byte("Lan")) {
			t.Errorf("the file has %s, %v", all, err)
		}
		if err := w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Erase(tx, kim.User) }); err != nil {
			t.Fatal(err)
		}
		for v, want := range map[id.ID]int{1: 0, 2: 1} {
			if l, err := w.Recent(w.ctx, access.Viewer{User: v}, 0); err != nil || len(l.Attempts) != want {
				t.Errorf("after the end of the account, person %d has %+v, %v", v, l, err)
			}
		}
	})
}
