package full

import (
	"context"
	"slices"

	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/library"
	"github.com/tamnd/learn3/library/pack"
	"github.com/tamnd/learn3/practice"
	"github.com/tamnd/learn3/progress"
	"github.com/tamnd/learn3/progress/progressweb"
	"github.com/tamnd/learn3/ref"
)

// The functions here give the content of the library to the features for the study of a person.

// present finds one thing with its current name, and the edition that it is in.
func present(ctx context.Context, content *library.Service, x ref.Ref, none error) (library.Found, *library.Edition, error) {
	found, err := content.Find(ctx, []ref.Ref{x}, "")
	if err != nil {
		return library.Found{}, nil, err
	}
	f, ok := found[x]
	if !ok || f.Gone != "" {
		return library.Found{}, nil, none
	}
	e, err := content.Current(ctx, f.Ref.Subject())
	return f, e, err
}

var (
	noExercise = errs.New(errs.NotFound, "there is no such exercise")
	noSection  = errs.New(errs.NotFound, "there is no such section")
)

// exercise finds an exercise for the practice.
func exercise(content *library.Service) func(ctx context.Context, x ref.Ref) (practice.Exercise, error) {
	return func(ctx context.Context, x ref.Ref) (practice.Exercise, error) {
		if x.Kind != ref.Exercise {
			return practice.Exercise{}, noExercise
		}
		f, e, err := present(ctx, content, x, noExercise)
		if err != nil {
			return practice.Exercise{}, err
		}
		i, err := content.Item(ctx, e, f.Name)
		if err != nil {
			return practice.Exercise{}, err
		}
		return practice.Exercise{Ref: f.Ref, Hint: slices.Contains(i.Answers, pack.Hint), Solution: slices.ContainsFunc(i.Answers, func(kind string) bool { return kind != pack.Hint })}, nil
	}
}

// ties finds the concepts that an exercise is about for the progress.
func ties(content *library.Service) func(ctx context.Context, x ref.Ref) ([]progress.Tie, error) {
	return func(ctx context.Context, x ref.Ref) ([]progress.Tie, error) {
		f, e, err := present(ctx, content, x, noExercise)
		if err != nil {
			return nil, err
		}
		list, err := content.Ties(ctx, e, f.Name)
		out := make([]progress.Tie, len(list))
		for i, t := range list {
			out[i] = progress.Tie{Concept: ref.Ref{Kind: ref.Concept, Key: e.Info.Subject + "/" + t.Concept}, Weight: progress.Near}
			if t.Direct {
				out[i].Weight = progress.Direct
			}
		}
		return out, err
	}
}

// section finds a section and what it defines for the progress.
func section(content *library.Service) func(ctx context.Context, x ref.Ref) (progress.Section, error) {
	return func(ctx context.Context, x ref.Ref) (progress.Section, error) {
		if x.Kind != ref.Section {
			return progress.Section{}, noSection
		}
		f, e, err := present(ctx, content, x, noSection)
		if err != nil {
			return progress.Section{}, err
		}
		p, ok := e.Section(f.Name)
		if !ok {
			return progress.Section{}, noSection
		}
		out := progress.Section{Ref: ref.Ref{Kind: ref.Section, Key: e.Info.Subject + "/" + p.Section.Path}}
		for _, id := range e.Defines(p.Section.Path) {
			out.Concepts = append(out.Concepts, ref.Ref{Kind: ref.Concept, Key: e.Info.Subject + "/" + id})
		}
		return out, nil
	}
}

// concepts gives the current names of concepts for the progress.
func concepts(content *library.Service) func(ctx context.Context, refs ...ref.Ref) (map[ref.Ref]ref.Ref, error) {
	return func(ctx context.Context, refs ...ref.Ref) (map[ref.Ref]ref.Ref, error) {
		found, err := content.Find(ctx, refs, "")
		out := make(map[ref.Ref]ref.Ref, len(found))
		for x, f := range found {
			if f.Gone == "" && f.Ref.Kind == ref.Concept {
				out[x] = f.Ref
			}
		}
		return out, err
	}
}

// volumes gives the books that a person reads for the page of the progress.
func volumes(content *library.Service) func(ctx context.Context, sections []ref.Ref) ([]progressweb.Volume, error) {
	return func(ctx context.Context, sections []ref.Ref) ([]progressweb.Volume, error) {
		list, err := content.Reading(ctx, sections)
		out := make([]progressweb.Volume, len(list))
		for i, x := range list {
			out[i] = progressweb.Volume{Ref: x.Volume, Read: x.Read, All: x.All, Next: x.Next}
		}
		return out, err
	}
}
