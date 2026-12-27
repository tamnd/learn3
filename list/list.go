// Package list has sets of people with a name, as "People who write about topology".
//
// A list is private or public. A person can follow a public list to keep it at hand. The people on a public list can see that they are on it, and each of them can leave it for good. The package does not know what the people write: a program gives the ids of Members to the feature that makes a timeline.
package list

import (
	"context"
	"embed"
	"io/fs"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

//go:embed migrations/*.sql
var files embed.FS

// The limits.
const (
	MaxLists  = 100 // of one person, and the same number of lists that a person follows
	MaxPeople = 500 // on one list
	MaxName   = 60  // characters
	MaxAbout  = 300 // characters
)

var errGone = errs.New(errs.NotFound, "this list does not exist, or you cannot see it")

// Options has what the service needs from the program.
type Options struct {
	// People has the names and the blocks. It is necessary.
	People access.People

	// IDs makes the ids. All features of one app share it.
	IDs *id.Source

	// Now is the clock.
	Now func() time.Time
}

// Service has all actions on lists.
type Service struct {
	db  *db.DB
	opt Options
}

// New returns the service.
func New(d *db.DB, opt Options) (*Service, error) {
	if opt.People == nil {
		return nil, errs.New(errs.Internal, "list: the options need People")
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.IDs == nil {
		var err error
		if opt.IDs, err = id.NewSource(0, opt.Now); err != nil {
			return nil, err
		}
	}
	return &Service{d, opt}, nil
}

// Name returns "list".
func (s *Service) Name() string { return "list" }

// Migrations returns the tables.
func (s *Service) Migrations() fs.FS { return files }

// List is a list as a viewer sees it.
type List struct {
	ID      id.ID         `json:"id"`
	Name    string        `json:"name"`
	About   string        `json:"about,omitzero"`
	Public  bool          `json:"public"`
	Owner   access.Person `json:"owner"`
	People  int           `json:"people"` // how many are on it
	Mine    bool          `json:"mine,omitzero"`
	Follows bool          `json:"follows,omitzero"` // the viewer follows it
	On      bool          `json:"on,omitzero"`      // the viewer is on it
}

// row is a list in the table, with the numbers for one viewer.
type row struct {
	ID     id.ID
	Author id.ID
	access.Audience
	Name    string
	About   string
	People  int
	Follows bool
	Here    bool
}

const columns = "l.id, l.author, l.aud, l.aud_id, l.name, l.about, (SELECT COUNT(*) FROM list_member m WHERE m.list = l.id AND m.gone = 0) AS people, (SELECT COUNT(*) FROM list_follow f WHERE f.list = l.id AND f.person = ?) AS follows, (SELECT COUNT(*) FROM list_member m WHERE m.list = l.id AND m.person = ? AND m.gone = 0) AS here"

func audience(public bool) access.Audience {
	if public {
		return access.Everybody
	}
	return access.Audience{}
}

// find returns the lists that a viewer can see, by a condition on the table l.
func (s *Service) find(ctx context.Context, v access.Viewer, where string, args ...any) (rows []row, err error) {
	filter, more := v.Where("l")
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		rows, err = tx.All[row]("SELECT "+columns+" FROM list_list l WHERE "+filter+" AND "+where, slices.Concat([]any{v.User, v.User}, more, args)...)
		return err
	})
	return rows, err
}

// one returns a list that the viewer can see.
func (s *Service) one(ctx context.Context, v access.Viewer, list id.ID) (row, error) {
	rows, err := s.find(ctx, v, "l.id = ?", list)
	if err != nil {
		return row{}, err
	}
	if len(rows) == 0 {
		return row{}, errGone
	}
	l := rows[0]
	if v.SignedIn() && v.User != l.Author {
		blocks, err := s.opt.People.Blocks(ctx, v.User, l.Author)
		if err != nil {
			return row{}, err
		}
		if blocks {
			return row{}, errGone
		}
	}
	return l, nil
}

// show makes rows ready for a viewer. A list whose owner is not here any more is left out.
func (s *Service) show(ctx context.Context, v access.Viewer, rows []row) ([]List, error) {
	owners := make([]id.ID, len(rows))
	for i, l := range rows {
		owners[i] = l.Author
	}
	slices.Sort(owners)
	people, err := s.opt.People.People(ctx, slices.Compact(owners))
	if err != nil {
		return nil, err
	}
	out := []List{}
	for _, l := range rows {
		if owner, ok := people[l.Author]; ok {
			out = append(out, List{l.ID, l.Name, l.About, l.Audience == access.Everybody, owner, l.People, v.SignedIn() && v.User == l.Author, l.Follows, l.Here})
		}
	}
	return out, nil
}

