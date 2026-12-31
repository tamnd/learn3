// Package review has the cards of a person, and says which ones they see today.
//
// A card is about a thing in a book, or it is a block in a note of the person. The package does not know the books and the notes: the program gives it the texts. After each answer, the schedule FSRS-6 says when the card comes back. A person chooses minutes for a day and not a number of cards, and what does not fit waits. Nobody else sees the cards or the answers.
package review

import (
	"context"
	"embed"
	"encoding/json/v2"
	"io/fs"
	"math"
	"slices"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/job"
	"github.com/tamnd/learn3/pace"
	"github.com/tamnd/learn3/ref"
)

//go:embed migrations/*.sql
var files embed.FS

const (
	mostCards = 20000 // of one person
	mostAdd   = 50    // at once
	pageSize  = 30
	offTime   = 30 * 24 * time.Hour // how long a card waits for its note, as long as a note is in the bin
)

// Face is what a page shows of a card. The two sides are HTML.
type Face struct {
	Source ref.Ref `json:"source"` // with the name that it has now
	Title  string  `json:"title,omitzero"`
	Place  string  `json:"place,omitzero"` // where the thing is, in short words
	URL    string  `json:"url,omitzero"`
	Front  string  `json:"front"`
	Back   string  `json:"back"`
	Lang   string  `json:"lang,omitzero"` // of a text from a book, when it is known
}

// Sides are the two texts of a card in a note, as Markdown.
type Sides struct{ Front, Back string }

// Options has what the service needs from the program.
type Options struct {
	// Faces returns the cards for things in books, in a language. A thing that is gone, or that can have no card, is absent. Without it, there are only the cards in notes.
	Faces func(ctx context.Context, lang string, sources ...ref.Ref) (map[ref.Ref]Face, error)

	// Names gives the current and the old names of things in books, each with the reference from the call that it belongs to. Without it, each thing has one name.
	Names func(ctx context.Context, refs ...ref.Ref) (map[ref.Ref]ref.Ref, error)

	// Current returns the current names of things in books. A thing that is gone is absent. Without it, all of them are there.
	Current func(ctx context.Context, refs ...ref.Ref) (map[ref.Ref]ref.Ref, error)

	// Note returns the cards in a note in the order of the text. It returns none for a note that is gone or in the bin. Without it, there are no cards from notes.
	Note func(ctx context.Context, person, note id.ID) ([]Sides, error)

	// Cards gives the titles of notes, and of the things that the text of a card names.
	Cards ref.Lookup

	// Subject is the subject of a name in the text of a card, as "math".
	Subject string

	// Math draws the formulas in the text of a card.
	Math doc.Math

	// Scheduler says when a card comes back. The default is FSRS.
	Scheduler Scheduler

	// Pace is the speed of a person. Each change uses 1. The default is 120 in a minute, and 240 at once.
	Pace *pace.Limiter

	// IDs makes the ids. All features of one app share it.
	IDs *id.Source

	Now func() time.Time
}

// Service has all actions on cards.
type Service struct {
	db      *db.DB
	opt     Options
	profile doc.Profile
	html    doc.Renderer
}

func same(_ context.Context, refs ...ref.Ref) (map[ref.Ref]ref.Ref, error) {
	out := make(map[ref.Ref]ref.Ref, len(refs))
	for _, r := range refs {
		out[r] = r
	}
	return out, nil
}

