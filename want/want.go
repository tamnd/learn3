// Package want has what a person wants to learn, in their own order, and the books that they learned.
//
// A thing on the list is a reference, as a book, a section or a concept, or it has a title in the words of the person and perhaps an address of the web. The package does not know what a book is: a program says which kinds of things the list takes, and which things leave the list after an event. Nobody else sees the list. A person can show their shelf to others, which has the learned books and not the list.
package want

import (
	"context"
	"embed"
	"io/fs"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/pace"
	"github.com/tamnd/learn3/ref"
)

//go:embed migrations/*.sql
var files embed.FS

// The limits.
const (
	MaxItems   = 500  // on one list
	MaxLearned = 1000 // books of one person
	MaxTitle   = 200  // characters
	MaxAddress = 1000 // bytes
)

// Options has what the service needs from the program.
type Options struct {
	// Kinds has the kinds of things that the list takes. It is necessary.
	Kinds []ref.Kind

	// Cards says which things exist for the person in the context. It is necessary.
	Cards ref.Lookup

	// Names returns the current names of things. A thing that is gone is absent. Without it, no thing ever changes its name.
	Names func(ctx context.Context, things ...ref.Ref) (map[ref.Ref]ref.Ref, error)

	// Events has the kinds of the events after which things leave the list of the author, as "progress.read".
	Events []string

	// Ends returns the things that leave the list after an event, as the section that a person read. It is necessary when there are Events.
	Ends func(ctx context.Context, e event.Event) ([]ref.Ref, error)

	// Friends reports whether a person can send a thing to another one for their list. Without it, nobody can send anything.
	Friends func(ctx context.Context, from, to id.ID) (bool, error)

	// People has the people who send things. It is necessary when there is Friends.
	People access.People

	// IDs makes the ids. All features of one app share it.
	IDs *id.Source

	// Pace is the speed of a person. Each change uses 1. The default is 60 in a minute, and 120 at once.
	Pace *pace.Limiter

	Now func() time.Time
}

// Service has all actions on the list of a person.
type Service struct {
	db  *db.DB
	opt Options
}

// New returns the service.
func New(d *db.DB, opt Options) (*Service, error) {
	if len(opt.Kinds) == 0 || opt.Cards == nil || len(opt.Events) > 0 && opt.Ends == nil || opt.Friends != nil && opt.People == nil {
		return nil, errs.New(errs.Internal, "want: the options need Kinds and Cards, Ends for the Events, and People for the Friends")
	}
	if opt.Names == nil {
		opt.Names = func(_ context.Context, things ...ref.Ref) (map[ref.Ref]ref.Ref, error) {
			out := make(map[ref.Ref]ref.Ref, len(things))
			for _, x := range things {
				out[x] = x
			}
			return out, nil
		}
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.Pace == nil {
		opt.Pace = &pace.Limiter{PerMinute: 60, Burst: 120}
	}
	if opt.IDs == nil {
		var err error
		if opt.IDs, err = id.NewSource(0, opt.Now); err != nil {
			return nil, err
		}
	}
	return &Service{d, opt}, nil
}

// Name returns "want".
func (s *Service) Name() string { return "want" }

// Migrations returns the tables.
func (s *Service) Migrations() fs.FS { return files }

var (
	errSignIn = errs.New(errs.SignIn, "sign in to keep a list of what you want to learn")
	errGone   = errs.New(errs.NotFound, "this is not on your list")
)

func (s *Service) may(v access.Viewer) error {
	if !v.SignedIn() {
		return errSignIn
	}
	return s.opt.Pace.Person(v.User, 1)
}

// Item is a thing on the list. It has an Object, or a Title with or without an Address.
type Item struct {
	ID      id.ID     `json:"id"`
	Object  ref.Ref   `json:"object,omitzero"`
	Title   string    `json:"title,omitzero"`
	Address string    `json:"address,omitzero"`
	At      time.Time `json:"at"`
}

// Draft is a thing for the list.
type Draft struct {
	Object  ref.Ref `json:"object,omitzero"`
	Title   string  `json:"title,omitzero"`
	Address string  `json:"address,omitzero"`
}

// Learned is a book that a person learned.
type Learned struct {
	Object ref.Ref   `json:"object"`
	At     time.Time `json:"at"`
	Again  bool      `json:"again,omitzero"` // the person has it open once more
}

const columns = "id, object, title, address, at"

// current gives things the names that they have now. A thing that is gone keeps its old name.
func (s *Service) current(ctx context.Context, things []*ref.Ref) error {
	var all []ref.Ref
	for _, x := range things {
		if !x.IsZero() {
			all = append(all, *x)
		}
	}
	if len(all) == 0 {
		return nil
	}
	names, err := s.opt.Names(ctx, all...)
	for _, x := range things {
		if now, ok := names[*x]; ok {
			*x = now
		}
	}
	return err
}

// List returns what the viewer wants to learn, in their order.
func (s *Service) List(ctx context.Context, v access.Viewer) (list []Item, err error) {
	if !v.SignedIn() {
		return nil, errSignIn
	}
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		list, err = tx.All[Item]("SELECT "+columns+" FROM want_item WHERE person = ? ORDER BY place, id", v.User)
		return err
	})
	if err != nil {
		return nil, err
	}
	things := make([]*ref.Ref, len(list))
	for i := range list {
		things[i] = &list[i].Object
	}
	return list, s.current(ctx, things)
}

