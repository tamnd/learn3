// Package react has the reactions of people: an emoji on a text, the mark "This helped me" on an answer, and "Well done" on what a person tells of their study.
//
// It works for the things of every feature. It knows a thing only by its reference, and it asks for the card of the thing to find out whether the viewer can see it. There is no total for a person. The answers to a question are in the order of the people whom they helped, and no other list uses a number of this package.
package react

import (
	"cmp"
	"context"
	"embed"
	"io/fs"
	"slices"
	"strings"
	"time"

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

// Helped is the mark "This helped me". Everybody sees how many people gave it, and only the author sees who.
const Helped = "helped"

// Well is the mark "Well done". It is the one reaction that takes one click, and it is for posts and articles.
const Well = "well"

// Mark returns the mark that a thing can have besides the emoji, or nothing. Helps says that the thing is an answer.
func Mark(thing ref.Ref, helps bool) string {
	switch {
	case helps:
		return Helped
	case thing.Kind == ref.Post, thing.Kind == ref.Article:
		return Well
	}
	return ""
}

// Emoji is the set when the options have none. It is small, so that a talk stays easy to read.
var Emoji = []string{"👍", "❤️", "😄", "🎉", "💡", "🤔"}

// Options has what the service needs from the program.
type Options struct {
	// Cards finds the thing that a person reacts to, for the viewer of the context. It is necessary.
	Cards ref.Lookup

	// People has the names. It is necessary.
	People access.People

	// Emoji is the set that people choose from. The order is the order on the page. When it changes, the old reactions stay.
	Emoji []string

	// Pace is the speed of a person. The default is 60 reactions in a minute.
	Pace *pace.Limiter

	// IDs makes the ids. All features of one app share it.
	IDs *id.Source
}

// Service has all actions on reactions.
type Service struct {
	db  *db.DB
	opt Options
}

// New returns the service.
func New(d *db.DB, opt Options) (*Service, error) {
	if opt.Cards == nil || opt.People == nil {
		return nil, errs.New(errs.Internal, "react: the options need Cards and People")
	}
	if len(opt.Emoji) == 0 {
		opt.Emoji = Emoji
	}
	if opt.Pace == nil {
		opt.Pace = &pace.Limiter{PerMinute: 60, Burst: 60}
	}
	if opt.IDs == nil {
		var err error
		if opt.IDs, err = id.NewSource(0, time.Now); err != nil {
			return nil, err
		}
	}
	return &Service{d, opt}, nil
}

// Name returns "react".
func (s *Service) Name() string { return "react" }

// Migrations returns the tables.
func (s *Service) Migrations() fs.FS { return files }

// Emoji returns the set that people choose from.
func (s *Service) Emoji() []string { return slices.Clone(s.opt.Emoji) }

// Subscribe deletes the reactions to a thing that is deleted.
func (s *Service) Subscribe(b *event.Bus) {
	b.On("react.deleted", nil, func(ctx context.Context, e event.Event) error {
		if !strings.HasSuffix(e.Kind, ".deleted") {
			return nil
		}
		return s.db.Write(ctx, func(tx *db.Tx) error {
			for _, table := range []string{"react_mark", "react_count"} {
				if _, err := tx.Exec("DELETE FROM "+table+" WHERE object = ?", e.Object); err != nil {
					return err
				}
			}
			return nil
		})
	})
}

// Count is how many people reacted to a thing in one way.
type Count struct {
	What string `json:"what"` // an emoji, "helped" or "well"
	N    int    `json:"count"`
	Mine bool   `json:"mine,omitzero"` // the viewer is one of them
}

// Thing returns the card of something that a viewer reacts to.
func (s *Service) Thing(ctx context.Context, v access.Viewer, object ref.Ref) (ref.Card, error) {
	cards, err := s.opt.Cards(access.With(ctx, v), []ref.Ref{object})
	if err != nil {
		return ref.Card{}, err
	}
	c, ok := cards[object]
	if !ok || c.Author == 0 {
		return ref.Card{}, errs.New(errs.NotFound, "this thing does not exist, or you cannot see it")
	}
	return c, nil
}

// Add gives a reaction to a thing. It does nothing when the person gave the same one before.
func (s *Service) Add(ctx context.Context, v access.Viewer, object ref.Ref, what string) error {
	if !v.SignedIn() {
		return errs.New(errs.SignIn, "sign in to react")
	}
	if what != Helped && what != Well && !slices.Contains(s.opt.Emoji, what) {
		return errs.Field("what", "choose one of the reactions of this site: %s", strings.Join(s.opt.Emoji, " "))
	}
	c, err := s.Thing(ctx, v, object)
	if err != nil {
		return err
	}
	switch mark := Mark(object, c.Helps); {
	case what == Helped && mark != Helped:
		return errs.Field("what", "only an answer can have the mark that it helped")
	case what == Well && mark != Well:
		return errs.Field("what", "only a post or an article can have the mark that it is well done")
	case what == Helped && c.Author == v.User:
		return errs.New(errs.Denied, "you wrote this text, so you cannot say that it helped you")
	case what == Well && c.Author == v.User:
		return errs.New(errs.Denied, "you wrote this text, so other people say that it is well done")
	}
	if err := s.opt.Pace.Person(v.User, 1); err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		n, err := tx.Exec("INSERT INTO react_mark (id, object, author, person, what) VALUES (?, ?, ?, ?, ?) ON CONFLICT (object, person, what) DO NOTHING", s.opt.IDs.Next(), object, c.Author, v.User, what)
		if err != nil || n == 0 {
			return err
		}
		if _, err := tx.Exec("INSERT INTO react_count (object, what, n) VALUES (?, ?, 1) ON CONFLICT (object, what) DO UPDATE SET n = react_count.n + 1", object, what); err != nil {
			return err
		}
		// The audience is private, so only the author of the thing hears of it.
		return event.Append(tx, event.Event{Kind: "react.added", Actor: v.User, Object: object, Author: c.Author}, Details{what})
	})
}

