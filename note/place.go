package note

import (
	"context"
	"encoding/json/v2"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// Place says what a note is about: a theorem, a section or a concept, or some words in its text.
//
// The words can move or change with a new edition. So the place has the block and the words, and not a number of characters. The reader looks for the words again each time.
type Place struct {
	Ref    ref.Ref `json:"ref"`             // the smallest thing with a name that has the words
	Quote  string  `json:"quote,omitzero"`  // the words, or empty when the note is about the whole thing. A formula is its TeX between dollar signs
	Before string  `json:"before,omitzero"` // some words before and after, for a quote that is there more than once
	After  string  `json:"after,omitzero"`
	Lang   string  `json:"lang,omitzero"` // the language of the words

	// Finish fills the rest. They are empty when the thing is gone.
	Title string `json:"title,omitzero"`
	URL   string `json:"url,omitzero"`
	HTML  string `json:"html,omitzero"` // the quote with its formulas
}

const (
	// MaxQuote is the largest number of characters in a quote.
	MaxQuote = 1000

	maxAround = 100
	maxPlaces = 200 // notes on one page
)

// words is the part of a place that is stored as JSON.
type words struct {
	Quote  string `json:"quote,omitzero"`
	Before string `json:"before,omitzero"`
	After  string `json:"after,omitzero"`
	Lang   string `json:"lang,omitzero"`
}

// check looks at the size of the words.
func (p Place) check() error {
	if n := utf8.RuneCountInString(p.Quote); n > MaxQuote {
		return errs.Field("quote", "a quote has at most %d characters, and this one has %d", MaxQuote, n)
	}
	around := max(utf8.RuneCountInString(p.Before), utf8.RuneCountInString(p.After))
	if all := p.Quote + p.Before + p.After + p.Lang; around > maxAround || len(p.Lang) > 20 || !utf8.ValidString(all) || strings.ContainsRune(all, 0) {
		return errs.Field("place", "the place of this note is not correct")
	}
	return nil
}

// where checks the place of a new note, and returns the name of the thing.
func (s *Service) where(ctx context.Context, v access.Viewer, p Place) (thing string, err error) {
	if err := p.check(); err != nil {
		return "", err
	}
	if s.opt.Cards == nil {
		return p.Ref.Key, nil
	}
	cards, err := s.opt.Cards(access.With(ctx, v), []ref.Ref{p.Ref})
	if err != nil {
		return "", err
	}
	card, ok := cards[p.Ref]
	if !ok {
		return "", errs.Field("ref", "there is no such place to write a note on")
	}
	return card.Heading(), nil
}

// put gives a new note its place.
func (n *row) put(p Place) error {
	b, err := json.Marshal(words{strings.TrimSpace(p.Quote), p.Before, p.After, p.Lang})
	n.About, n.Place = p.Ref, string(b)
	return err
}

// place returns the place of a note, or nil.
func (n row) place() *Place {
	if n.About.IsZero() {
		return nil
	}
	var w words
	_ = json.Unmarshal([]byte(n.Place), &w) // put made it
	return &Place{Ref: n.About, Quote: w.Quote, Before: w.Before, After: w.After, Lang: w.Lang}
}

// first is the start of a note for a list. A note without a text has the words that it belongs to.
func (s *Service) first(n row, w written) string {
	if p := n.place(); w.start == "" && p != nil {
		return s.html.Quote(p.Quote)
	}
	return w.start
}

// At returns the place of a note about a whole thing, with its title and its address.
func (s *Service) At(ctx context.Context, v access.Viewer, thing ref.Ref) (*Place, error) {
	n := Note{Place: &Place{Ref: thing}}
	if _, err := s.where(ctx, v, *n.Place); err != nil {
		return nil, err
	}
	err := s.places(ctx, v, []*Note{&n})
	return n.Place, err
}

// names returns the references and the old names of the same things. Each one leads to the reference that the caller gave.
func (s *Service) names(ctx context.Context, refs []ref.Ref) (map[ref.Ref]ref.Ref, error) {
	if s.opt.Names != nil {
		return s.opt.Names(ctx, refs...)
	}
	out := map[ref.Ref]ref.Ref{}
	for _, r := range refs {
		out[r] = r
	}
	return out, nil
}

func texts(names map[ref.Ref]ref.Ref) any {
	var list []string
	for r := range names {
		list = append(list, r.String())
	}
	slices.Sort(list)
	return db.List(list)
}

// About returns the notes of the viewer about a thing, also those that have an old name of it.
func (s *Service) About(ctx context.Context, v access.Viewer, thing ref.Ref, before id.ID) (List, error) {
	names, err := s.names(ctx, []ref.Ref{thing})
	if err != nil {
		return List{}, err
	}
	return s.list(ctx, v, before, "t.deleted = 0 AND t.about {{in texts}}", texts(names))
}

// On returns the notes of the viewer on the things of a page with their texts, the oldest first. What they understood is not there, because Understood has it. The place of each note has the reference that the caller gave, also when the note has an old name of the thing.
func (s *Service) On(ctx context.Context, v access.Viewer, things []ref.Ref) ([]Note, error) {
	return s.on(ctx, v, things, "t.kind <> ?", string(Understood))
}

func (s *Service) on(ctx context.Context, v access.Viewer, things []ref.Ref, where string, args ...any) ([]Note, error) {
	if !v.SignedIn() || len(things) == 0 {
		return nil, nil
	}
	names, err := s.names(ctx, things)
	if err != nil {
		return nil, err
	}
	var rows []row
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		rows, err = tx.All[row]("SELECT "+columns+" FROM note_note t WHERE t.author = ? AND t.about {{in texts}} AND t.deleted = 0 AND "+where+" ORDER BY t.id LIMIT ?", append(append([]any{v.User, texts(names)}, args...), maxPlaces)...)
		return err
	})
	if err != nil {
		return nil, err
	}
	out := make([]Note, 0, len(rows))
	for _, n := range rows {
		if err := s.renew(&n); err != nil {
			return nil, err
		}
		n.About = names[n.About]
		out = append(out, n.note())
	}
	return out, nil
}

