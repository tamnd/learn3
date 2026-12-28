package full

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/blog"
	"github.com/tamnd/learn3/discuss"
	"github.com/tamnd/learn3/discuss/discussweb"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/library"
	"github.com/tamnd/learn3/note"
	"github.com/tamnd/learn3/practice"
	"github.com/tamnd/learn3/react"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/shelf"
)

// The functions here give the other features to the questions.

// helped says how many people gave each answer the mark "This helped me".
func helped(ctx context.Context, reactions *react.Service, answers []ref.Ref) (map[ref.Ref]int, error) {
	all, err := reactions.Counts(ctx, access.From(ctx), answers...)
	out := make(map[ref.Ref]int, len(all))
	for x, list := range all {
		for _, c := range list {
			if c.What == react.Helped {
				out[x] = c.N
			}
		}
	}
	return out, err
}

// inside returns all names of a thing. For a section it also has the names of the theorems and the exercises in it, so the page of a section shows the questions about these too.
func inside(content *library.Service) func(ctx context.Context, thing ref.Ref) ([]ref.Ref, error) {
	return func(ctx context.Context, thing ref.Ref) ([]ref.Ref, error) {
		if thing.Kind != ref.Section {
			return content.Names(ctx, thing)
		}
		f, e, err := present(ctx, content, thing, noSection)
		if errs.KindOf(err) == errs.NotFound {
			// The section is not in the current edition, and a question about it is still there.
			return content.Names(ctx, thing)
		}
		if err != nil {
			return nil, err
		}
		items, err := content.Items(ctx, e, f.Name)
		if err != nil {
			return nil, err
		}
		all := []ref.Ref{thing, f.Ref}
		for _, i := range items {
			if x, ok := doc.Label(i.Label, e.Info.Subject); ok {
				all = append(all, x)
			}
		}
		names, err := content.Olds(ctx, all...)
		return slices.SortedFunc(maps.Keys(names), func(a, b ref.Ref) int { return strings.Compare(a.String(), b.String()) }), err
	}
}

// rooms are the features that have things with comments, and the content with its prompts. Each of them can be nil.
type rooms struct {
	articles *blog.Service
	notes    *note.Service
	content  *library.Service
	shelf    *shelf.Service
}

// places finds the things that the viewer of the context can see.
func (x rooms) places(ctx context.Context, spots []discuss.Spot) (map[discuss.Spot]discuss.Place, error) {
	v, out := access.From(ctx), make(map[discuss.Spot]discuss.Place, len(spots))
	var articles []ref.Ref
	pages := map[ref.Ref]prompts{}
	for _, s := range spots {
		switch {
		case s.About.Kind == ref.Article && s.N == 0 && x.articles != nil:
			articles = append(articles, s.About)
		case s.About.Kind == ref.Note && s.N == 0 && x.notes != nil:
			c, err := x.note(ctx, v, s.About)
			if errs.KindOf(err) == errs.NotFound {
				continue
			}
			if err != nil {
				return nil, err
			}
			out[s] = discuss.Place{Card: c, Title: c.Title} // the audience is nobody, because only a link opens the note
		case s.About.Kind == ref.Entry && s.N == 0 && x.shelf != nil:
			number, ok := s.About.ID()
			if !ok {
				continue
			}
			e, on, err := x.shelf.Get(ctx, v, number)
			if errs.KindOf(err) == errs.NotFound || err == nil && e.Thing.Kind != ref.Note {
				continue // the comments about an article are on its own page
			}
			if err != nil {
				return nil, err
			}
			out[s] = discuss.Place{Card: ref.Card{Ref: s.About, Title: e.Title, Subtitle: on.Group.Title, URL: e.URL, Author: e.By.ID}, Title: e.Title, Quiet: !on.Rights.Write}
		case s.About.Kind == ref.Section && s.N > 0 && x.content != nil:
			p, ok := pages[s.About]
			if !ok {
				var err error
				if p, err = x.page(ctx, v, s.About); err != nil {
					return nil, err
				}
				pages[s.About] = p
			}
			if html, words := library.PromptAt(p.text, s.N); html != "" {
				out[s] = discuss.Place{Card: p.card, Title: words, HTML: html, Names: p.names, Audience: access.Everybody}
			}
		}
	}
	if len(articles) == 0 {
		return out, nil
	}
	cards, err := x.articles.Resolve(ctx, v, articles)
	for _, a := range articles {
		if c, ok := cards[a]; ok {
			out[discuss.Spot{About: a}] = discuss.Place{Card: c, Title: c.Title, Audience: access.Everybody}
		}
	}
	return out, err
}

// note returns the card of a note for its author, and for a person with a link to it.
func (x rooms) note(ctx context.Context, v access.Viewer, about ref.Ref) (ref.Card, error) {
	if secret := discuss.Key(ctx); secret != "" {
		n, err := x.notes.Linked(ctx, secret)
		if err == nil && about == ref.Of(ref.Note, n.ID) {
			return ref.Card{Ref: about, Title: titled(n.Title, n.Day), URL: "/n/" + secret, Author: n.Author.ID}, nil
		}
		if err != nil && errs.KindOf(err) != errs.NotFound {
			return ref.Card{}, err
		}
	}
	number, ok := about.ID()
	if !ok {
		return ref.Card{}, noNote
	}
	n, err := x.notes.Get(ctx, v, number)
	if err != nil {
		return ref.Card{}, err
	}
	if !n.Deleted.IsZero() {
		return ref.Card{}, noNote
	}
	return ref.Card{Ref: about, Title: titled(n.Title, n.Day()), URL: "/notes/" + number.String(), Author: v.User}, nil
}

