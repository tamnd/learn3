// Package shelf has the shelves of groups. A shelf is a channel with notes and articles that people put there for the others.
//
// The package stores only which thing is on which shelf. A note stays with its author, and the readers of the shelf see it as it is now. The program says who can read a shelf, each time.
package shelf

import (
	"context"
	"embed"
	"io/fs"
	"slices"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/pace"
	"github.com/tamnd/learn3/ref"
)

//go:embed migrations/*.sql
var files embed.FS

const (
	// MaxEntries is the number of things on one shelf.
	MaxEntries = 1000

	pageSize = 50
)

// Shelf is a channel with notes and articles, as one viewer sees it.
type Shelf struct {
	ID     id.ID    `json:"id"`
	Name   string   `json:"name"`
	About  string   `json:"about,omitzero"` // some words about it
	Group  ref.Card `json:"group"`
	Rights Rights   `json:"rights"`
	Joined bool     `json:"-"` // the viewer is a member of the group
}

// Rights says what a viewer can do on a shelf.
type Rights struct {
	Read   bool `json:"read"`
	Write  bool `json:"write"`  // put things there, and write comments under them
	Delete bool `json:"delete"` // take the things of other people away. The person then also sees the things of people whom they blocked
}

// Entry is a note or an article on a shelf.
type Entry struct {
	ID    id.ID         `json:"id"`
	Shelf id.ID         `json:"shelf"`
	Thing ref.Ref       `json:"thing"`
	Title string        `json:"title"` // it can be empty
	URL   string        `json:"url"`   // the page to read it
	By    access.Person `json:"by"`    // who put it there
	At    time.Time     `json:"at"`
	Take  bool          `json:"take"` // the viewer can take it away
}

// Text is a note for the page of an entry.
type Text struct {
	Author access.Person `json:"author"`
	HTML   string        `json:"html"`
	Saved  time.Time     `json:"saved"`
}

// Options has what the service needs from the program.
type Options struct {
	// Shelves returns a channel as the viewer sees it. The id is zero for a channel that is not a shelf, or that the viewer cannot see. It is necessary.
	Shelves func(ctx context.Context, v access.Viewer, shelf id.ID) (Shelf, error)

	// Open returns the shelves where the viewer can put something. It is necessary.
	Open func(ctx context.Context, v access.Viewer) ([]Shelf, error)

	// Mine says whether the viewer can put a thing on a shelf: a note of their own, or an article that everybody can read. It is necessary.
	Mine func(ctx context.Context, v access.Viewer, thing ref.Ref) (bool, error)

	// Cards returns the cards of things that are on a shelf which the viewer can read. A thing that nobody can read any more has no card. It is necessary.
	Cards func(ctx context.Context, v access.Viewer, things []ref.Ref) (map[ref.Ref]ref.Card, error)

	// Text returns a note that is on a shelf which the viewer can read. It is necessary.
	Text func(ctx context.Context, v access.Viewer, view doc.View, note ref.Ref) (Text, error)

	// Member says whether a person is in a group now. It is necessary.
	Member func(ctx context.Context, person, group id.ID) (bool, error)

	// People has the names and the blocks. It is necessary.
	People access.People

	// MayWrite returns an error for a person whom a moderator of the site stopped. Without it, everybody may write.
	MayWrite func(ctx context.Context, v access.Viewer) error

	// Pace is the speed of a person. Each change uses 1. The default is 30 in a minute, and 60 at once.
	Pace *pace.Limiter

	// IDs makes the ids. It is necessary.
	IDs *id.Source
}

// Service has all actions on shelves.
type Service struct {
	db  *db.DB
	opt Options
}