// New returns the service.
func New(d *db.DB, opt Options) (*Service, error) {
	if opt.Names == nil {
		opt.Names = same
	}
	if opt.Current == nil {
		opt.Current = same
	}
	if opt.Scheduler == nil {
		opt.Scheduler = FSRS()
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.Pace == nil {
		opt.Pace = &pace.Limiter{PerMinute: 120, Burst: 240}
	}
	if opt.IDs == nil {
		var err error
		if opt.IDs, err = id.NewSource(0, opt.Now); err != nil {
			return nil, err
		}
	}
	return &Service{db: d, opt: opt, profile: doc.Note.In(opt.Subject), html: doc.Renderer{Math: opt.Math}}, nil
}

// Name returns "review".
func (s *Service) Name() string { return "review" }

// Migrations returns the tables.
func (s *Service) Migrations() fs.FS { return files }

func (s *Service) now() time.Time { return s.opt.Now().UTC().Truncate(time.Millisecond) }

var (
	errSignIn = errs.New(errs.SignIn, "sign in to use cards")
	errGone   = errs.New(errs.NotFound, "this card does not exist, or you cannot see it")
	errNone   = errs.New(errs.NotFound, "there is nothing here to make a card from")
)

func (s *Service) may(v access.Viewer) error {
	if !v.SignedIn() {
		return errSignIn
	}
	return s.opt.Pace.Person(v.User, 1)
}

// Card is a card with its place in the schedule.
type Card struct {
	ID     id.ID   `json:"id"`
	Source ref.Ref `json:"source"`
	Note   bool    `json:"note,omitzero"` // the card is in a note, and changes with it
	Memory

	front, back string
}

type row struct {
	ID     id.ID
	Person id.ID
	Source ref.Ref
	Front  string
	Back   string
	Memory
	Off time.Time
}

const columns = "id, person, source, front, back, state, stability, difficulty, days, reps, lapses, steps, last, due, off"

func (x row) card() Card {
	return Card{ID: x.ID, Source: x.Source, Note: x.Front != "", Memory: x.Memory, front: x.Front, back: x.Back}
}

func (s *Service) insert(tx *db.Tx, x row) (int64, error) {
	return tx.Exec("INSERT INTO review_card ("+columns+") VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING",
		x.ID, x.Person, x.Source, x.Front, x.Back, int(x.State), x.Stability, x.Difficulty, x.Days, x.Reps, x.Lapses, x.Steps, x.Last, x.Due, x.Off)
}

// store writes the schedule of a card.
func store(tx *db.Tx, x row) error {
	_, err := tx.Exec("UPDATE review_card SET state = ?, stability = ?, difficulty = ?, days = ?, reps = ?, lapses = ?, steps = ?, last = ?, due = ? WHERE id = ?",
		int(x.State), x.Stability, x.Difficulty, x.Days, x.Reps, x.Lapses, x.Steps, x.Last, x.Due, x.ID)
	return err
}

// names returns the names of things as texts, and the thing of each name.
func (s *Service) names(ctx context.Context, refs ...ref.Ref) (map[ref.Ref]ref.Ref, []string, error) {
	all, err := s.opt.Names(ctx, refs...)
	keys := make([]string, 0, len(all))
	for r := range all {
		keys = append(keys, r.String())
	}
	return all, keys, err
}

// Add makes cards for things in books, and says how many are new. A thing that has a card already keeps it.
func (s *Service) Add(ctx context.Context, v access.Viewer, sources ...ref.Ref) (int, error) {
	if len(sources) == 0 {
		return 0, errs.Field("source", "choose at least one card")
	}
	if len(sources) > mostAdd {
		return 0, errs.Field("source", "add at most %d cards at once", mostAdd)
	}
	if err := s.may(v); err != nil {
		return 0, err
	}
	if s.opt.Faces == nil {
		return 0, errNone
	}
	faces, err := s.opt.Faces(ctx, "", sources...)
	if err != nil {
		return 0, err
	}
	var list []ref.Ref
	for _, r := range sources {
		f, ok := faces[r]
		if !ok {
			return 0, errNone
		}
		if !slices.Contains(list, f.Source) {
			list = append(list, f.Source)
		}
	}
	n := 0
	names, keys, err := s.names(ctx, list...)
	if err != nil {
		return 0, err
	}
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		n = 0
		has, err := tx.All[row]("SELECT "+columns+" FROM review_card WHERE person = ? AND front = '' AND source {{in texts}}", v.User, db.List(keys))
		if err != nil {
			return err
		}
		all, err := tx.One[int]("SELECT COUNT(*) FROM review_card WHERE person = ?", v.User)
		if err != nil {
			return err
		}
		if all+len(list) > mostCards {
			return errs.New(errs.TooLarge, "you have %d cards, and there is no place for more. Remove some first", all)
		}
		for _, r := range list {
			if slices.ContainsFunc(has, func(x row) bool { return names[x.Source] == r }) {
				continue // perhaps under an old name
			}
			k, err := s.insert(tx, row{ID: s.opt.IDs.Next(), Person: v.User, Source: r})
			if err != nil {
				return err
			}
			n += int(k)
		}
		return nil
	})
	return n, err
}

