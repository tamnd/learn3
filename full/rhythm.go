package full

import (
	"context"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/note"
	"github.com/tamnd/learn3/practice"
	"github.com/tamnd/learn3/progress"
	"github.com/tamnd/learn3/progress/progressweb"
	"github.com/tamnd/learn3/review"
	"github.com/tamnd/learn3/rhythm"
)

// doings has the features in which a person works. Each of them is nil when the site does not have it.
type doings struct {
	known     *progress.Service
	exercises *practice.Service
	deck      *review.Service
	notes     *note.Service
}

// workKinds has the events after which a day can count.
var workKinds = []string{"progress.read", "practice.done", "review.done", "note.created", "note.edited"}

// work returns what a person did in a time besides the reading. It leaves out the notes that have less letters than least.
func (d doings) work(ctx context.Context, v access.Viewer, from, to time.Time, least int) (list []progressweb.Work, err error) {
	if d.exercises != nil {
		tries, err := d.exercises.Between(ctx, v, from, to)
		if err != nil {
			return nil, err
		}
		for _, x := range tries {
			list = append(list, progressweb.Work{Kind: progressweb.Exercise, At: x.Ended, Right: x.Verdict == practice.Right})
		}
	}
	if d.deck != nil {
		answers, err := d.deck.Given(ctx, v, from, to)
		if err != nil {
			return nil, err
		}
		for _, x := range answers {
			list = append(list, progressweb.Work{Kind: progressweb.Card, At: x.At, Right: x.Grade > review.Again})
		}
	}
	if d.notes != nil {
		written, err := d.notes.Between(ctx, v, from, to)
		if err != nil {
			return nil, err
		}
		for _, x := range written {
			if x.Letters < least {
				continue
			}
			list = append(list, progressweb.Work{Kind: progressweb.Note, At: x.At(), URL: "/notes/" + x.ID.String(), Title: x.Title, Start: x.Start})
		}
	}
	return list, nil
}

// diary returns what a person did in a time, for the page with their progress.
func (d doings) diary(ctx context.Context, v access.Viewer, from, to time.Time) ([]progressweb.Work, error) {
	return d.work(ctx, v, from, to, 1)
}

// acts returns the work of a person for the days that count.
func (d doings) acts(ctx context.Context, v access.Viewer, from, to time.Time) ([]rhythm.Act, error) {
	list, err := d.work(ctx, v, from, to, rhythm.Letters)
	if err != nil {
		return nil, err
	}
	out := make([]rhythm.Act, len(list))
	for i, x := range list {
		out[i] = rhythm.Act{At: x.At, Card: x.Kind == progressweb.Card}
	}
	read, err := d.known.Sections(ctx, v)
	for _, x := range read {
		if !x.At.Before(from) && x.At.Before(to) {
			out = append(out, rhythm.Act{At: x.At})
		}
	}
	return out, err
}
