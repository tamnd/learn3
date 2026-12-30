package note

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
)

// Draft is a new note. Without a title, the first line of the text is the title.
type Draft struct {
	Title string `json:"title"`
	Text  string `json:"text"`
	Place *Place `json:"place,omitzero"` // what the note is about. Then a note without a title has the one of the place, and the text can be empty
	Kind  Kind   `json:"kind,omitzero"`  // empty, or "understood" for a note with a place and a short text
}

// short looks at the size of a note of the kind Understood.
func (w written) short() error {
	if n := utf8.RuneCountInString(w.body); n > MaxSentence {
		return errs.Field("text", "write at most %d characters about what you understood, and this has %d", MaxSentence, n)
	}
	return nil
}

// Create makes a note. A note with a date as its title is the page of that day.
func (s *Service) Create(ctx context.Context, v access.Viewer, d Draft) (Note, error) {
	if !v.SignedIn() {
		return Note{}, errs.New(errs.SignIn, "sign in to write a note")
	}
	w, err := s.read(d.Text)
	if err != nil {
		return Note{}, err
	}
	understood := d.Kind == Understood
	switch {
	case d.Kind != "" && !understood:
		return Note{}, errs.Field("kind", "a new note can have the kind understood, or none")
	case understood && (d.Place == nil || d.Place.Ref.IsZero()):
		return Note{}, errs.Field("place", "say which section you understood")
	case understood && strings.TrimSpace(w.body) == "":
		return Note{}, errs.Field("text", "write what you understood")
	case understood:
		if err := w.short(); err != nil {
			return Note{}, err
		}
		d.Title = ""
	}
	n := row{ID: s.opt.IDs.Next(), Author: v.User, Kind: Page, Body: w.body, HTML: w.html, HTMLVersion: doc.Version, Version: 1}
	if d.Place != nil && !d.Place.Ref.IsZero() {
		thing, err := s.where(ctx, v, *d.Place)
		if err != nil {
			return Note{}, err
		}
		if strings.TrimSpace(d.Title) == "" {
			d.Title, n.Kind = cut(thing, MaxTitle-1), Margin
			if understood {
				n.Kind = Understood
			}
		}
		if err := n.put(*d.Place); err != nil {
			return Note{}, err
		}
	}
	if n.Title, err = title(d.Title, w); err != nil {
		return Note{}, err
	}
	if err := s.opt.Pace.Person(v.User, 1); err != nil {
		return Note{}, err
	}
	n.Saved, n.Start = n.ID, s.first(n, w)
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		if err := s.claim(tx, &n); err != nil {
			return err
		}
		return s.insert(tx, n, w.doc)
	})
	if err != nil {
		return Note{}, err
	}
	return n.note(), nil
}