// Get returns one list.
func (s *Service) Get(ctx context.Context, v access.Viewer, list id.ID) (List, error) {
	l, err := s.one(ctx, v, list)
	if err != nil {
		return List{}, err
	}
	out, err := s.show(ctx, v, []row{l})
	if err != nil {
		return List{}, err
	}
	if len(out) == 0 {
		return List{}, errGone
	}
	return out[0], nil
}

// Of returns the lists of a person that the viewer can see, in the order of their names.
func (s *Service) Of(ctx context.Context, v access.Viewer, person id.ID) ([]List, error) {
	if v.SignedIn() && v.User != person {
		blocks, err := s.opt.People.Blocks(ctx, v.User, person)
		if err != nil || blocks {
			return []List{}, err
		}
	}
	return s.lists(ctx, v, "l.author = ? ORDER BY LOWER(l.name), l.id", person)
}

// Followed returns the lists that the viewer follows, in the order of their names.
func (s *Service) Followed(ctx context.Context, v access.Viewer) ([]List, error) {
	return s.others(ctx, v, "l.id IN (SELECT list FROM list_follow WHERE person = ?) ORDER BY LOWER(l.name), l.id")
}

// With returns the public lists of other people that the viewer is on, the newest one first.
func (s *Service) With(ctx context.Context, v access.Viewer) ([]List, error) {
	return s.others(ctx, v, "l.id IN (SELECT list FROM list_member WHERE person = ? AND gone = 0) AND l.aud = 2 ORDER BY l.id DESC")
}

// others returns lists by a condition with the viewer in it, without the own ones and without those of people whom the viewer does not see.
func (s *Service) others(ctx context.Context, v access.Viewer, where string) ([]List, error) {
	if !v.SignedIn() {
		return nil, errs.New(errs.SignIn, "sign in to see your lists")
	}
	rows, err := s.find(ctx, v, "l.author <> ? AND "+where, v.User, v.User)
	if err != nil {
		return nil, err
	}
	hidden, err := s.opt.People.Hidden(ctx, v.User)
	if err != nil {
		return nil, err
	}
	return s.show(ctx, v, slices.DeleteFunc(rows, func(l row) bool { return slices.Contains(hidden, l.Author) }))
}

func (s *Service) lists(ctx context.Context, v access.Viewer, where string, args ...any) ([]List, error) {
	rows, err := s.find(ctx, v, where, args...)
	if err != nil {
		return nil, err
	}
	return s.show(ctx, v, rows)
}

// clean makes one line of a text and checks its length.
func clean(field, text string, limit int) (string, error) {
	text = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		// Characters that change the direction of the text could make one name look like another.
		if unicode.IsControl(r) && !unicode.IsSpace(r) || unicode.Is(unicode.Bidi_Control, r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(text, ""))), " ")
	if utf8.RuneCountInString(text) > limit {
		return "", errs.Field(field, "this text has at most %d characters", limit)
	}
	return text, nil
}

func cleanName(name string) (string, error) {
	name, err := clean("name", name, MaxName)
	if err == nil && name == "" {
		err = errs.Field("name", "the name is empty")
	}
	return name, err
}

// Draft is a new list.
type Draft struct {
	Name   string `json:"name"`
	About  string `json:"about,omitzero"`
	Public bool   `json:"public,omitzero"`
}

// Create makes a list with nobody on it.
func (s *Service) Create(ctx context.Context, v access.Viewer, d Draft) (List, error) {
	if !v.SignedIn() {
		return List{}, errs.New(errs.SignIn, "sign in to make a list")
	}
	name, err := cleanName(d.Name)
	if err != nil {
		return List{}, err
	}
	about, err := clean("about", d.About, MaxAbout)
	if err != nil {
		return List{}, err
	}
	l, aud := s.opt.IDs.Next(), audience(d.Public)
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		if n, err := tx.One[int]("SELECT COUNT(*) FROM list_list WHERE author = ?", v.User); err != nil {
			return err
		} else if n >= MaxLists {
			return errs.New(errs.Conflict, "a person has at most %d lists", MaxLists)
		}
		if _, err := tx.Exec("INSERT INTO list_list (id, author, aud, aud_id, name, about) VALUES (?, ?, ?, ?, ?, ?)", l, v.User, aud.Level, aud.Space, name, about); err != nil {
			return err
		}
		return s.event(tx, "list.made", v.User, l, v.User, aud)
	})
	if err != nil {
		return List{}, err
	}
	return s.Get(ctx, v, l)
}

func (s *Service) event(tx *db.Tx, kind string, actor, list, author id.ID, aud access.Audience) error {
	return event.Append(tx, event.Event{Kind: kind, Actor: actor, Object: ref.Of(ref.List, list), Author: author, Audience: aud, At: s.opt.Now()}, nil)
}