// Learned returns the books that the viewer learned, the last one first.
func (s *Service) Learned(ctx context.Context, v access.Viewer) ([]Learned, error) {
	if !v.SignedIn() {
		return nil, errSignIn
	}
	return s.had(ctx, v.User)
}

// had returns the learned books of a person. The caller asks who may see them.
func (s *Service) had(ctx context.Context, person id.ID) (list []Learned, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		list, err = tx.All[Learned]("SELECT object, at, again FROM want_learned WHERE person = ? ORDER BY at DESC, object", person)
		return err
	})
	if err != nil {
		return nil, err
	}
	things := make([]*ref.Ref, len(list))
	for i := range list {
		things[i] = &list[i].Object
	}
	return list, s.current(ctx, things)
}

// read checks a draft, and gives its object the name that it has now.
func (s *Service) read(ctx context.Context, d Draft) (Draft, error) {
	if !d.Object.IsZero() {
		if d.Title != "" || d.Address != "" {
			return d, errs.Field("title", "a thing of this site has its own title")
		}
		x, err := s.thing(ctx, d.Object)
		return Draft{Object: x}, err
	}
	d.Title, d.Address = strings.Join(strings.Fields(d.Title), " "), strings.TrimSpace(d.Address)
	switch {
	case d.Title == "":
		return d, errs.Field("title", "write what you want to learn")
	case utf8.RuneCountInString(d.Title) > MaxTitle:
		return d, errs.Field("title", "a title has at most %d characters", MaxTitle)
	case d.Address == "":
		return d, nil
	}
	if u, err := url.Parse(d.Address); err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" || len(d.Address) > MaxAddress {
		return d, errs.Field("address", "an address begins with https:// and has at most %d characters", MaxAddress)
	}
	return d, nil
}

// thing returns the current name of a thing that the list takes.
func (s *Service) thing(ctx context.Context, x ref.Ref) (ref.Ref, error) {
	none := errs.Field("object", "there is nothing with the name %s", x)
	if !slices.Contains(s.opt.Kinds, x.Kind) {
		return x, none
	}
	if err := s.current(ctx, []*ref.Ref{&x}); err != nil {
		return x, err
	}
	cards, err := s.opt.Cards(ctx, []ref.Ref{x})
	if err == nil && cards[x].URL == "" {
		err = none
	}
	return x, err
}

// Add puts a thing at the end of the list. A thing that is there already stays at its place.
func (s *Service) Add(ctx context.Context, v access.Viewer, d Draft) (i Item, err error) {
	if err := s.may(v); err != nil {
		return i, err
	}
	if d, err = s.read(ctx, d); err != nil {
		return i, err
	}
	old, offered := []ref.Ref{d.Object}, []ref.Ref{d.Object}
	if !d.Object.IsZero() {
		if old, err = s.names(ctx, v.User, items, d.Object); err != nil {
			return i, err
		}
		if offered, err = s.names(ctx, v.User, offers, d.Object); err != nil {
			return i, err
		}
	}
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		if !d.Object.IsZero() {
			if err := answer(tx, v.User, offered); err != nil {
				return err
			}
			i, err = tx.One[Item]("SELECT "+columns+" FROM want_item WHERE person = ? AND object = ?", v.User, old[0])
			if errs.KindOf(err) != errs.NotFound {
				i.Object = d.Object
				return err
			}
		}
		n, err := tx.One[int]("SELECT COUNT(*) FROM want_item WHERE person = ?", v.User)
		if err != nil {
			return err
		}
		if n >= MaxItems {
			return errs.New(errs.Conflict, "your list is full. It takes %d things", MaxItems)
		}
		i = Item{ID: s.opt.IDs.Next(), Object: d.Object, Title: d.Title, Address: d.Address, At: s.opt.Now()}
		_, err = tx.Exec("INSERT INTO want_item (id, person, place, object, title, address, at) VALUES (?, ?, (SELECT COALESCE(MAX(place), 0) + 1 FROM want_item WHERE person = ?), ?, ?, ?, ?)", i.ID, v.User, v.User, i.Object, i.Title, i.Address, i.At)
		return err
	})
	return i, err
}