// insert stores a new note that has its name.
func (s *Service) insert(tx *db.Tx, n row, d *doc.Doc) error {
	_, err := tx.Exec("INSERT INTO note_note (id, author, aud, aud_id, kind, slug, title, body, html, html_v, start, version, pinned, saved, deleted, about, place, made, front) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		n.ID, n.Author, n.Level, n.Space, string(n.Kind), n.Slug, n.Title, n.Body, n.HTML, n.HTMLVersion, n.Start, n.Version, n.Pinned, n.Saved, n.Deleted, n.About, n.Place, n.Made, n.Front)
	if err != nil {
		return err
	}
	if err := s.link(tx, n, d); err != nil {
		return err
	}
	if !n.Deleted.IsZero() {
		return nil // it goes into the bin, so nobody hears about it
	}
	return s.event(tx, "note.created", n, d)
}

// base is the name that comes from the title.
func (n row) base() string {
	if n.Kind.Placed() {
		return string(n.Kind) + "-" + doc.Slug(n.Title)
	}
	return doc.Slug(n.Title)
}

// claim gives a note its name and its kind. The name comes from the title. A number goes behind it when another note has the name now, and a name that is only the old name of a note is free.
func (s *Service) claim(tx *db.Tx, n *row) error {
	base := n.base()
	for i := 1; ; i++ {
		name := base
		if i > 1 {
			name += "-" + strconv.Itoa(i)
		}
		if ok, err := take(tx, n, name); ok || err != nil {
			return err
		}
	}
}

// claimAs is claim for a note that had a name before. It gets the same name back when it is free and comes from the title.
func (s *Service) claimAs(tx *db.Tx, n *row, name string) error {
	if number, ok := strings.CutPrefix(name, n.base()+"-"); ok {
		if _, err := strconv.ParseUint(number, 10, 31); err == nil {
			if ok, err := take(tx, n, name); ok || err != nil {
				return err
			}
		}
	}
	return s.claim(tx, n)
}

// take gives a name to a note, when no other note has it now.
func take(tx *db.Tx, n *row, name string) (bool, error) {
	taken, err := tx.One[int]("SELECT COUNT(*) FROM note_name m JOIN note_note t ON t.id = m.note WHERE m.author = ? AND m.name = ? AND t.id <> ? AND t.slug = m.name AND t.deleted = 0", n.Author, name, n.ID)
	if err != nil || taken > 0 {
		return false, err
	}
	n.Slug = name
	if !n.Kind.Placed() {
		n.Kind = Page
		if day(name) {
			n.Kind = Log
		}
	}
	_, err = tx.Exec("INSERT INTO note_name (author, name, note) VALUES (?, ?, ?) ON CONFLICT (author, name) DO UPDATE SET note = excluded.note", n.Author, name, n.ID)
	return err == nil, err
}

// Day returns the page of a day, as "2027-03-01", and makes it when it is not there.
func (s *Service) Day(ctx context.Context, v access.Viewer, date string) (Note, error) {
	if !day(date) {
		return Note{}, errs.Field("day", "a day is a date, as 2027-03-01")
	}
	n, err := s.Named(ctx, v, date)
	if errs.KindOf(err) == errs.NotFound && v.SignedIn() {
		return s.Create(ctx, v, Draft{Title: date})
	}
	return n, err
}

// Save has the changes of a note. A field that is nil stays as it is.
type Save struct {
	Version int     `json:"version"` // the version that the writer started from
	Title   *string `json:"title"`
	Text    *string `json:"text"`
	Pinned  *bool   `json:"pinned"`
	Front   *string `json:"front"` // lines for another program, for the top of the file of the note
}

// Save changes a note. When the note has a newer version than the writer started from, the result has the changes of both. When both changed the same lines, the error has the kind Conflict and nothing is stored.
func (s *Service) Save(ctx context.Context, v access.Viewer, note id.ID, e Save) (Note, error) {
	for {
		n, done, err := s.save(ctx, v, note, e)
		if err != nil || done {
			return n, err
		}
		// Another save was faster. The next round sees its text.
	}
}

func (s *Service) save(ctx context.Context, v access.Viewer, note id.ID, e Save) (_ Note, done bool, err error) {
	n, err := s.one(ctx, v, note)
	if err != nil {
		return Note{}, false, err
	}
	if !n.Deleted.IsZero() {
		return Note{}, false, errs.New(errs.Conflict, "this note is in the bin. Take it out before you change it")
	}
	if e.Version < 1 || e.Version > n.Version {
		return Note{}, false, errs.Field("version", "this note has no version %d", e.Version)
	}
	was, body, merged := n, n.Body, false
	base := version{Title: n.Title, Body: n.Body}
	if e.Version != n.Version {
		base, err = s.version(ctx, n.ID, e.Version)
		if errs.KindOf(err) == errs.NotFound {
			return Note{}, false, errBoth // so old that the version is gone
		}
		if err != nil {
			return Note{}, false, err
		}
	}
	if e.Text != nil {
		sent, err := s.read(*e.Text)
		if err != nil {
			return Note{}, false, err
		}
		var ok bool
		if body, ok = Merge(base.Body, n.Body, sent.body); !ok {
			return Note{}, false, errBoth
		}
		merged = body != sent.body
	}
	w, err := s.read(body)
	if err != nil {
		return Note{}, false, err
	}
	if e.Title != nil {
		t, err := title(*e.Title, w)
		if err != nil {
			return Note{}, false, err
		}
		if t != base.Title {
			n.Title = t
			if n.Kind.Placed() {
				n.Kind = Page
			}
		}
	}
	if n.Kind == Understood {
		if err := w.short(); err != nil {
			return Note{}, false, err
		}
	}
	if e.Pinned != nil {
		n.Pinned = *e.Pinned
	}
	if e.Front != nil {
		n.Front = lines.Replace(strings.ToValidUTF8(*e.Front, ""))
		if err := checkFront(n.Front); err != nil {
			return Note{}, false, err
		}
	}
	if w.body == was.Body && n.Title == was.Title && n.Front == was.Front {
		if n.Pinned != was.Pinned {
			err = s.db.Write(ctx, func(tx *db.Tx) error {
				_, err := tx.Exec("UPDATE note_note SET pinned = ? WHERE id = ?", n.Pinned, n.ID)
				return err
			})
		}
		return n.note(), true, err
	}
	if err := s.opt.Pace.Person(v.User, 1); err != nil {
		return Note{}, false, err
	}
	n.Body, n.HTML, n.HTMLVersion, n.Start = w.body, w.html, doc.Version, s.first(n, w)
	n.Version++
	n.Saved = s.opt.IDs.Next()
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		if n.Title != was.Title {
			if err := s.claim(tx, &n); err != nil {
				return err
			}
		}
		k, err := tx.Exec("UPDATE note_note SET kind = ?, slug = ?, title = ?, body = ?, html = ?, html_v = ?, start = ?, version = ?, pinned = ?, saved = ?, front = ? WHERE id = ? AND version = ? AND deleted = 0",
			string(n.Kind), n.Slug, n.Title, n.Body, n.HTML, n.HTMLVersion, n.Start, n.Version, n.Pinned, n.Saved, n.Front, n.ID, was.Version)
		if err != nil {
			return err
		}
		if k == 0 {
			return errFaster
		}
		if _, err := tx.Exec("INSERT INTO note_version (note, n, title, body, at) VALUES (?, ?, ?, ?, ?)", n.ID, was.Version, was.Title, was.Body, was.Saved.Time()); err != nil {
			return err
		}
		if n.Version%thinEvery == 0 {
			if err := s.thin(tx, n.ID); err != nil {
				return err
			}
		}
		if err := s.link(tx, n, w.doc); err != nil {
			return err
		}
		return s.event(tx, "note.edited", n, w.doc)
	})
	if err == errFaster { //nolint:errorlint // it is this value, and no other error has it inside
		return Note{}, false, nil
	}
	out := n.note()
	out.Merged = merged
	return out, true, err
}

