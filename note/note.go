// Package note has the notes of a person: pages with a title, a page for each day, the links between them, and their old texts.
//
// A note is private. Each save says which version it started from, so two devices can change one note: the service joins the changes when they are in different places, and says so when they are not.
package note

import (
	"context"
	"embed"
	"io/fs"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/pace"
	"github.com/tamnd/learn3/ref"
)

//go:embed migrations/*.sql
var files embed.FS

// Day is the day of a page of the kind Log. It is the zero time for another note.
func (n Note) Day() time.Time {
	if n.Kind != Log {
		return time.Time{}
	}
	t, _ := time.Parse(time.DateOnly, n.Name)
	return t
}

// Options has what the service needs from the program. The zero value is enough.
type Options struct {
	// Cards gives the title and the address of a reference. Without it, a reference shows its own words, and only links between notes work.
	Cards ref.Lookup

	// Subject is the subject of a label in a text that does not name one, as "math".
	Subject string

	// Names gives the current and the old names of things, each with the reference from the call that it belongs to. Without it, a note about a thing with a new name is only on the list of all notes.
	Names func(ctx context.Context, refs ...ref.Ref) (map[ref.Ref]ref.Ref, error)

	// People has the authors. Without it, nobody can open a link to a note.
	People access.People

	// Lent says whether other people can read a note without a link, as on the shelf of a group. Then a reader can report it too.
	Lent func(ctx context.Context, note ref.Ref) (bool, error)

	// Withdraw takes a note back from the people of Lent, when a moderator removes it.
	Withdraw func(tx *db.Tx, note ref.Ref) error

	// Math shows the formulas. Without it, they show their source.
	Math doc.Math

	// Pace is the speed of a person. Each save uses 1. The default is 60 in a minute, and 120 at once.
	Pace *pace.Limiter

	// IDs makes the ids. All features of one app share it.
	IDs *id.Source

	Now func() time.Time
}

// Service has all actions on notes.
type Service struct {
	db      *db.DB
	opt     Options
	profile doc.Profile
	html    doc.Renderer
}

// New returns the service.
func New(d *db.DB, opt Options) (*Service, error) {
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
	return &Service{db: d, opt: opt, profile: doc.Note.In(opt.Subject), html: doc.Renderer{Math: opt.Math}}, nil
}

// Name returns "note".
func (s *Service) Name() string { return "note" }

// Migrations returns the tables.
func (s *Service) Migrations() fs.FS { return files }

func (s *Service) now() time.Time { return s.opt.Now().UTC().Truncate(time.Millisecond) }

// Kind is the kind of a note.
type Kind string

// The kinds.
const (
	Page Kind = "note"
	Log  Kind = "log" // the page of one day. Its title is the date, as 2027-03-01

	// Margin is a note on a place that has its title from the place. A person who gives it a title makes it a Page. Its name starts with "margin-", so [[rank]] still leads to the concept.
	Margin Kind = "margin"

	// Understood is what a person understood of a section, in one or two sentences. It has its title from the section, as a Margin does.
	Understood Kind = "understood"
)

// Placed says whether a note has its title from its place.
func (k Kind) Placed() bool { return k == Margin || k == Understood }

// Note is a note as its author sees it. A list has no Text and no HTML.
type Note struct {
	ID      id.ID     `json:"id"`
	Kind    Kind      `json:"kind"`
	Title   string    `json:"title"`
	Name    string    `json:"name"`  // for a link, as [[rank-of-a-matrix]]
	Start   string    `json:"start"` // the first words, as HTML
	Text    string    `json:"text,omitzero"`
	HTML    string    `json:"html,omitzero"`
	Version int       `json:"version"` // from 1. Send it back with a save
	Pinned  bool      `json:"pinned,omitzero"`
	At      time.Time `json:"at"`
	Saved   time.Time `json:"saved"`
	Deleted time.Time `json:"deleted,omitzero"` // the note is in the bin
	Closed  bool      `json:"closed,omitzero"`  // a moderator closed its links
	Merged  bool      `json:"merged,omitzero"`  // the answer to a save: the text has changes from another device too
	Place   *Place    `json:"place,omitzero"`   // what the note is about
	Front   string    `json:"front,omitzero"`   // lines for another program, from the top of the file that the note came from
}

// List is a part of the notes of a person, the one that was saved last first.
type List struct {
	Notes []Note
	Next  id.ID // give it to the next call. It is zero at the end
}

type row struct {
	ID     id.ID
	Author id.ID
	access.Audience
	Kind        Kind
	Slug        string
	Title       string
	Body        string
	HTML        string
	HTMLVersion int `db:"html_v"`
	Start       string
	Version     int
	Pinned      bool
	Saved       id.ID
	Deleted     time.Time
	Closed      bool
	About       ref.Ref
	Place       string
	Made        time.Time // zero when it is the time of the id
	Front       string
}