// Can returns the faces of the things in books that can be cards, in the order of the call and in the language of the viewer.
func (s *Service) Can(ctx context.Context, v access.Viewer, sources ...ref.Ref) ([]Face, error) {
	if s.opt.Faces == nil || len(sources) == 0 {
		return nil, nil
	}
	faces, err := s.opt.Faces(ctx, v.Lang, sources...)
	var out []Face
	for _, r := range sources {
		if f, ok := faces[r]; ok {
			out = append(out, f)
		}
	}
	return out, err
}

// Has says which things in books have a card of the viewer. For a visitor the result is empty.
func (s *Service) Has(ctx context.Context, v access.Viewer, sources ...ref.Ref) (map[ref.Ref]id.ID, error) {
	out := map[ref.Ref]id.ID{}
	if !v.SignedIn() || len(sources) == 0 {
		return out, nil
	}
	names, keys, err := s.names(ctx, sources...)
	if err != nil {
		return nil, err
	}
	list, err := s.rows(ctx, "person = ? AND front = '' AND source {{in texts}}", v.User, db.List(keys))
	for _, x := range list {
		out[names[x.Source]] = x.ID
	}
	return out, err
}

func (s *Service) rows(ctx context.Context, where string, args ...any) (list []row, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		list, err = tx.All[row]("SELECT "+columns+" FROM review_card WHERE "+where, args...)
		return err
	})
	return list, err
}

func one(tx *db.Tx, person, card id.ID) (row, error) {
	x, err := tx.One[row]("SELECT "+columns+" FROM review_card WHERE id = ? AND person = ? AND off = 0", card, person)
	if errs.KindOf(err) == errs.NotFound {
		err = errGone
	}
	return x, err
}

// Get returns one card of the viewer.
func (s *Service) Get(ctx context.Context, v access.Viewer, card id.ID) (Card, error) {
	if !v.SignedIn() {
		return Card{}, errSignIn
	}
	var x row
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		x, err = one(tx, v.User, card)
		return err
	})
	return x.card(), err
}

// Remove deletes a card with its answers. A card in a note goes away with its block in the note.
func (s *Service) Remove(ctx context.Context, v access.Viewer, card id.ID) error {
	if err := s.may(v); err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		x, err := one(tx, v.User, card)
		if err != nil {
			return err
		}
		if x.Front != "" {
			return errs.New(errs.Conflict, "this card is in a note. Take it out of the note, and it goes away")
		}
		return forget(tx, x)
	})
}

// forget deletes a card and its answers, and tells the others.
func forget(tx *db.Tx, x row) error {
	if _, err := tx.Exec("DELETE FROM review_log WHERE card = ?", x.ID); err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM review_card WHERE id = ?", x.ID); err != nil {
		return err
	}
	return tell(tx, x)
}

// List is a part of the cards of a person, the newest first.
type List struct {
	Cards []Card
	Next  id.ID // give it to the next call. It is zero at the end
}

// List returns the cards of a person. Give it the Next of the last call, or zero.
func (s *Service) List(ctx context.Context, v access.Viewer, before id.ID) (List, error) {
	if !v.SignedIn() {
		return List{}, errSignIn
	}
	if before == 0 {
		before = math.MaxInt64
	}
	list, err := s.rows(ctx, "person = ? AND off = 0 AND id < ? ORDER BY id DESC LIMIT ?", v.User, before, pageSize+1)
	out := List{Cards: []Card{}}
	for i, x := range list {
		if i == pageSize {
			out.Next = list[i-1].ID
			break
		}
		out.Cards = append(out.Cards, x.card())
	}
	return out, err
}

