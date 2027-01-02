package full

import (
	"context"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/doc/plain"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/library/libraryweb"
	"github.com/tamnd/learn3/note"
	"github.com/tamnd/learn3/post"
	"github.com/tamnd/learn3/post/postweb"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/rhythm"
	"github.com/tamnd/learn3/share"
	"github.com/tamnd/learn3/share/shareweb"
)

// taught says what a person learned, for the cards that they share.
type taught struct {
	reached
	days  *rhythm.Service // nil when the site does not have it
	posts bool            // the site has posts
	books func() *libraryweb.Web
	word  func(r *http.Request) func(kind string) string
}

// has says whether the site has what a card of a kind needs.
func (x taught) has(kind share.Kind) bool {
	switch kind {
	case share.Sentence:
		return x.notes != nil && x.content != nil
	case share.Chapter, share.Book:
		return x.known != nil
	case share.Week:
		return x.days != nil
	}
	return false
}

// address returns the page that makes a card about a thing, or nothing when the site has no such cards.
func (x taught) address(kind share.Kind, about ref.Ref) string {
	if !x.has(kind) {
		return ""
	}
	return shareweb.Card(kind, about)
}

func (x taught) learned(r *http.Request, kind share.Kind, about ref.Ref) (out shareweb.Learned, err error) {
	ctx, v := r.Context(), access.From(r.Context())
	none := errs.New(errs.NotFound, "this page does not exist")
	if !x.has(kind) {
		return out, none
	}
	if kind == share.Week {
		return x.week(ctx, v, x.word(r))
	}
	if (kind == share.Book) != (about.Kind == ref.Volume) {
		return out, none
	}
	spots, err := x.books().Spots(r, []ref.Ref{about})
	if err != nil {
		return out, err
	}
	s, ok := spots[about]
	if !ok {
		return out, none
	}
	out.Look, out.Book = s.Cover.Look, s.Plain
	if kind == share.Sentence {
		out.Number, out.Name = s.Number, s.Section
		list, err := x.notes.Understood(ctx, v, about)
		if err != nil {
			return out, err
		}
		if len(list) == 0 {
			return out, errs.Field("about", "write what you understood first")
		}
		if out.Sentence, err = x.line(ctx, v, x.word(r), &list[0]); err != nil {
			return out, err
		}
		if x.posts {
			out.Post = postweb.Write(post.Understood, about, list[0].Text)
		}
		if x.known == nil {
			return out, nil
		}
		in, err := x.extent(ctx, about)
		if err != nil {
			return out, err
		}
		out.Tiles, err = x.tiles(ctx, v, in.steps)
		return out, err
	}
	if out.Name = s.Plain; kind == share.Chapter {
		out.Number, out.Name = s.Chapter, s.In
	}
	facts, last, err := x.finished(ctx, v, about)
	if err != nil {
		return out, err
	}
	if facts == nil {
		return out, errs.Field("about", "you did not read all of this yet")
	}
	out.Tiles, out.Sections, out.Concepts, out.Exercises, out.To = facts.Tiles, facts.Sections, facts.Concepts, facts.Exercises, last.In(v.Location())
	if x.posts {
		out.Post = postweb.Write(post.Finished, about, "")
	}
	return out, nil
}

// mostChoices is the largest number of sentences that a person can choose from for the card of a week.
const mostChoices = 12

// week returns the last seven days. The number of concepts is not in it, because it is only for the person.
func (x taught) week(ctx context.Context, v access.Viewer, word func(string) string) (out shareweb.Learned, err error) {
	out, said, err := x.worked(ctx, v)
	if err != nil {
		return out, err
	}
	if out.Days == 0 {
		return out, errs.Field("kind", "you have no day with work in this week")
	}
	for i := range said {
		if len(out.Sentences) == mostChoices {
			break
		}
		s, err := x.line(ctx, v, word, &said[i])
		if err != nil {
			return out, err
		}
		if s != "" {
			out.Sentences = append(out.Sentences, s)
		}
	}
	return out, nil
}

// worked counts the work of the last seven days, and returns the sentences that the person wrote in them. There is nothing in it when there is no day with work.
func (x taught) worked(ctx context.Context, v access.Viewer) (out shareweb.Learned, said []note.Note, err error) {
	state, err := x.days.Get(ctx, v)
	if err != nil {
		return out, nil, err
	}
	first, zone := state.Today-6, v.Location()
	tiles := []byte("0000000")
	for _, d := range state.Days {
		if first <= d && d <= state.Today {
			tiles[d-first] = '3'
			out.Days++
		}
	}
	if out.Days == 0 {
		return out, nil, nil
	}
	// The time is at noon, so that it has the same date in each part of the program.
	out.Tiles, out.To = string(tiles), state.Today.Start(zone).Add(12*time.Hour)
	from, to := first.Start(zone), (state.Today + 1).Start(zone)
	within := func(t time.Time) bool { return !t.Before(from) && t.Before(to) }
	if x.known != nil {
		read, err := x.known.Sections(ctx, v)
		if err != nil {
			return out, nil, err
		}
		for _, s := range read {
			if within(s.At) {
				out.Sections++
			}
		}
	}
	if x.exercises != nil {
		tries, err := x.exercises.Between(ctx, v, from, to)
		if err != nil {
			return out, nil, err
		}
		done := map[ref.Ref]bool{}
		for _, t := range tries {
			done[t.Exercise] = true
		}
		out.Exercises = len(done)
	}
	if x.notes == nil {
		return out, nil, nil
	}
	list, err := x.notes.Sentences(ctx, v)
	if err != nil {
		return out, nil, err
	}
	return out, slices.DeleteFunc(list, func(n note.Note) bool { return !within(n.At) }), nil
}

// line returns the text of a sentence without marks, and its formulas as plain text.
func (x taught) line(ctx context.Context, v access.Viewer, word func(string) string, n *note.Note) (string, error) {
	if err := x.notes.Finish(ctx, v, doc.View{Word: word}, n); err != nil {
		return "", err
	}
	text := []rune(strings.Join(strings.Fields(plain.Text(n.HTML, math.MaxInt)), " "))
	if len(text) > share.MaxTitle {
		text = append(text[:share.MaxTitle-1], '…')
	}
	return string(text), nil
}