// New returns the service.
func New(d *db.DB, opt Options) (*Service, error) {
	if opt.Shelves == nil || opt.Open == nil || opt.Mine == nil || opt.Cards == nil || opt.Text == nil || opt.Member == nil || opt.People == nil || opt.IDs == nil {
		return nil, errs.New(errs.Internal, "shelf: the options need Shelves, Open, Mine, Cards, Text, Member, People and IDs")
	}
	if opt.Pace == nil {
		opt.Pace = &pace.Limiter{PerMinute: 30, Burst: 60}
	}
	return &Service{d, opt}, nil
}

// Name returns "shelf".
func (s *Service) Name() string { return "shelf" }

// Migrations returns the tables.
func (s *Service) Migrations() fs.FS { return files }

var (
	errSignIn  = errs.New(errs.SignIn, "sign in to put something on a shelf")
	errNoShelf = errs.New(errs.NotFound, "this channel does not exist, or you cannot see it")
	errGone    = errs.New(errs.NotFound, "this is not on the shelf any more, or you cannot see it")
	errSilent  = errs.New(errs.Denied, "you cannot put something on this shelf")
	errThing   = errs.New(errs.Denied, "only your own notes and public articles can be on a shelf. A note must not be in the bin, and no moderator closed it")
	errThere   = errs.New(errs.Conflict, "this is on the shelf already")
	errOthers  = errs.New(errs.Denied, "another person put this here, so you cannot take it away")
)

// row is an entry in the database.
type row struct {
	ID     id.ID
	Shelf  id.ID
	Grp    id.ID
	Thing  ref.Ref
	Person id.ID
}

const columns = "id, shelf, grp, thing, person"

// Shelf returns a shelf that the viewer can read.
func (s *Service) Shelf(ctx context.Context, v access.Viewer, shelf id.ID) (Shelf, error) {
	if shelf == 0 {
		return Shelf{}, errNoShelf
	}
	x, err := s.opt.Shelves(ctx, v, shelf)
	if err == nil && (x.ID != shelf || !x.Rights.Read) {
		err = errNoShelf
	}
	if err != nil {
		return Shelf{}, err
	}
	return x, nil
}

// Open returns the shelves where the viewer can put something.
func (s *Service) Open(ctx context.Context, v access.Viewer) ([]Shelf, error) {
	if !v.SignedIn() {
		return nil, errSignIn
	}
	return s.opt.Open(ctx, v)
}

// Page is a part of a shelf.
type Page struct {
	Shelf   Shelf
	Entries []Entry
	Next    id.ID // zero when there are no more
}

// List returns the things on a shelf, the newest one first. Before is zero for the first part, and then it is Next of the part before. A part can have fewer things than the others, because a thing that nobody can read any more is left out.
func (s *Service) List(ctx context.Context, v access.Viewer, shelf, before id.ID) (Page, error) {
	x, err := s.Shelf(ctx, v, shelf)
	if err != nil {
		return Page{}, err
	}
	hidden, err := s.hidden(ctx, v, x)
	if err != nil {
		return Page{}, err
	}
	where, args := "shelf = ? AND NOT (person {{in ids}})", []any{shelf, db.List(hidden)}
	if before != 0 {
		where, args = where+" AND id < ?", append(args, before)
	}
	list, err := s.rows(ctx, where+" ORDER BY id DESC LIMIT ?", append(args, pageSize+1)...)
	if err != nil {
		return Page{}, err
	}
	p := Page{Shelf: x}
	if len(list) > pageSize {
		list = list[:pageSize]
		p.Next = list[pageSize-1].ID
	}
	p.Entries, err = s.show(ctx, v, list, map[id.ID]Shelf{shelf: x})
	return p, err
}

// Get returns an entry of a shelf that the viewer can read, with the shelf.
func (s *Service) Get(ctx context.Context, v access.Viewer, entry id.ID) (Entry, Shelf, error) {
	found, shelves, err := s.find(ctx, v, []id.ID{entry})
	if err != nil {
		return Entry{}, Shelf{}, err
	}
	if len(found) == 0 {
		return Entry{}, Shelf{}, errGone
	}
	return found[0], shelves[found[0].Shelf], nil
}