// Faces returns the texts of cards as HTML. A card with a source that is gone is absent.
func (s *Service) Faces(ctx context.Context, v access.Viewer, look doc.View, cards ...Card) (map[id.ID]Face, error) {
	var books, notes []ref.Ref
	for _, c := range cards {
		list := &books
		if c.Note {
			list = &notes
		}
		if !slices.Contains(*list, c.Source) {
			*list = append(*list, c.Source)
		}
	}
	out := make(map[id.ID]Face, len(cards))
	var faces map[ref.Ref]Face
	var titles map[ref.Ref]ref.Card
	var err error
	if len(books) > 0 && s.opt.Faces != nil {
		if faces, err = s.opt.Faces(ctx, v.Lang, books...); err != nil {
			return nil, err
		}
	}
	if len(notes) > 0 && s.opt.Cards != nil {
		if titles, err = s.opt.Cards(access.With(ctx, v), notes); err != nil {
			return nil, err
		}
	}
	var texts []*string
	var own []*Face
	for _, c := range cards {
		if !c.Note {
			if f, ok := faces[c.Source]; ok {
				out[c.ID] = f
			}
			continue
		}
		f := &Face{Source: c.Source, Title: titles[c.Source].Title, URL: titles[c.Source].URL}
		for _, x := range []struct {
			text string
			to   *string
		}{{c.front, &f.Front}, {c.back, &f.Back}} {
			d, _ := doc.Parse(x.text, s.profile)
			*x.to, _ = s.html.Render(d)
			texts = append(texts, x.to)
		}
		own = append(own, f)
	}
	if err := doc.Finish(access.With(ctx, v), s.opt.Cards, look, texts...); err != nil {
		return nil, err
	}
	i := 0
	for _, c := range cards {
		if c.Note {
			out[c.ID] = *own[i]
			i++
		}
	}
	return out, nil
}

// Subscribe follows the notes.
func (s *Service) Subscribe(b *event.Bus) {
	kinds := []string{"account.erased"}
	if s.opt.Note != nil {
		kinds = append(kinds, "note.created", "note.edited", "note.deleted")
	}
	b.On("review", kinds, s.hear)
}

// hear gets an event. A second time gives the same rows.
func (s *Service) hear(ctx context.Context, e event.Event) error {
	if e.Kind == "account.erased" {
		// The event of a note can come here after the data of the person is gone, so delete it once more.
		return s.db.Write(ctx, func(tx *db.Tx) error { return s.Erase(tx, e.Author) })
	}
	note, ok := e.Object.ID()
	if !ok {
		return nil
	}
	want, err := s.opt.Note(ctx, e.Author, note)
	if err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		has, err := tx.All[row]("SELECT "+columns+" FROM review_card WHERE person = ? AND source = ? ORDER BY off, id", e.Author, e.Object)
		if err != nil {
			return err
		}
		return s.follow(tx, e.Author, e.Object, has, want)
	})
}