// Move puts a thing at the start of the list, or at its end.
func (s *Service) Move(ctx context.Context, v access.Viewer, item id.ID, first bool) error {
	place := "MAX(place) + 1"
	if first {
		place = "MIN(place) - 1"
	}
	return s.change(ctx, v, "UPDATE want_item SET place = (SELECT "+place+" FROM want_item WHERE person = ?) WHERE id = ? AND person = ?", v.User, item, v.User)
}

// Remove takes a thing off the list.
func (s *Service) Remove(ctx context.Context, v access.Viewer, item id.ID) error {
	return s.change(ctx, v, "DELETE FROM want_item WHERE id = ? AND person = ?", item, v.User)
}

func (s *Service) change(ctx context.Context, v access.Viewer, query string, args ...any) error {
	if err := s.may(v); err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		n, err := tx.Exec(query, args...)
		if err == nil && n == 0 {
			err = errGone
		}
		return err
	})
}

// Learn says that the viewer learned a book. It leaves the list. A book that they learned before keeps its date.
func (s *Service) Learn(ctx context.Context, v access.Viewer, book ref.Ref) error {
	if err := s.may(v); err != nil {
		return err
	}
	if book.Kind != ref.Volume {
		return errs.Field("object", "only a book can be learned")
	}
	book, err := s.thing(ctx, book)
	if err != nil {
		return err
	}
	listed, err := s.names(ctx, v.User, items, book)
	if err != nil {
		return err
	}
	had, err := s.names(ctx, v.User, learned, book)
	if err != nil {
		return err
	}
	offered, err := s.names(ctx, v.User, offers, book)
	if err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		if err := answer(tx, v.User, offered); err != nil {
			return err
		}
		n, err := tx.One[int]("SELECT COUNT(*) FROM want_learned WHERE person = ? AND object <> ?", v.User, had[0])
		if err != nil {
			return err
		}
		if n >= MaxLearned {
			return errs.New(errs.Conflict, "you can have at most %d learned books", MaxLearned)
		}
		if _, err := tx.Exec("INSERT INTO want_learned (person, object, at, again) VALUES (?, ?, ?, 0) ON CONFLICT (person, object) DO UPDATE SET again = 0", v.User, had[0], s.opt.Now()); err != nil {
			return err
		}
		return drop(tx, v.User, listed)
	})
}

func drop(tx *db.Tx, person id.ID, things []ref.Ref) error {
	for _, x := range things {
		if _, err := tx.Exec("DELETE FROM want_item WHERE person = ? AND object = ?", person, x); err != nil {
			return err
		}
	}
	return nil
}

// Again opens a learned book once more. It keeps its date.
func (s *Service) Again(ctx context.Context, v access.Viewer, book ref.Ref) error {
	return s.book(ctx, v, book, "UPDATE want_learned SET again = 1 WHERE person = ? AND object = ?")
}

// Forget takes back that the viewer learned a book.
func (s *Service) Forget(ctx context.Context, v access.Viewer, book ref.Ref) error {
	return s.book(ctx, v, book, "DELETE FROM want_learned WHERE person = ? AND object = ?")
}

func (s *Service) book(ctx context.Context, v access.Viewer, book ref.Ref, query string) error {
	if err := s.may(v); err != nil {
		return err
	}
	had, err := s.names(ctx, v.User, learned, book)
	if err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		n, err := tx.Exec(query, v.User, had[0])
		if err == nil && n == 0 {
			err = errs.New(errs.NotFound, "this is not one of your learned books")
		}
		return err
	})
}

const (
	items   = "want_item"
	learned = "want_learned"
)

