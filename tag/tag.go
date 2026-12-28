// Package tag knows which things point to a tag, a concept or a theorem.
//
// A person writes #topology in a post, and the post is on the page of this tag. The package reads the events of other features and keeps one table with all references in them. So it can also answer which posts have a link to a theorem. It does not know the texts: a program gives the ids of Objects to the feature that shows them.
package tag

import (
	"cmp"
	"context"
	"embed"
	"io/fs"
	"math"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

//go:embed migrations/*.sql
var files embed.FS

// PageSize is the number of things in one answer of Objects.
const PageSize = 50

// Recent looks at the newest uses and not at all of them.
const (
	recentUses = 2000
	recentTags = 50
	recentTime = 30 * 24 * time.Hour
)

// Public gives a short page. It looks at the newest uses only, and the next page goes on from there.
const (
	publicPage = 30
	publicUses = 1000
	perAuthor  = 2 // the things of one author on a page
)

// Options has what the service needs from the program.
type Options struct {
	// People has the people whom a viewer does not see. It is necessary.
	People access.People

	// Things has the kinds of things whose events the service reads, as ref.Post. The events have the names "post.created", "post.edited" and "post.deleted".
	Things []ref.Kind

	// Now is the clock.
	Now func() time.Time
}

// Service has all actions on tags.
type Service struct {
	db  *db.DB
	opt Options
}

// New returns the service.
func New(d *db.DB, opt Options) (*Service, error) {
	if opt.People == nil {
		return nil, errs.New(errs.Internal, "tag: the options need People")
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	return &Service{d, opt}, nil
}

// Name returns "tag".
func (s *Service) Name() string { return "tag" }

// Migrations returns the tables.
func (s *Service) Migrations() fs.FS { return files }

// Read makes a reference of a tag in an address, as "topology" or "Topology".
func Read(name string) (ref.Ref, error) {
	r, ok := doc.Tag(name)
	if !ok {
		return r, errs.New(errs.NotFound, "a tag is one word with a letter in it, as #topology")
	}
	return r, nil
}

// Subscribe keeps the table in step with the things.
func (s *Service) Subscribe(b *event.Bus) {
	var kinds []string
	for _, k := range s.opt.Things {
		kinds = append(kinds, string(k)+".created", string(k)+".edited", string(k)+".deleted")
	}
	if len(kinds) > 0 {
		b.On("tag.use", kinds, s.store)
	}
}

// store puts the references of a thing in place of the ones before. An event about a deleted thing has none. A thing that came to its readers later than it was made says so in the field "published" of its events.
func (s *Service) store(ctx context.Context, e event.Event) error {
	object, ok := e.Object.ID()
	if !ok {
		return nil
	}
	d, err := e.Decode[struct {
		Published id.ID `json:"published"`
	}]()
	if err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		if _, err := tx.Exec("DELETE FROM tag_use WHERE object = ? AND thing = ?", object, string(e.Object.Kind)); err != nil {
			return err
		}
		for _, r := range e.About {
			if r.Kind == ref.User {
				continue // who names whom is for the notifications of that person only
			}
			if _, err := tx.Exec("INSERT INTO tag_use (kind, name, thing, object, author, aud, aud_id, at) VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (kind, name, thing, object) DO NOTHING",
				string(r.Kind), r.Key, string(e.Object.Kind), object, e.Author, e.Level, e.Space, cmp.Or(d.Published, object)); err != nil {
				return err
			}
		}
		return nil
	})
}

// Objects returns the things of one kind that point to a tag, a concept or a theorem, the newest first. More than one reference is for a thing with old names: each object is there once. It has only things that the viewer can see, and no things of people whom the viewer blocked or muted. Before is zero for the first page, and next is zero at the end.
func (s *Service) Objects(ctx context.Context, v access.Viewer, about []ref.Ref, thing ref.Kind, before id.ID) (list []id.ID, next id.ID, err error) {
	hidden, err := s.hidden(ctx, v)
	if err != nil {
		return nil, 0, err
	}
	if before <= 0 {
		before = math.MaxInt64
	}
	if len(about) == 0 {
		return nil, 0, nil
	}
	var args []any
	for _, r := range about {
		args = append(args, string(r.Kind), r.Key)
	}
	names := "(u.kind = ? AND u.name = ?" + strings.Repeat(" OR u.kind = ? AND u.name = ?", len(about)-1) + ")"
	filter, more := v.Where("u")
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		list, err = tx.All[id.ID]("SELECT DISTINCT u.object FROM tag_use u WHERE "+names+" AND u.thing = ? AND u.object < ? AND NOT (u.author {{in ids}}) AND "+filter+" ORDER BY u.object DESC LIMIT ?",
			slices.Concat(args, []any{string(thing), before, db.List(hidden)}, more, []any{PageSize + 1})...)
		return err
	})
	if len(list) > PageSize {
		list = list[:PageSize]
		next = list[PageSize-1]
	}
	return list, next, err
}

// Use is a public thing that points to something.
type Use struct {
	Thing  ref.Ref
	Author id.ID
	About  []ref.Ref // where it points to, from the references of the question
}