// mine returns a list of the viewer inside a write transaction.
func (s *Service) mine(tx *db.Tx, v access.Viewer, list id.ID) (row, error) {
	if !v.SignedIn() {
		return row{}, errs.New(errs.SignIn, "sign in to change a list")
	}
	l, err := tx.One[row]("SELECT "+columns+" FROM list_list l WHERE l.id = ?", v.User, v.User, list)
	switch {
	case errs.KindOf(err) == errs.NotFound || err == nil && !v.CanRead(l.Author, l.Audience):
		return row{}, errGone
	case err != nil:
		return row{}, err
	case l.Author != v.User:
		return row{}, errs.New(errs.Denied, "only the owner can change a list")
	}
	return l, nil
}

// Edit has the new values of a list. A nil value does not change.
type Edit struct {
	Name   *string `json:"name,omitzero"`
	About  *string `json:"about,omitzero"`
	Public *bool   `json:"public,omitzero"`
}

// Edit changes a list. When a list becomes private, nobody else follows it any more.
func (s *Service) Edit(ctx context.Context, v access.Viewer, list id.ID, e Edit) (List, error) {
	err := s.db.Write(ctx, func(tx *db.Tx) error {
		l, err := s.mine(tx, v, list)
		if err != nil {
			return err
		}
		if e.Name != nil {
			if l.Name, err = cleanName(*e.Name); err != nil {
				return err
			}
		}
		if e.About != nil {
			if l.About, err = clean("about", *e.About, MaxAbout); err != nil {
				return err
			}
		}
		was := l.Audience
		if e.Public != nil {
			l.Audience = audience(*e.Public)
		}
		if _, err := tx.Exec("UPDATE list_list SET name = ?, about = ?, aud = ?, aud_id = ? WHERE id = ?", l.Name, l.About, l.Level, l.Space, list); err != nil {
			return err
		}
		switch {
		case was == l.Audience:
		case l.Audience == access.Everybody:
			// These people did not know of the list before.
			people, err := members(tx, list)
			if err != nil {
				return err
			}
			for _, p := range people {
				if err := s.added(tx, v.User, list, p); err != nil {
					return err
				}
			}
		default:
			if _, err := tx.Exec("DELETE FROM list_follow WHERE list = ?", list); err != nil {
				return err
			}
		}
		return s.event(tx, "list.changed", v.User, list, v.User, l.Audience)
	})
	if err != nil {
		return List{}, err
	}
	return s.Get(ctx, v, list)
}

// Delete deletes a list.
func (s *Service) Delete(ctx context.Context, v access.Viewer, list id.ID) error {
	return s.db.Write(ctx, func(tx *db.Tx) error {
		l, err := s.mine(tx, v, list)
		if err != nil {
			return err
		}
		for _, q := range []string{"DELETE FROM list_member WHERE list = ?", "DELETE FROM list_follow WHERE list = ?", "DELETE FROM list_list WHERE id = ?"} {
			if _, err := tx.Exec(q, list); err != nil {
				return err
			}
		}
		return s.event(tx, "list.deleted", v.User, list, v.User, l.Audience)
	})
}

// members returns the people on a list, the last one first.
func members(tx *db.Tx, list id.ID) ([]id.ID, error) {
	return tx.All[id.ID]("SELECT person FROM list_member WHERE list = ? AND gone = 0 ORDER BY at DESC, person DESC", list)
}

// added tells a person that they are on a public list. The audience is private, so only this person hears of it.
func (s *Service) added(tx *db.Tx, owner, list, person id.ID) error {
	if owner == person {
		return nil
	}
	return s.event(tx, "list.added", owner, list, person, access.Audience{})
}

// Add puts a person on a list of the viewer. It does nothing when the person is on it.
func (s *Service) Add(ctx context.Context, v access.Viewer, list, person id.ID) error {
	people, err := s.opt.People.People(ctx, []id.ID{person})
	if err != nil {
		return err
	}
	if _, ok := people[person]; !ok {
		return errs.New(errs.NotFound, "there is no person with this user name")
	}
	if person != v.User {
		blocks, err := s.opt.People.Blocks(ctx, v.User, person)
		if err != nil {
			return err
		}
		if blocks {
			return errs.New(errs.Denied, "one of you blocked the other, so you cannot add this person")
		}
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		l, err := s.mine(tx, v, list)
		if err != nil {
			return err
		}
		if gone, err := tx.All[bool]("SELECT gone FROM list_member WHERE list = ? AND person = ?", list, person); err != nil {
			return err
		} else if len(gone) == 1 {
			if gone[0] {
				return errs.New(errs.Denied, "this person left the list, so you cannot add them again")
			}
			return nil
		}
		if l.People >= MaxPeople {
			return errs.New(errs.Conflict, "a list has at most %d people", MaxPeople)
		}
		if _, err := tx.Exec("INSERT INTO list_member (list, person, at, gone) VALUES (?, ?, ?, 0)", list, person, s.opt.Now()); err != nil {
			return err
		}
		if l.Audience != access.Everybody {
			return nil
		}
		return s.added(tx, v.User, list, person)
	})
}