// Read returns the text of a note on a shelf that the viewer can read. An article has its own page, and the error has the kind errs.NotFound.
func (s *Service) Read(ctx context.Context, v access.Viewer, view doc.View, entry id.ID) (Entry, Shelf, Text, error) {
	e, x, err := s.Get(ctx, v, entry)
	if err == nil && e.Thing.Kind != ref.Note {
		err = errGone
	}
	if err != nil {
		return Entry{}, Shelf{}, Text{}, err
	}
	t, err := s.opt.Text(ctx, v, view, e.Thing)
	return e, x, t, err
}

// Placed is an entry with its shelf. The id of the shelf is zero when the person cannot see it any more.
type Placed struct {
	Entry
	On Shelf
}

// Of returns the entries that the viewer made for a thing, also on the shelves that they cannot see any more.
func (s *Service) Of(ctx context.Context, v access.Viewer, thing ref.Ref) ([]Placed, error) {
	if !v.SignedIn() {
		return nil, nil
	}
	list, err := s.rows(ctx, "thing = ? AND person = ? ORDER BY id", thing, v.User)
	if err != nil {
		return nil, err
	}
	shelves, err := s.shelves(ctx, v, list)
	out := make([]Placed, 0, len(list))
	for _, r := range list {
		out = append(out, Placed{Entry{ID: r.ID, Shelf: r.Shelf, Thing: r.Thing, URL: URL(r.ID), At: r.ID.Time(), Take: true}, shelves[r.Shelf]})
	}
	return out, err
}

// Put puts a note of the viewer or an article on a shelf.
func (s *Service) Put(ctx context.Context, v access.Viewer, shelf id.ID, thing ref.Ref) (Entry, error) {
	if !v.SignedIn() {
		return Entry{}, errSignIn
	}
	if s.opt.MayWrite != nil {
		if err := s.opt.MayWrite(ctx, v); err != nil {
			return Entry{}, err
		}
	}
	x, err := s.Shelf(ctx, v, shelf)
	if err != nil {
		return Entry{}, err
	}
	if !x.Rights.Write {
		return Entry{}, errSilent
	}
	if ok, err := s.opt.Mine(ctx, v, thing); err != nil {
		return Entry{}, err
	} else if !ok {
		return Entry{}, errThing
	}
	group, ok := x.Group.Ref.ID()
	if !ok {
		return Entry{}, errs.New(errs.Internal, "shelf: the shelf %v has no group", shelf)
	}
	if err := s.opt.Pace.Person(v.User, 1); err != nil {
		return Entry{}, err
	}
	r := row{ID: s.opt.IDs.Next(), Shelf: shelf, Grp: group, Thing: thing, Person: v.User}
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		n, err := tx.One[int]("SELECT COUNT(*) FROM shelf_entry WHERE shelf = ?", shelf)
		if err != nil {
			return err
		}
		if n >= MaxEntries {
			return errs.New(errs.Conflict, "a shelf has at most %d things. Take something away first", MaxEntries)
		}
		k, err := tx.Exec("INSERT INTO shelf_entry ("+columns+") VALUES (?, ?, ?, ?, ?) ON CONFLICT DO NOTHING", r.ID, r.Shelf, r.Grp, r.Thing, r.Person)
		if err == nil && k == 0 {
			err = errThere
		}
		return err
	})
	if err != nil {
		return Entry{}, err
	}
	list, err := s.show(ctx, v, []row{r}, map[id.ID]Shelf{shelf: x})
	if err != nil {
		return Entry{}, err
	}
	if len(list) == 0 {
		return Entry{}, errGone // the thing went away at the same moment
	}
	return list[0], nil
}