// follow makes the cards of a note the same as its blocks. A card keeps its schedule when the person corrects one side of it, moves it, or takes it out and puts it back.
func (s *Service) follow(tx *db.Tx, person id.ID, note ref.Ref, has []row, want []Sides) error {
	from := match(has, want)
	for i, w := range want {
		k := from[i]
		if k < 0 {
			if _, err := s.insert(tx, row{ID: s.opt.IDs.Next(), Person: person, Source: note, Front: w.Front, Back: w.Back}); err != nil {
				return err
			}
			continue
		}
		if x := has[k]; x.Front != w.Front || x.Back != w.Back || !x.Off.IsZero() {
			if _, err := tx.Exec("UPDATE review_card SET front = ?, back = ?, off = 0 WHERE id = ?", w.Front, w.Back, x.ID); err != nil {
				return err
			}
		}
	}
	for k, x := range has {
		if x.Off.IsZero() && !slices.Contains(from, k) {
			if _, err := tx.Exec("UPDATE review_card SET off = ? WHERE id = ?", s.now(), x.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// match finds the old card for each block, or -1. First it looks for the same card, then for the same question, then for the same answer. When one block and one card are left, they belong together.
func match(has []row, want []Sides) []int {
	from := make([]int, len(want))
	for i := range from {
		from[i] = -1
	}
	for _, alike := range []func(row, Sides) bool{
		func(x row, w Sides) bool { return x.Front == w.Front && x.Back == w.Back },
		func(x row, w Sides) bool { return x.Front == w.Front },
		func(x row, w Sides) bool { return x.Back == w.Back },
	} {
		for i, w := range want {
			if from[i] >= 0 {
				continue
			}
			for k, x := range has {
				if alike(x, w) && !slices.Contains(from, k) {
					from[i] = k
					break
				}
			}
		}
	}
	block, blocks := slices.Index(from, -1), 0
	for _, k := range from {
		if k < 0 {
			blocks++
		}
	}
	card, cards := -1, 0
	for k, x := range has {
		if x.Off.IsZero() && !slices.Contains(from, k) {
			card = k
			cards++
		}
	}
	if blocks == 1 && cards == 1 {
		from[block] = card
	}
	return from
}

// Jobs has the work that deletes the cards that went away from their notes long ago.
func (s *Service) Jobs() []job.Job {
	return []job.Job{{Name: "review.off", When: job.Daily(3, 55), Run: func(ctx context.Context) error {
		return s.db.Write(ctx, func(tx *db.Tx) error {
			list, err := tx.All[row]("SELECT "+columns+" FROM review_card WHERE off > 0 AND off < ? LIMIT 5000", s.now().Add(-offTime))
			if err != nil {
				return err
			}
			for _, x := range list {
				if err := forget(tx, x); err != nil {
					return err
				}
			}
			return nil
		})
	}}}
}

// Export writes the cards, the answers and the settings of a person.
func (s *Service) Export(ctx context.Context, person id.ID, f *archive.Folder) error {
	list, err := s.rows(ctx, "person = ? AND off = 0 ORDER BY id", person)
	if err != nil {
		return err
	}
	type card struct {
		Card
		Front string `json:"front,omitzero"`
		Back  string `json:"back,omitzero"`
	}
	cards := make([]card, len(list))
	for i, x := range list {
		cards[i] = card{x.card(), x.Front, x.Back}
	}
	if err := f.JSON("cards.json", cards); err != nil {
		return err
	}
	type answer struct {
		Card  id.ID     `json:"card"`
		Grade Grade     `json:"grade"`
		At    time.Time `json:"at"`
		Took  int       `json:"took"`
	}
	answers := []answer{}
	var set Settings
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		if set, err = settings(tx, person); err != nil {
			return err
		}
		answers, err = tx.All[answer]("SELECT card, grade, at, took FROM review_log WHERE person = ? ORDER BY id", person)
		return err
	})
	if err != nil {
		return err
	}
	if err := f.JSON("answers.json", answers); err != nil {
		return err
	}
	return f.JSON("settings.json", set)
}

// Erase deletes everything about a person.
func (s *Service) Erase(tx *db.Tx, person id.ID) error {
	for _, q := range []string{"DELETE FROM review_log WHERE person = ?", "DELETE FROM review_card WHERE person = ?", "DELETE FROM review_setting WHERE person = ?"} {
		if _, err := tx.Exec(q, person); err != nil {
			return err
		}
	}
	return nil
}

// Details is the data of the event review.done.
type Details struct {
	Grade Grade `json:"grade"`
}

// tell writes an event with the last answer to a card. When there is no answer any more, the event is review.deleted.
func tell(tx *db.Tx, x row) error {
	e := event.Event{Kind: "review.deleted", Actor: x.Person, Object: ref.Of(ref.Flashcard, x.ID), Author: x.Person}
	if x.Front == "" {
		e.About = []ref.Ref{x.Source}
	}
	last, err := tx.One[struct {
		Grade Grade
		At    time.Time
	}]("SELECT grade, at FROM review_log WHERE card = ? ORDER BY id DESC LIMIT 1", x.ID)
	if errs.KindOf(err) == errs.NotFound {
		return event.Append(tx, e, nil)
	}
	if err != nil {
		return err
	}
	e.Kind, e.At = "review.done", last.At
	return event.Append(tx, e, Details{last.Grade})
}

func (m Memory) json() (string, error) {
	b, err := json.Marshal(m)
	return string(b), err
}