// Remove takes a person off a list. The owner can remove everybody. Another person can remove only themselves, from a public list, and the owner cannot add them again.
func (s *Service) Remove(ctx context.Context, v access.Viewer, list, person id.ID) error {
	return s.db.Write(ctx, func(tx *db.Tx) error {
		l, err := s.mine(tx, v, list)
		if err == nil {
			_, err = tx.Exec("DELETE FROM list_member WHERE list = ? AND person = ? AND gone = 0", l.ID, person)
			return err
		}
		if errs.KindOf(err) != errs.Denied || person != v.User {
			return err
		}
		_, err = tx.Exec("UPDATE list_member SET gone = 1 WHERE list = ? AND person = ?", list, person)
		return err
	})
}

// Members returns the ids of the people on a list that the viewer can see, the last one first. People whom the viewer blocked or muted are not there. The owner sees all.
func (s *Service) Members(ctx context.Context, v access.Viewer, list id.ID) (people []id.ID, err error) {
	l, err := s.one(ctx, v, list)
	if err != nil {
		return nil, err
	}
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		people, err = members(tx, list)
		return err
	})
	if err != nil || !v.SignedIn() || v.User == l.Author {
		return people, err
	}
	hidden, err := s.opt.People.Hidden(ctx, v.User)
	return slices.DeleteFunc(people, func(p id.ID) bool { return slices.Contains(hidden, p) }), err
}

// People returns the people on a list, as Members does, with their names.
func (s *Service) People(ctx context.Context, v access.Viewer, list id.ID) ([]access.Person, error) {
	ids, err := s.Members(ctx, v, list)
	if err != nil {
		return nil, err
	}
	people, err := s.opt.People.People(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := []access.Person{}
	for _, i := range ids {
		if p, ok := people[i]; ok {
			out = append(out, p)
		}
	}
	return out, nil
}

// Follow keeps a public list of another person at hand. It does nothing when the viewer follows it already.
func (s *Service) Follow(ctx context.Context, v access.Viewer, list id.ID) error {
	if !v.SignedIn() {
		return errs.New(errs.SignIn, "sign in to follow a list")
	}
	l, err := s.one(ctx, v, list)
	if err != nil {
		return err
	}
	if l.Author == v.User {
		return errs.New(errs.Invalid, "this is your own list")
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		// The list can be private or deleted since the check before.
		if n, err := tx.One[int]("SELECT COUNT(*) FROM list_list WHERE id = ? AND aud = 2", list); err != nil {
			return err
		} else if n == 0 {
			return errGone
		}
		if n, err := tx.One[int]("SELECT COUNT(*) FROM list_follow WHERE person = ? AND list <> ?", v.User, list); err != nil {
			return err
		} else if n >= MaxLists {
			return errs.New(errs.Conflict, "a person follows at most %d lists", MaxLists)
		}
		_, err := tx.Exec("INSERT INTO list_follow (person, list, at) VALUES (?, ?, ?) ON CONFLICT (person, list) DO NOTHING", v.User, list, s.opt.Now())
		return err
	})
}

// Unfollow ends a Follow.
func (s *Service) Unfollow(ctx context.Context, v access.Viewer, list id.ID) error {
	return s.db.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.Exec("DELETE FROM list_follow WHERE person = ? AND list = ?", v.User, list)
		return err
	})
}

// Place is a list of the viewer, and whether a person is on it.
type Place struct {
	List
	Has bool `json:"has"`
}

// Places returns the own lists of the viewer for a person, so that a page can offer to add them.
func (s *Service) Places(ctx context.Context, v access.Viewer, person id.ID) ([]Place, error) {
	if !v.SignedIn() {
		return nil, errs.New(errs.SignIn, "sign in to see your lists")
	}
	all, err := s.Of(ctx, v, v.User)
	if err != nil {
		return nil, err
	}
	var on []id.ID
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		on, err = tx.All[id.ID]("SELECT m.list FROM list_member m JOIN list_list l ON l.id = m.list WHERE m.person = ? AND m.gone = 0 AND l.author = ?", person, v.User)
		return err
	})
	out := make([]Place, len(all))
	for i, l := range all {
		out[i] = Place{l, slices.Contains(on, l.ID)}
	}
	return out, err
}
