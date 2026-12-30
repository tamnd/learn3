package full

import (
	"context"
	"html/template"
	"math/rand/v2"
	"net/http"
	"slices"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/library"
	"github.com/tamnd/learn3/library/libraryweb"
	"github.com/tamnd/learn3/practice"
	"github.com/tamnd/learn3/progress"
	"github.com/tamnd/learn3/ref"
)

const (
	firstTries = 5  // of each reason: the exercise is one of these
	olderReads = 40 // the sections before the last days that give an exercise when nothing else does
	tryNames   = 6  // the concepts of an exercise that the page names

	// The progress hears of a result from the events, a moment after the page of the person moved on. The page waits for it, and not for long.
	hearFor   = 400 * time.Millisecond
	hearEvery = 20 * time.Millisecond
	justNow   = 3 * time.Second
)

// give chooses an exercise for the viewer, and returns its page. It is for a section of the last days, or one that was wrong, or one about a concept that was wrong. With some concepts, it is about one of them, and the page of a concept takes its place when there is none.
func (t today) give(r *http.Request, concepts, not []ref.Ref) (string, error) {
	x, ctx := t.begin(r), r.Context()
	var err error
	if x.reader, err = x.books.Reader(r); err != nil {
		return "", err
	}
	tries, err := x.exercises.Between(ctx, x.v, x.start, x.now.Add(time.Second))
	if err != nil {
		return "", err
	}
	later := slices.Clone(not) // not the ones that they did today
	for _, a := range tries {
		later = append(later, a.Exercise)
	}
	if len(concepts) > 0 {
		list, err := x.reader.About(concepts)
		if err != nil {
			return "", err
		}
		for _, without := range [][]ref.Ref{later, not} {
			if url, err := x.one(ctx, first(list, without)); url != "" || err != nil {
				return url, err
			}
		}
		cards, err := x.cards(ctx, concepts)
		return cards[concepts[0]].URL, err
	}
	var recent, older []ref.Ref
	if x.known != nil {
		if x.done, err = x.known.Sections(ctx, x.v); err != nil {
			return "", err
		}
	}
	for _, d := range x.done {
		if len(recent) < recentReads && x.now.Sub(d.At) < lately {
			recent = append(recent, d.Section)
		} else if len(older) < olderReads {
			older = append(older, d.Section)
		}
	}
	reasons := [][]func() ([]ref.Ref, error){{
		func() ([]ref.Ref, error) { return x.reader.Exercises(recent) },
		func() ([]ref.Ref, error) { return x.tried(ctx, x.exercises.Again) },
		func() ([]ref.Ref, error) {
			if x.known == nil {
				return nil, nil
			}
			wrong, err := x.wrong(ctx, x.now.Add(-lately))
			if err != nil {
				return nil, err
			}
			return x.reader.About(wrong)
		},
	}, {
		func() ([]ref.Ref, error) { return x.tried(ctx, x.exercises.Open) },
	}, {
		func() ([]ref.Ref, error) { return x.reader.Exercises(older) },
	}}
	for _, some := range reasons {
		var can []ref.Ref
		for _, find := range some {
			list, err := find()
			if err != nil {
				return "", err
			}
			can = append(can, first(list, later)...)
		}
		if url, err := x.one(ctx, can); url != "" || err != nil {
			return url, err
		}
	}
	return "", nil
}

// first returns the first exercises of a list without some of them.
func first(list, not []ref.Ref) []ref.Ref {
	list = slices.DeleteFunc(slices.Clone(list), func(e ref.Ref) bool { return slices.Contains(not, e) })
	return list[:min(len(list), firstTries)]
}

// one returns the page of one of some exercises. An exercise that the books do not have any more is not there.
func (x *daily) one(ctx context.Context, list []ref.Ref) (string, error) {
	cards, err := x.cards(ctx, list)
	for _, i := range rand.Perm(len(list)) {
		if c := cards[list[i]]; c.URL != "" {
			return libraryweb.Item(c.Ref), err
		}
	}
	return "", err
}

// tried returns the exercises of some attempts.
func (x *daily) tried(ctx context.Context, find func(context.Context, access.Viewer) ([]practice.Attempt, error)) (list []ref.Ref, err error) {
	some, err := find(ctx, x.v)
	for _, a := range some {
		list = append(list, a.Exercise)
	}
	return list, err
}

// changes is what the result of an exercise changed.
type changes struct {
	State string // of all concepts in New, in one word
	New   []head // the concepts that the exercise moved to this state
	All   []head // the concepts of the exercise, when it moved none
	Wrong bool
}

// changed says what the result of an exercise changed for its concepts.
func (t today) changed(content *library.Service) func(r *http.Request, a practice.Attempt) (template.HTML, error) {
	find := ties(content)
	return func(r *http.Request, a practice.Attempt) (template.HTML, error) {
		ctx, v := r.Context(), access.From(r.Context())
		list, err := find(ctx, a.Exercise)
		if errs.KindOf(err) == errs.NotFound {
			return "", nil
		}
		if err != nil || len(list) == 0 {
			return "", err
		}
		slices.SortStableFunc(list, func(a, b progress.Tie) int { return int(2*b.Weight) - int(2*a.Weight) }) // the ones that it names are first
		concepts := make([]ref.Ref, min(len(list), tryNames))
		for i := range concepts {
			concepts[i] = list[i].Concept
		}
		facts, err := t.heard(ctx, v, a, concepts)
		if err != nil {
			return "", err
		}
		cards, err := t.cards(ctx, concepts)
		if err != nil {
			return "", err
		}
		d, best := changes{Wrong: a.Verdict == practice.Wrong}, progress.Fresh
		for _, c := range concepts {
			card, f := cards[c], facts[c]
			if card.URL == "" {
				continue
			}
			h := head{card, int(min(f.State, progress.Known))}
			d.All = append(d.All, h)
			if d.Wrong || f.State == progress.Fresh || f.Since.Sub(a.Ended).Abs() > time.Minute {
				continue
			}
			if f.State > best {
				best, d.New = f.State, nil
			}
			if f.State == best {
				d.New = append(d.New, h)
			}
		}
		if len(d.All) == 0 {
			return "", nil
		}
		d.State = best.String()
		return t.web.Part(r, "changed", d)
	}
}

// heard returns what the person knows of some concepts. When the attempt ended just now, it waits until the progress has the result.
func (t today) heard(ctx context.Context, v access.Viewer, a practice.Attempt, concepts []ref.Ref) (map[ref.Ref]progress.Concept, error) {
	source := ref.Of(ref.Attempt, a.ID)
	for start := time.Now(); ; {
		facts, err := t.known.Some(ctx, v, concepts...)
		if err != nil || time.Since(a.Ended) > justNow || time.Since(start) > hearFor {
			return facts, err
		}
		for _, f := range facts {
			if slices.ContainsFunc(f.Evidence, func(e progress.Evidence) bool { return e.Source == source }) {
				return facts, nil
			}
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(hearEvery):
		}
	}
}