const columns = "t.id, t.author, t.aud, t.aud_id, t.kind, t.slug, t.title, t.body, t.html, t.html_v, t.start, t.version, t.pinned, t.saved, t.deleted, t.closed, t.about, t.place, t.made, t.front"

func (n row) note() Note {
	return Note{ID: n.ID, Kind: n.Kind, Title: n.Title, Name: n.Slug, Start: n.Start, Text: n.Body, HTML: n.HTML, Version: n.Version, Pinned: n.Pinned, At: n.at(), Saved: n.Saved.Time(), Deleted: n.Deleted, Closed: n.Closed, Place: n.place(), Front: n.Front}
}

func (n row) at() time.Time {
	if n.Made.IsZero() {
		return n.ID.Time()
	}
	return n.Made
}

var (
	errGone  = errs.New(errs.NotFound, "this note does not exist, or you cannot see it")
	errEmpty = errs.Field("title", "a note has a title with a letter or a number in it")
)

const (
	// MaxText is the largest number of characters in a note.
	MaxText = 100_000
	// MaxTitle is the largest number of characters in a title.
	MaxTitle = 200

	// MaxSentence is the largest number of characters in a note of the kind Understood.
	MaxSentence = 500

	startLength = 200
	titleLength = 80 // of a title that comes from the text
)

// written is a text that was read.
type written struct {
	body, html, start string
	doc               *doc.Doc
}

// lines makes all ends of lines the same.
var lines = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\x00", "")

func (s *Service) read(text string) (w written, err error) {
	w.body = lines.Replace(strings.ToValidUTF8(text, ""))
	if n := utf8.RuneCountInString(w.body); n > MaxText {
		return w, errs.Field("text", "a note has at most %d characters, and this one has %d", MaxText, n)
	}
	w.doc, _ = doc.Parse(w.body, s.profile)
	w.html, _ = s.html.Render(w.doc)
	w.start = s.html.Start(w.doc, startLength)
	return w, nil
}

// cut returns the first words of a text in one line.
func cut(text string, most int) string {
	words := []rune(strings.Join(strings.Fields(text), " "))
	if len(words) <= most {
		return string(words)
	}
	short := string(words[:most])
	if i := strings.LastIndexByte(short, ' '); i > len(short)/2 {
		short = short[:i]
	}
	return short + "…"
}

// title checks a title. An empty one becomes the first line of the text.
func title(t string, w written) (string, error) {
	t = strings.Join(strings.Fields(strings.ReplaceAll(strings.ToValidUTF8(t, ""), "\x00", "")), " ")
	if t == "" {
		first, _, _ := strings.Cut(w.doc.Text(), "\n")
		t = strings.TrimSuffix(cut(first, titleLength), "…")
	}
	if n := utf8.RuneCountInString(t); n > MaxTitle {
		return "", errs.Field("title", "a title has at most %d characters, and this one has %d", MaxTitle, n)
	}
	if doc.Slug(t) == "" {
		return "", errEmpty
	}
	return t, nil
}

// day says that a name is a date, as 2027-03-01.
func day(name string) bool {
	_, err := time.Parse(time.DateOnly, name)
	return err == nil
}

// one returns a note of the viewer.
func (s *Service) one(ctx context.Context, v access.Viewer, note id.ID) (n row, err error) {
	if !v.SignedIn() {
		return n, errGone
	}
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		n, err = tx.One[row]("SELECT "+columns+" FROM note_note t WHERE t.id = ? AND t.author = ?", note, v.User)
		return err
	})
	if errs.KindOf(err) == errs.NotFound {
		err = errGone
	}
	return n, err
}

// Get returns one note, also when it is in the bin.
func (s *Service) Get(ctx context.Context, v access.Viewer, note id.ID) (Note, error) {
	n, err := s.one(ctx, v, note)
	if err != nil {
		return Note{}, err
	}
	err = s.renew(&n)
	return n.note(), err
}

// renew makes the HTML again when it is from an old version of the program.
func (s *Service) renew(n *row) error {
	if n.HTMLVersion == doc.Version {
		return nil
	}
	w, err := s.read(n.Body)
	n.HTML, n.HTMLVersion = w.html, doc.Version
	return err
}

// PageSize is the number of notes in a part of a list.
const PageSize = 50

// Notes returns the notes of the viewer. Before is zero for the first part.
func (s *Service) Notes(ctx context.Context, v access.Viewer, before id.ID) (List, error) {
	return s.list(ctx, v, before, "t.deleted = 0")
}

// Filter says which notes a list has. The zero value has all of them.
type Filter struct {
	Kinds []Kind    // any of these
	About []ref.Ref // about any of these, with the names from Counts. An empty list that is not nil has no notes
}