// names returns the names under which a table of a person has some things. A thing keeps the name that it had when the person added it, and a new edition of the books can give it another one. Without a row, it returns the things as they are.
func (s *Service) names(ctx context.Context, person id.ID, table string, things ...ref.Ref) ([]ref.Ref, error) {
	var rows []ref.Ref
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		rows, err = tx.All[ref.Ref]("SELECT object FROM "+table+" WHERE person = ? AND object <> ''", person)
		return err
	})
	if err != nil || len(rows) == 0 {
		return things, err
	}
	now, err := s.opt.Names(ctx, append(slices.Clone(rows), things...)...)
	if err != nil {
		return nil, err
	}
	name := func(x ref.Ref) ref.Ref {
		if y, ok := now[x]; ok {
			return y
		}
		return x
	}
	var out []ref.Ref
	for _, x := range rows {
		if slices.ContainsFunc(things, func(y ref.Ref) bool { return name(y) == name(x) }) {
			out = append(out, x)
		}
	}
	if len(out) == 0 {
		return things, nil
	}
	return out, nil
}

// Standing is how one thing stands with a person.
type Standing struct {
	Item    id.ID     // on the list
	Learned time.Time // the day on which the person learned the book, or zero
	Again   bool      // the person has the learned book open once more
}

// Of says how a thing stands with the viewer. It is empty for a person who is not signed in.
func (s *Service) Of(ctx context.Context, v access.Viewer, thing ref.Ref) (out Standing, err error) {
	if !v.SignedIn() {
		return out, nil
	}
	listed, err := s.names(ctx, v.User, items, thing)
	if err != nil {
		return out, err
	}
	had, err := s.names(ctx, v.User, learned, thing)
	if err != nil {
		return out, err
	}
	return out, s.db.Read(ctx, func(tx *db.Tx) error {
		out.Item, err = tx.One[id.ID]("SELECT id FROM want_item WHERE person = ? AND object = ?", v.User, listed[0])
		if err != nil && errs.KindOf(err) != errs.NotFound {
			return err
		}
		l, err := tx.One[Learned]("SELECT object, at, again FROM want_learned WHERE person = ? AND object = ?", v.User, had[0])
		if errs.KindOf(err) == errs.NotFound {
			return nil
		}
		out.Learned, out.Again = l.At, l.Again
		return err
	})
}

// Subscribe takes the things off the lists that people learned.
func (s *Service) Subscribe(b *event.Bus) {
	b.On("want", append([]string{"account.erased"}, s.opt.Events...), s.hear)
}

// hear gets an event. An event can come twice, or after the person put the thing on the list again: then it leaves the list only when it was there before the event.
func (s *Service) hear(ctx context.Context, e event.Event) error {
	if e.Kind == "account.erased" {
		return s.db.Write(ctx, func(tx *db.Tx) error { return s.Erase(tx, e.Author) })
	}
	things, err := s.opt.Ends(ctx, e)
	if err != nil || len(things) == 0 {
		return err
	}
	offered, err := s.names(ctx, e.Author, offers, things...)
	if err != nil {
		return err
	}
	if things, err = s.names(ctx, e.Author, items, things...); err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		if _, err := tx.Exec("UPDATE want_offer SET open = 0 WHERE person = ? AND open = 1 AND at <= ? AND object {{in texts}}", e.Author, e.At, texts(offered)); err != nil {
			return err
		}
		for _, x := range things {
			if _, err := tx.Exec("DELETE FROM want_item WHERE person = ? AND object = ? AND at <= ?", e.Author, x, e.At); err != nil {
				return err
			}
		}
		return nil
	})
}

// Export writes the list and the learned books of a person.
func (s *Service) Export(ctx context.Context, person id.ID, f *archive.Folder) error {
	var out struct {
		Want    []Item    `json:"want"`
		Learned []Learned `json:"learned"`
		Shelf   Readers   `json:"shelf"` // who can see the learned books
		Offers  []gift    `json:"offers"`
		Sent    []gift    `json:"sent"`
	}
	v := access.Viewer{User: person}
	var err error
	if out.Want, err = s.List(ctx, v); err != nil {
		return err
	}
	if out.Learned, err = s.Learned(ctx, v); err != nil {
		return err
	}
	if out.Shelf, err = s.Readers(ctx, v); err != nil {
		return err
	}
	if out.Offers, out.Sent, err = s.gifts(ctx, person); err != nil {
		return err
	}
	return f.JSON("want.json", out)
}

// Erase deletes everything about a person.
func (s *Service) Erase(tx *db.Tx, person id.ID) error {
	for _, table := range []string{items, learned, offers, "want_shelf"} {
		if _, err := tx.Exec("DELETE FROM "+table+" WHERE person = ?", person); err != nil {
			return err
		}
	}
	_, err := tx.Exec("DELETE FROM want_offer WHERE sender = ?", person)
	return err
}