// Details is the data of the event react.added.
type Details struct {
	What string `json:"what"`
}

// Remove takes a reaction of the viewer back.
func (s *Service) Remove(ctx context.Context, v access.Viewer, object ref.Ref, what string) error {
	if !v.SignedIn() {
		return errs.New(errs.SignIn, "sign in to react")
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		n, err := tx.Exec("DELETE FROM react_mark WHERE object = ? AND person = ? AND what = ?", object, v.User, what)
		if err != nil || n == 0 {
			return err
		}
		_, err = tx.Exec("UPDATE react_count SET n = n - 1 WHERE object = ? AND what = ?", object, what)
		return err
	})
}

// Counts returns the reactions to things, in the order of the set. The caller knows that the viewer can see the things.
func (s *Service) Counts(ctx context.Context, v access.Viewer, objects ...ref.Ref) (map[ref.Ref][]Count, error) {
	type count struct {
		Object ref.Ref
		What   string
		N      int
	}
	type mark struct {
		Object ref.Ref
		What   string
	}
	out := map[ref.Ref][]Count{}
	if len(objects) == 0 {
		return out, nil
	}
	names := make([]string, len(objects))
	for i, o := range objects {
		names[i] = o.String()
	}
	err := s.db.Read(ctx, func(tx *db.Tx) error {
		mine := map[mark]bool{}
		if v.SignedIn() {
			for m, err := range tx.Rows[mark]("SELECT object, what FROM react_mark WHERE person = ? AND object {{in texts}}", v.User, db.List(names)) {
				if err != nil {
					return err
				}
				mine[m] = true
			}
		}
		for c, err := range tx.Rows[count]("SELECT object, what, n FROM react_count WHERE object {{in texts}} AND n > 0", db.List(names)) {
			if err != nil {
				return err
			}
			out[c.Object] = append(out[c.Object], Count{c.What, c.N, mine[mark{c.Object, c.What}]})
		}
		return nil
	})
	for _, list := range out {
		slices.SortFunc(list, func(a, b Count) int { return s.compare(a.What, b.What) })
	}
	return out, err
}