// titled returns the title of a note. The page of a day has none.
func titled(title string, day time.Time) string {
	if title == "" && !day.IsZero() {
		return day.Format(time.DateOnly)
	}
	return title
}

var noNote = errs.New(errs.NotFound, "there is no such note")

// prompts is a page of a book that can have prompts at its end.
type prompts struct {
	card  ref.Card
	text  string
	names []ref.Ref
}

// page returns a page with exercises. Another page has no prompts, and the result has no text.
func (x rooms) page(ctx context.Context, v access.Viewer, about ref.Ref) (p prompts, err error) {
	f, e, err := present(ctx, x.content, about, noSection)
	if errs.KindOf(err) == errs.NotFound {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	at, ok := e.Section(f.Name)
	if !ok || at.Section.Kind != "exercises" {
		return p, nil
	}
	p.card = f.Card
	if p.text, _, err = x.content.Section(ctx, e, f.Name, v.Lang); err != nil {
		return p, err
	}
	p.names, err = x.content.Names(ctx, f.Ref)
	return p, err
}

// work returns the last text of the viewer about an exercise for the form of a question.
func work(exercises *practice.Service) func(r *http.Request, exercise ref.Ref) (string, error) {
	return func(r *http.Request, exercise ref.Ref) (string, error) {
		list, err := exercises.History(r.Context(), access.From(r.Context()), exercise)
		for _, a := range list {
			if strings.TrimSpace(a.Text) != "" {
				return a.Text, err
			}
		}
		return "", err
	}
}

// attempt returns the work of the viewer on an exercise, for a check by other people. The text is empty when the work is not finished, and when the person looked at the solution first.
func attempt(exercises *practice.Service) func(ctx context.Context, x id.ID) (discuss.Attempt, error) {
	return func(ctx context.Context, x id.ID) (discuss.Attempt, error) {
		a, err := exercises.Get(ctx, access.From(ctx), x)
		if err != nil {
			return discuss.Attempt{}, err
		}
		if a.Finished.IsZero() || a.Looked {
			a.Text = ""
		}
		return discuss.Attempt{Exercise: a.Exercise, Text: a.Text, Hint: a.Hint}, nil
	}
}

// passage returns the text of a thing in the current edition of its book, for a report of an error.
func passage(content *library.Service) func(ctx context.Context, thing ref.Ref, lang string) (discuss.Passage, error) {
	return func(ctx context.Context, thing ref.Ref, lang string) (p discuss.Passage, err error) {
		f, e, err := present(ctx, content, thing, noSection)
		if errs.KindOf(err) == errs.NotFound {
			// The book can have a new edition without the thing, or the site has no such book.
			if e, err = content.Current(ctx, thing.Subject()); errs.KindOf(err) == errs.NotFound {
				return p, nil
			}
			if err != nil {
				return p, err
			}
			return discuss.Passage{Edition: e.Info.Edition}, nil
		}
		if err != nil {
			return p, err
		}
		p.Edition = e.Info.Edition
		if thing.Kind == ref.Section {
			at, ok := e.Section(f.Name)
			if !ok {
				return p, nil
			}
			text, in, err := content.Section(ctx, e, at.Section.Path, lang)
			if err != nil {
				return p, err
			}
			p.Lang, p.Text, p.Sum = in, library.Words(text), library.Sum(e.Text(at.Section.Title, in), text)
			return p, nil
		}
		i, err := content.Item(ctx, e, f.Name)
		if err != nil {
			return p, err
		}
		text, in, err := content.Section(ctx, e, i.Section, lang)
		if err != nil {
			return p, err
		}
		block := library.Block(text, i.Label)
		all := []string{e.Text(i.Title, in), block}
		// An error can be in the solution too.
		for _, kind := range i.Answers {
			answer, _, err := content.Answer(ctx, e, i.Label, kind, lang)
			if err != nil {
				return p, err
			}
			all = append(all, answer)
		}
		p.Lang, p.Text, p.Sum = in, library.Words(block), library.Sum(all...)
		return p, nil
	}
}

// source says where a thing is in the source of its book, for an issue there.
func source(content *library.Service) func(ctx context.Context, thing ref.Ref) (discussweb.Source, error) {
	return func(ctx context.Context, thing ref.Ref) (discussweb.Source, error) {
		f, e, err := present(ctx, content, thing, noSection)
		if errs.KindOf(err) == errs.NotFound {
			return discussweb.Source{}, nil
		}
		if err != nil {
			return discussweb.Source{}, err
		}
		s := discussweb.Source{URL: e.Info.Source.URL}
		if thing.Kind == ref.Section {
			if at, ok := e.Section(f.Name); ok {
				s.Section = at.Section.Path
			}
			return s, nil
		}
		i, err := content.Item(ctx, e, f.Name)
		s.Label, s.Section = i.Label, i.Section
		return s, err
	}
}