// Take takes an entry off its shelf. The note or the article stays as it is. A person can always take their own things away, also when they cannot see the shelf any more.
func (s *Service) Take(ctx context.Context, v access.Viewer, entry id.ID) error {
	if !v.SignedIn() {
		return errSignIn
	}
	list, err := s.rows(ctx, "id = ?", entry)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		return errGone
	}
	if list[0].Person != v.User {
		x, err := s.Shelf(ctx, v, list[0].Shelf)
		if errs.KindOf(err) == errs.NotFound {
			return errGone
		}
		if err != nil {
			return err
		}
		if !x.Rights.Delete {
			return errOthers
		}
	}
	if err := s.opt.Pace.Person(v.User, 1); err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.Exec("DELETE FROM shelf_entry WHERE id = ?", entry)
		return err
	})
}

func (s *Service) rows(ctx context.Context, where string, args ...any) (list []row, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		list, err = tx.All[row]("SELECT "+columns+" FROM shelf_entry WHERE "+where, args...)
		return err
	})
	return list, err
}

// hidden returns the people whose things the viewer does not see. A person who looks after the shelf sees all of them.
func (s *Service) hidden(ctx context.Context, v access.Viewer, x Shelf) ([]id.ID, error) {
	if !v.SignedIn() || x.Rights.Delete {
		return nil, nil
	}
	return s.opt.People.Hidden(ctx, v.User)
}

// shelves returns the shelves of some entries that the viewer can read.
func (s *Service) shelves(ctx context.Context, v access.Viewer, list []row) (map[id.ID]Shelf, error) {
	out, asked := map[id.ID]Shelf{}, map[id.ID]bool{}
	for _, r := range list {
		if asked[r.Shelf] {
			continue
		}
		asked[r.Shelf] = true
		x, err := s.Shelf(ctx, v, r.Shelf)
		if err == nil {
			out[r.Shelf] = x
		} else if errs.KindOf(err) != errs.NotFound {
			return nil, err
		}
	}
	return out, nil
}

// find returns the entries that the viewer can see, with their shelves.
func (s *Service) find(ctx context.Context, v access.Viewer, entries []id.ID) ([]Entry, map[id.ID]Shelf, error) {
	list, err := s.rows(ctx, "id {{in ids}} ORDER BY id", db.List(entries))
	if err != nil || len(list) == 0 {
		return nil, nil, err
	}
	shelves, err := s.shelves(ctx, v, list)
	if err != nil {
		return nil, nil, err
	}
	var hidden []id.ID
	if v.SignedIn() {
		if hidden, err = s.opt.People.Hidden(ctx, v.User); err != nil {
			return nil, nil, err
		}
	}
	seen := list[:0]
	for _, r := range list {
		if x, ok := shelves[r.Shelf]; ok && (x.Rights.Delete || !slices.Contains(hidden, r.Person)) {
			seen = append(seen, r)
		}
	}
	out, err := s.show(ctx, v, seen, shelves)
	return out, shelves, err
}

// show returns entries without the ones whose thing nobody can read any more.
func (s *Service) show(ctx context.Context, v access.Viewer, list []row, shelves map[id.ID]Shelf) ([]Entry, error) {
	out := make([]Entry, 0, len(list))
	if len(list) == 0 {
		return out, nil
	}
	things, ids := make([]ref.Ref, len(list)), make([]id.ID, len(list))
	for i, r := range list {
		things[i], ids[i] = r.Thing, r.Person
	}
	cards, err := s.opt.Cards(ctx, v, things)
	if err != nil {
		return nil, err
	}
	people, err := s.opt.People.People(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, r := range list {
		c, ok := cards[r.Thing]
		if !ok {
			continue
		}
		e := Entry{ID: r.ID, Shelf: r.Shelf, Thing: r.Thing, Title: c.Title, URL: c.URL, By: people[r.Person], At: r.ID.Time()}
		if r.Thing.Kind == ref.Note {
			e.URL = URL(r.ID)
		}
		e.Take = v.SignedIn() && (r.Person == v.User || shelves[r.Shelf].Rights.Delete)
		out = append(out, e)
	}
	return out, nil
}