// Understand stores what a person understood of a section. A second text for the same section takes the place of the first one, which stays in the old versions.
func (s *Service) Understand(ctx context.Context, v access.Viewer, section ref.Ref, text string) (Note, error) {
	has, err := s.Understood(ctx, v, section)
	if err != nil {
		return Note{}, err
	}
	if len(has) == 0 {
		return s.Create(ctx, v, Draft{Text: text, Place: &Place{Ref: section}, Kind: Understood})
	}
	n := has[len(has)-1]
	if strings.TrimSpace(text) == "" {
		return n, s.Delete(ctx, v, n.ID)
	}
	return s.Save(ctx, v, n.ID, Save{Version: n.Version, Text: &text})
}

// Understood returns what the viewer understood of some sections, in the order of the call and with the texts.
func (s *Service) Understood(ctx context.Context, v access.Viewer, sections ...ref.Ref) ([]Note, error) {
	list, err := s.on(ctx, v, sections, "t.kind = ?", string(Understood))
	slices.SortStableFunc(list, func(a, b Note) int {
		return slices.Index(sections, a.Place.Ref) - slices.Index(sections, b.Place.Ref)
	})
	return list, err
}

// maxSentences is far above what a person writes, and it keeps the answer small enough.
const maxSentences = 3000

// Sentences returns all that the viewer understood, the newest first and with the texts. After 3000 of them, the oldest are absent.
func (s *Service) Sentences(ctx context.Context, v access.Viewer) ([]Note, error) {
	if !v.SignedIn() {
		return nil, errs.New(errs.SignIn, "sign in to see your notes")
	}
	var rows []row
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		rows, err = tx.All[row]("SELECT "+columns+" FROM note_note t WHERE t.author = ? AND t.kind = ? AND t.deleted = 0 ORDER BY t.id DESC LIMIT ?", v.User, string(Understood), maxSentences)
		return err
	})
	if err != nil {
		return nil, err
	}
	out := make([]Note, len(rows))
	for i := range rows {
		if err := s.renew(&rows[i]); err != nil {
			return nil, err
		}
		out[i] = rows[i].note()
	}
	return out, nil
}

// places fills the titles, the addresses and the quotes of the places.
func (s *Service) places(ctx context.Context, v access.Viewer, notes []*Note) error {
	var refs []ref.Ref
	for _, n := range notes {
		if n.Place != nil {
			refs = append(refs, n.Place.Ref)
			n.Place.HTML = s.html.Quote(n.Place.Quote)
		}
	}
	if len(refs) == 0 || s.opt.Cards == nil {
		return nil
	}
	cards, err := s.opt.Cards(access.With(ctx, v), refs)
	if err != nil {
		return err
	}
	for _, n := range notes {
		if n.Place != nil {
			c := cards[n.Place.Ref]
			n.Place.Title, n.Place.URL = c.Heading(), c.URL
		}
	}
	return nil
}