// Find returns the notes of the viewer that a filter lets through.
func (s *Service) Find(ctx context.Context, v access.Viewer, f Filter, before id.ID) (List, error) {
	where, args := "t.deleted = 0", []any(nil)
	if len(f.Kinds) > 0 {
		kinds := make([]string, len(f.Kinds))
		for i, k := range f.Kinds {
			kinds[i] = string(k)
		}
		where, args = where+" AND t.kind {{in texts}}", append(args, db.List(kinds))
	}
	if f.About != nil {
		about := make([]string, len(f.About))
		for i, r := range f.About {
			about[i] = r.String()
		}
		where, args = where+" AND t.about {{in texts}}", append(args, db.List(about))
	}
	return s.list(ctx, v, before, where, args...)
}

// Count is the number of notes of one kind about one thing.
type Count struct {
	Kind  Kind
	About ref.Ref // zero for the notes about nothing
	Notes int
}

// Counts returns how many notes the viewer has, without the bin. A thing has the name that it had when the person wrote about it.
func (s *Service) Counts(ctx context.Context, v access.Viewer) (list []Count, err error) {
	if !v.SignedIn() {
		return nil, errs.New(errs.SignIn, "sign in to see your notes")
	}
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		list, err = tx.All[Count]("SELECT kind, about, COUNT(*) AS notes FROM note_note WHERE author = ? AND deleted = 0 GROUP BY kind, about ORDER BY kind, about", v.User)
		return err
	})
	return list, err
}

// Pinned returns the notes that the viewer pinned, at most PageSize of them.
func (s *Service) Pinned(ctx context.Context, v access.Viewer) ([]Note, error) {
	l, err := s.list(ctx, v, 0, "t.deleted = 0 AND t.pinned = 1")
	return l.Notes, err
}

// Written is a note that a person made or changed in some time.
type Written struct {
	ID      id.ID
	Kind    Kind
	Title   string
	Start   string // the first words, as HTML
	Letters int    // the length of the text
	Saved   id.ID  // it has the time of the last save
}

// At returns when the person saved the note the last time.
func (w Written) At() time.Time { return w.Saved.Time() }

// Between returns the notes that a person saved the last time in some time, the oldest first. The end of the time is not in it.
func (s *Service) Between(ctx context.Context, v access.Viewer, from, to time.Time) (list []Written, err error) {
	if !v.SignedIn() {
		return nil, errs.New(errs.SignIn, "sign in to see your notes")
	}
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		list, err = tx.All[Written]("SELECT id, kind, title, start, LENGTH(body) AS letters, saved FROM note_note WHERE author = ? AND deleted = 0 AND saved >= ? AND saved < ? ORDER BY saved", v.User, id.At(from), id.At(to))
		return err
	})
	return list, err
}

// Bin returns the deleted notes. A note stays there for 30 days.
func (s *Service) Bin(ctx context.Context, v access.Viewer, before id.ID) (List, error) {
	return s.list(ctx, v, before, "t.deleted > 0")
}

func (s *Service) list(ctx context.Context, v access.Viewer, before id.ID, where string, args ...any) (List, error) {
	l := List{Notes: []Note{}}
	if !v.SignedIn() {
		return l, errs.New(errs.SignIn, "sign in to see your notes")
	}
	all := []any{v.User}
	if before > 0 {
		where += " AND t.saved < ?"
		args = append(args, before)
	}
	// A list needs no text, and a text can be long.
	const short = "t.id, t.author, t.aud, t.aud_id, t.kind, t.slug, t.title, '' AS body, '' AS html, t.html_v, t.start, t.version, t.pinned, t.saved, t.deleted, t.closed, t.about, t.place, t.made, '' AS front"
	var rows []row
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		rows, err = tx.All[row]("SELECT "+short+" FROM note_note t WHERE t.author = ? AND "+where+" ORDER BY t.saved DESC LIMIT ?", append(append(all, args...), PageSize+1)...)
		return err
	})
	if err != nil {
		return l, err
	}
	if len(rows) > PageSize {
		rows = rows[:PageSize]
		l.Next = rows[PageSize-1].Saved
	}
	for _, n := range rows {
		l.Notes = append(l.Notes, n.note())
	}
	return l, nil
}

func (s *Service) event(tx *db.Tx, kind string, n row, d *doc.Doc) error {
	e := event.Event{Kind: kind, Actor: n.Author, Object: ref.Of(ref.Note, n.ID), Author: n.Author, Audience: n.Audience, At: s.now()}
	if d != nil {
		e.About = d.Refs()
		if !n.About.IsZero() && !slices.Contains(e.About, n.About) {
			e.About = append(e.About, n.About)
		}
		for _, t := range d.Tags() {
			e.About = append(e.About, ref.Ref{Kind: ref.Tag, Key: t})
		}
	}
	return event.Append(tx, e, nil)
}