// compare puts the marks first, then the set in its order, and then reactions that are not in the set any more.
func (s *Service) compare(a, b string) int {
	place := func(what string) int {
		if what == Helped || what == Well {
			return -1
		}
		if i := slices.Index(s.opt.Emoji, what); i >= 0 {
			return i
		}
		return len(s.opt.Emoji)
	}
	return cmp.Or(place(a)-place(b), strings.Compare(a, b))
}

// Who is a person with all reactions that they gave to a thing.
type Who struct {
	Person access.Person `json:"person"`
	What   []string      `json:"what"`
}

// maxWho is how many reactions the list of people reads.
const maxWho = 500

// Who returns the people who reacted to a thing, the last one first. Only the author of the thing sees whom it helped.
func (s *Service) Who(ctx context.Context, v access.Viewer, object ref.Ref) ([]Who, error) {
	c, err := s.Thing(ctx, v, object)
	if err != nil {
		return nil, err
	}
	hide := ""
	if !v.SignedIn() || c.Author != v.User {
		hide = Helped
	}
	var hidden []id.ID
	if v.SignedIn() {
		if hidden, err = s.opt.People.Hidden(ctx, v.User); err != nil {
			return nil, err
		}
	}
	what := map[id.ID][]string{}
	var order []id.ID
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		type mark struct {
			Person id.ID
			What   string
		}
		for m, err := range tx.Rows[mark]("SELECT person, what FROM react_mark WHERE object = ? AND what <> ? ORDER BY id DESC LIMIT ?", object, hide, maxWho) {
			if err != nil {
				return err
			}
			if slices.Contains(hidden, m.Person) {
				continue
			}
			if what[m.Person] == nil {
				order = append(order, m.Person)
			}
			what[m.Person] = append(what[m.Person], m.What)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	people, err := s.opt.People.People(ctx, order)
	if err != nil {
		return nil, err
	}
	list := []Who{}
	for _, p := range order {
		if person, ok := people[p]; ok {
			slices.SortFunc(what[p], s.compare)
			list = append(list, Who{person, what[p]})
		}
	}
	return list, nil
}

// Export writes the reactions that a person gave.
func (s *Service) Export(ctx context.Context, person id.ID, f *archive.Folder) error {
	type mark struct {
		ID     id.ID
		Object ref.Ref
		What   string
	}
	type given struct {
		Object ref.Ref   `json:"object"`
		What   string    `json:"what"`
		At     time.Time `json:"at"`
	}
	list := []given{}
	err := s.db.Read(ctx, func(tx *db.Tx) error {
		for m, err := range tx.Rows[mark]("SELECT id, object, what FROM react_mark WHERE person = ? ORDER BY id", person) {
			if err != nil {
				return err
			}
			list = append(list, given{m.Object, m.What, m.ID.Time()})
		}
		return nil
	})
	if err != nil {
		return err
	}
	return f.JSON("reactions.json", list)
}

// Erase deletes the reactions that a person gave, and those to the things of the person.
func (s *Service) Erase(tx *db.Tx, person id.ID) error {
	for _, q := range []string{
		"DELETE FROM react_count WHERE object IN (SELECT object FROM react_mark WHERE author = ?)",
		"DELETE FROM react_mark WHERE author = ?",
		"UPDATE react_count SET n = n - 1 WHERE (object, what) IN (SELECT object, what FROM react_mark WHERE person = ?)",
		"DELETE FROM react_mark WHERE person = ?",
	} {
		if _, err := tx.Exec(q, person); err != nil {
			return err
		}
	}
	return nil
}