var errFaster = errs.New(errs.Conflict, "another save was faster")

var errBoth = errs.New(errs.Conflict, "this note changed on another device, in the same place. Look at both texts and choose")

// Version is an old text of a note.
type Version struct {
	N     int       `json:"n"`
	Title string    `json:"title"`
	Text  string    `json:"text,omitzero"` // empty in a list
	At    time.Time `json:"at"`
}

type version struct {
	N     int
	Title string
	Body  string
	At    time.Time
}

func (s *Service) version(ctx context.Context, note id.ID, n int) (o version, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		o, err = tx.One[version]("SELECT n, title, body, at FROM note_version WHERE note = ? AND n = ?", note, n)
		return err
	})
	return o, err
}

// Versions returns the old versions of a note without their texts, the newest first.
func (s *Service) Versions(ctx context.Context, v access.Viewer, note id.ID) ([]Version, error) {
	if _, err := s.one(ctx, v, note); err != nil {
		return nil, err
	}
	list := []Version{}
	err := s.db.Read(ctx, func(tx *db.Tx) error {
		for o, err := range tx.Rows[version]("SELECT n, title, '' AS body, at FROM note_version WHERE note = ? ORDER BY n DESC", note) {
			if err != nil {
				return err
			}
			list = append(list, Version{N: o.N, Title: o.Title, At: o.At})
		}
		return nil
	})
	return list, err
}

// Version returns an old version with its text. To go back to it, save its text.
func (s *Service) Version(ctx context.Context, v access.Viewer, note id.ID, n int) (Version, error) {
	if _, err := s.one(ctx, v, note); err != nil {
		return Version{}, err
	}
	o, err := s.version(ctx, note, n)
	if errs.KindOf(err) == errs.NotFound {
		err = errs.New(errs.NotFound, "this version is not there")
	}
	return o.public(), err
}

func (o version) public() Version { return Version{N: o.N, Title: o.Title, Text: o.Body, At: o.At} }

// thinEvery is the number of saves between two looks at the old versions.
const thinEvery = 20

// thin deletes old versions, so a note that is saved each few seconds does not grow without end.
func (s *Service) thin(tx *db.Tx, note id.ID) error {
	list, err := tx.All[version]("SELECT n, '' AS title, '' AS body, at FROM note_version WHERE note = ? ORDER BY n DESC", note)
	if err != nil {
		return err
	}
	drop := surplus(s.now(), list)
	if len(drop) == 0 {
		return nil
	}
	_, err = tx.Exec("DELETE FROM note_version WHERE note = ? AND n {{in ids}}", note, db.List(drop))
	return err
}

// surplus returns the versions to delete, from a list with the newest first. All versions of the last hour stay. Before that, the last one stays of each 10 minutes for a day, of each hour for a week, of each day for a year, and then of each 30 days.
func surplus(now time.Time, list []version) (drop []id.ID) {
	var last time.Time
	for _, o := range list {
		age, step := now.Sub(o.At), time.Duration(0)
		switch {
		case age > 365*24*time.Hour:
			step = 30 * 24 * time.Hour
		case age > 7*24*time.Hour:
			step = 24 * time.Hour
		case age > 24*time.Hour:
			step = time.Hour
		case age > time.Hour:
			step = 10 * time.Minute
		}
		at := o.At.Truncate(max(step, 1))
		if step > 0 && at.Equal(last.Truncate(step)) {
			drop = append(drop, id.ID(o.N))
			continue
		}
		last = o.At
	}
	return slices.Clip(drop)
}