// Public returns the public things of some kinds that point to one of the references, the newest first. An author has at most two things in one answer, so that nobody fills the list. The things of the viewer are not there, and those of people whom the viewer blocked or muted. Before is zero for the first page, and next is zero at the end.
func (s *Service) Public(ctx context.Context, v access.Viewer, about []ref.Ref, things []ref.Kind, before id.ID) (list []Use, next id.ID, err error) {
	hidden, err := s.hidden(ctx, v)
	if err != nil || len(about) == 0 {
		return nil, 0, err
	}
	if v.SignedIn() {
		hidden = append(hidden, v.User)
	}
	if before <= 0 {
		before = math.MaxInt64
	}
	byKind := map[ref.Kind][]string{}
	for _, r := range about {
		byKind[r.Kind] = append(byKind[r.Kind], r.Key)
	}
	var names []string
	var args []any
	for kind, keys := range byKind {
		names, args = append(names, "u.kind = ? AND u.name {{in texts}}"), append(args, string(kind), db.List(keys))
	}
	kinds := make([]string, len(things))
	for i, k := range things {
		kinds[i] = string(k)
	}
	type row struct {
		Kind, Name, Thing  string
		Object, Author, At id.ID
	}
	var rows []row
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		rows, err = tx.All[row]("SELECT u.kind, u.name, u.thing, u.object, u.author, u.at FROM tag_use u WHERE ("+strings.Join(names, " OR ")+") AND u.thing {{in texts}} AND u.aud = 2 AND u.at < ? AND NOT (u.author {{in ids}}) ORDER BY u.at DESC, u.object DESC LIMIT ?",
			append(args, db.List(kinds), before, db.List(hidden), publicUses)...)
		return err
	})
	if err != nil {
		return nil, 0, err
	}
	if len(rows) == publicUses {
		next = rows[len(rows)-1].At
	}
	count, last := map[id.ID]int{}, id.ID(0)
	for _, r := range rows {
		thing, one := ref.Of(ref.Kind(r.Thing), r.Object), ref.Ref{Kind: ref.Kind(r.Kind), Key: r.Name}
		if n := len(list); n > 0 && list[n-1].Thing == thing {
			list[n-1].About = append(list[n-1].About, one)
			continue
		}
		if r.At == last || count[r.Author] == perAuthor {
			last = r.At
			continue
		}
		if len(list) == publicPage {
			return list, last, nil
		}
		count[r.Author]++
		last = r.At
		list = append(list, Use{Thing: thing, Author: r.Author, About: []ref.Ref{one}})
	}
	return list, next, nil
}

func (s *Service) hidden(ctx context.Context, v access.Viewer) ([]id.ID, error) {
	if !v.SignedIn() {
		return []id.ID{}, nil
	}
	list, err := s.opt.People.Hidden(ctx, v.User)
	return append([]id.ID{}, list...), err
}

// Tag is a free tag and its use in the last 30 days.
type Tag struct {
	Name   string    `json:"tag"`
	People int       `json:"people"` // how many used it
	Last   time.Time `json:"last"`   // the time of the newest thing with it
}

// Recent returns the tags in the newest public things. The tag that somebody used last is first. The number of people does not change the order, so nobody can lift a tag with many posts.
func (s *Service) Recent(ctx context.Context, v access.Viewer) ([]Tag, error) {
	type use struct {
		Name   string
		Author id.ID
		Object id.ID
	}
	hidden, err := s.hidden(ctx, v)
	if err != nil {
		return nil, err
	}
	var uses []use
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		uses, err = tx.All[use]("SELECT name, author, object FROM tag_use WHERE aud = 2 AND kind = 'tag' AND object >= ? AND NOT (author {{in ids}}) ORDER BY object DESC, name LIMIT ?", id.At(s.opt.Now().Add(-recentTime)), db.List(hidden), recentUses)
		return err
	})
	if err != nil {
		return nil, err
	}
	var authors []id.ID
	for _, u := range uses {
		authors = append(authors, u.Author)
	}
	slices.Sort(authors)
	here, err := s.opt.People.People(ctx, slices.Compact(authors))
	if err != nil {
		return nil, err
	}
	tags, place := []Tag{}, map[string]int{}
	type pair struct {
		tag    string
		person id.ID
	}
	seen := map[pair]bool{}
	for _, u := range uses {
		if _, ok := here[u.Author]; !ok || seen[pair{u.Name, u.Author}] {
			continue // this person left the site, or counts already
		}
		seen[pair{u.Name, u.Author}] = true
		i, ok := place[u.Name]
		if !ok {
			i = len(tags)
			place[u.Name] = i
			tags = append(tags, Tag{Name: u.Name, Last: u.Object.Time()})
		}
		tags[i].People++
	}
	return tags[:min(len(tags), recentTags)], nil
}

// Kinds returns the kind of a free tag.
func (s *Service) Kinds() []ref.Kind { return []ref.Kind{ref.Tag} }

// Resolve makes cards for tags. Each word has a page, also when nobody used it before.
func (s *Service) Resolve(_ context.Context, _ access.Viewer, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
	out := make(map[ref.Ref]ref.Card, len(refs))
	for _, r := range refs {
		if t, ok := doc.Tag(r.Key); ok && t == r {
			out[r] = ref.Card{Ref: r, Title: "#" + r.Key, URL: "/tags/" + url.PathEscape(r.Key)}
		}
	}
	return out, nil
}

// Export writes nothing. The table has only what is in the texts of the person, and the features with the texts export them.
func (s *Service) Export(context.Context, id.ID, *archive.Folder) error { return nil }

// Erase deletes the uses of a person.
func (s *Service) Erase(tx *db.Tx, person id.ID) error {
	_, err := tx.Exec("DELETE FROM tag_use WHERE author = ?", person)
	return err
}
