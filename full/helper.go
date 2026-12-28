package full

import (
	"context"
	"slices"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/discuss"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/library"
	"github.com/tamnd/learn3/notify"
	"github.com/tamnd/learn3/progress"
	"github.com/tamnd/learn3/ref"
)

// helper finds the questions that a person can perhaps answer. It compares the concepts of a question with the concepts that the person knows.
type helper struct {
	content  *library.Service
	progress *progress.Service
}

// concepts returns the concepts that some things are about: a concept itself, the ones of an exercise or a theorem, and the ones that a section defines. A whole volume is about too many concepts, so it has none here.
func (h helper) concepts(ctx context.Context, things []ref.Ref) ([]ref.Ref, error) {
	var out []ref.Ref
	add := func(c ref.Ref) {
		if !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	for _, x := range things {
		if !slices.Contains([]ref.Kind{ref.Concept, ref.Section, ref.Exercise, ref.Statement}, x.Kind) {
			continue
		}
		f, e, err := present(ctx, h.content, x, noSection)
		if errs.KindOf(err) == errs.NotFound {
			continue
		}
		if err != nil {
			return nil, err
		}
		subject := e.Info.Subject
		switch f.Ref.Kind {
		case ref.Concept:
			add(f.Ref)
		case ref.Section:
			for _, c := range e.Defines(f.Name) {
				add(of(ref.Concept, subject, c))
			}
		case ref.Exercise, ref.Statement:
			list, err := h.content.Ties(ctx, e, f.Name)
			if err != nil {
				return nil, err
			}
			for _, t := range list {
				add(of(ref.Concept, subject, t.Concept))
			}
		}
	}
	return out, nil
}

// known returns the concepts that a person knows, with their old names, because a question keeps the name of its day.
func (h helper) known(ctx context.Context, v access.Viewer) ([]ref.Ref, error) {
	all, err := h.progress.All(ctx, v)
	if err != nil {
		return nil, err
	}
	var know []ref.Ref
	for _, c := range all {
		if c.State == progress.Known || c.State == progress.Solid {
			know = append(know, c.Ref)
		}
	}
	names, err := h.content.Olds(ctx, know...)
	if err != nil {
		return nil, err
	}
	out := make([]ref.Ref, 0, len(names))
	for name := range names {
		out = append(out, name)
	}
	return out, nil
}

// offer gives the question of the day to the notifications.
func offer(questions *discuss.Service) func(ctx context.Context, v access.Viewer, had []ref.Ref) (notify.News, error) {
	return func(ctx context.Context, v access.Viewer, had []ref.Ref) (notify.News, error) {
		var ids []id.ID
		for _, r := range had {
			if x, ok := r.ID(); ok {
				ids = append(ids, x)
			}
		}
		t, err := questions.Offer(ctx, v, ids)
		if err != nil || t == nil {
			return notify.News{}, err
		}
		return notify.News{Object: ref.Of(ref.Thread, t.ID), Actor: t.Author.ID}, nil
	}
}
