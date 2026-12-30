package note

import (
	"context"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// Link lets everybody who has it read one note. Its secret is shown once, when it is made.
type Link struct {
	ID     string    `json:"id"`              // to delete it. It does not open the note
	Secret string    `json:"secret,omitzero"` // only in the answer of Share
	Made   time.Time `json:"made"`
	Ends   time.Time `json:"ends,omitzero"`
}

// Shared is a note as a reader of a link sees it. A link in the text to another note is plain words, because that note is private.
type Shared struct {
	ID     id.ID         `json:"-"` // for the features that keep something about the note. It proves nothing
	Title  string        `json:"title"`
	HTML   string        `json:"html"`
	Author access.Person `json:"author"`
	Day    time.Time     `json:"day,omitzero"` // the note is the page of this day
	Saved  time.Time     `json:"saved"`
}

// SharedKind is the kind of a reference with the secret of a link as its key. A reader uses it to report a note, because the id of a note proves nothing.
const SharedKind ref.Kind = "shared"

const maxLinks = 20 // of one note

var (
	errLink   = errs.New(errs.NotFound, "this link does not work any more. Ask the person who gave it to you for a new one")
	errClosed = errs.New(errs.Denied, "a moderator closed the links of this note")
)

// Share makes a link. Ends is zero for a link that works until it is deleted.
func (s *Service) Share(ctx context.Context, v access.Viewer, note id.ID, ends time.Time) (l Link, err error) {
	n, err := s.one(ctx, v, note)
	switch {
	case err != nil:
		return l, err
	case !n.Deleted.IsZero():
		return l, errs.New(errs.Conflict, "this note is in the bin. Take it out before you change it")
	case n.Closed:
		return l, errClosed
	case !ends.IsZero() && !ends.After(s.now()):
		return l, errs.Field("ends", "this time is over")
	}
	if err := s.opt.Pace.Person(v.User, 1); err != nil {
		return l, err
	}
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		if _, err := tx.Exec("DELETE FROM access_link WHERE object = ? AND ends > 0 AND ends <= ?", ref.Of(ref.Note, note), s.now()); err != nil {
			return err
		}
		have, err := access.Links(tx, ref.Of(ref.Note, note))
		if err != nil {
			return err
		}
		if len(have) >= maxLinks {
			return errs.New(errs.Conflict, "a note has at most %d links. Delete one of them first", maxLinks)
		}
		made, secret, err := access.NewLink(tx, v.User, ref.Of(ref.Note, note), ends)
		l = Link{ID: made.Hash, Secret: secret, Made: made.Made, Ends: made.Ends}
		return err
	})
	return l, err
}

// Links returns the links of a note, the newest first. The ones that ended are not there.
func (s *Service) Links(ctx context.Context, v access.Viewer, note id.ID) ([]Link, error) {
	if _, err := s.one(ctx, v, note); err != nil {
		return nil, err
	}
	out := []Link{}
	err := s.db.Read(ctx, func(tx *db.Tx) error {
		list, err := access.Links(tx, ref.Of(ref.Note, note))
		for _, l := range list {
			if l.Ends.IsZero() || l.Ends.After(s.now()) {
				out = append(out, Link{ID: l.Hash, Made: l.Made, Ends: l.Ends})
			}
		}
		return err
	})
	return out, err
}

// Readers says who can read a note, other than its author.
type Readers struct {
	Links int  // everybody with one of these links
	Lent  bool // people who need no link, as the ones of a group with the note on its shelf
}

// Readers returns who can read a note of the viewer. A note in the bin, and one that a moderator closed, has no readers.
func (s *Service) Readers(ctx context.Context, v access.Viewer, note id.ID) (out Readers, err error) {
	n, err := s.one(ctx, v, note)
	if err != nil || n.Closed || !n.Deleted.IsZero() {
		return out, err
	}
	links, err := s.Links(ctx, v, note)
	if err != nil {
		return out, err
	}
	out.Links = len(links)
	if s.opt.Lent != nil {
		out.Lent, err = s.opt.Lent(ctx, ref.Of(ref.Note, note))
	}
	return out, err
}

// Unshare deletes a link. It stops at once.
func (s *Service) Unshare(ctx context.Context, v access.Viewer, note id.ID, link string) error {
	links, err := s.Links(ctx, v, note)
	if err != nil {
		return err
	}
	for _, l := range links {
		if l.ID == link {
			return s.db.Write(ctx, func(tx *db.Tx) error { return access.DeleteLink(tx, v.User, link) })
		}
	}
	return errs.New(errs.NotFound, "this link does not exist")
}

// open returns the note of a link and its author.
func (s *Service) open(ctx context.Context, secret string) (n row, author access.Person, err error) {
	if s.opt.People == nil {
		return n, author, errLink
	}
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		object, err := access.OpenLink(tx, secret)
		if err != nil {
			return err
		}
		n, err = shared(tx, object)
		return err
	})
	if errs.KindOf(err) == errs.NotFound {
		err = errLink
	}
	if err != nil {
		return row{}, author, err
	}
	author, ok, err := s.author(ctx, n)
	if err == nil && !ok {
		err = errLink // the account is closed
	}
	if err != nil {
		return row{}, author, err
	}
	return n, author, nil
}

func (s *Service) author(ctx context.Context, n row) (access.Person, bool, error) {
	people, err := s.opt.People.People(ctx, []id.ID{n.Author})
	p, ok := people[n.Author]
	return p, ok, err
}

// Lent returns notes without their texts for people who can read them without a link, as on the shelf of a group. The caller must check that the author gave them. A note in the bin and a note that a moderator closed are left out.
func (s *Service) Lent(ctx context.Context, notes ...id.ID) (map[id.ID]Shared, error) {
	out := make(map[id.ID]Shared, len(notes))
	if s.opt.People == nil || len(notes) == 0 {
		return out, nil
	}
	const short = "t.id, t.author, t.kind, t.slug, t.title, t.saved"
	var rows []row
	if err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		rows, err = tx.All[row]("SELECT "+short+" FROM note_note t WHERE t.id {{in ids}} AND t.deleted = 0 AND t.closed = 0", db.List(notes))
		return err
	}); err != nil {
		return nil, err
	}
	ids := make([]id.ID, len(rows))
	for i, n := range rows {
		ids[i] = n.Author
	}
	people, err := s.opt.People.People(ctx, ids)
	for _, n := range rows {
		if p, ok := people[n.Author]; ok {
			out[n.ID] = Shared{ID: n.ID, Title: n.Title, Author: p, Day: n.note().Day(), Saved: n.Saved.Time()}
		}
	}
	return out, err
}

// ReadLent returns one note of Lent with its text. The caller must check the same.
func (s *Service) ReadLent(ctx context.Context, v access.Viewer, view doc.View, note id.ID) (Shared, error) {
	if s.opt.People == nil {
		return Shared{}, errGone
	}
	var n row
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		n, err = shared(tx, ref.Of(ref.Note, note))
		return err
	})
	if errs.KindOf(err) == errs.NotFound && err != nil {
		return Shared{}, errGone
	}
	if err != nil {
		return Shared{}, err
	}
	author, ok, err := s.author(ctx, n)
	if err != nil {
		return Shared{}, err
	}
	if !ok {
		return Shared{}, errGone
	}
	html, err := s.show(ctx, v, view, n)
	return Shared{ID: n.ID, Title: n.Title, HTML: html, Author: author, Day: n.note().Day(), Saved: n.Saved.Time()}, err
}

// shared returns a note that has a link which can work.
func shared(tx *db.Tx, object ref.Ref) (row, error) {
	x, ok := object.ID()
	if !ok || object.Kind != ref.Note {
		return row{}, errGone
	}
	return tx.One[row]("SELECT "+columns+" FROM note_note t WHERE t.id = ? AND t.deleted = 0 AND t.closed = 0", x)
}

// Read returns the note of a link. A link in its text goes to the concept, and never to another note.
func (s *Service) Read(ctx context.Context, v access.Viewer, view doc.View, secret string) (Shared, error) {
	n, author, err := s.open(ctx, secret)
	if err != nil {
		return Shared{}, err
	}
	html, err := s.show(ctx, v, view, n)
	return Shared{ID: n.ID, Title: n.Title, HTML: html, Author: author, Day: n.note().Day(), Saved: n.Saved.Time()}, err
}

// Linked returns what Read returns, without the text.
func (s *Service) Linked(ctx context.Context, secret string) (Shared, error) {
	n, author, err := s.open(ctx, secret)
	return Shared{ID: n.ID, Title: n.Title, Author: author, Day: n.note().Day(), Saved: n.Saved.Time()}, err
}

func (s *Service) show(ctx context.Context, v access.Viewer, view doc.View, n row) (string, error) {
	if err := s.renew(&n); err != nil {
		return "", err
	}
	err := doc.Finish(ctx, func(ctx context.Context, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
		if s.opt.Cards == nil {
			return nil, nil
		}
		return s.opt.Cards(access.With(ctx, v), refs)
	}, view, &n.HTML)
	return n.HTML, err
}

// Copy returns the card and the text of a note for a report to the moderators. A note that nobody shared is private, so it does not exist for them.
func (s *Service) Copy(ctx context.Context, object ref.Ref) (card ref.Card, text string, err error) {
	var n row
	if object.Kind == SharedKind {
		n, _, err = s.open(ctx, object.Key)
	} else {
		n, err = s.reported(ctx, object)
	}
	if err != nil {
		return card, "", err
	}
	return ref.Card{Ref: ref.Of(ref.Note, n.ID), Title: n.Title, Author: n.Author}, n.Body, nil
}

// Inspect returns the HTML of a shared note for the page of a report. The caller must check that the viewer is a moderator with a report about it.
func (s *Service) Inspect(ctx context.Context, v access.Viewer, view doc.View, object ref.Ref) (string, error) {
	n, err := s.reported(ctx, object)
	if err != nil {
		return "", err
	}
	return s.show(ctx, v, view, n)
}

// reported returns a note that other people can read, also when a moderator closed it.
func (s *Service) reported(ctx context.Context, object ref.Ref) (n row, err error) {
	var lent bool
	if s.opt.Lent != nil && object.Kind == ref.Note {
		if lent, err = s.opt.Lent(ctx, object); err != nil {
			return n, err
		}
	}
	return n, s.db.Read(ctx, func(tx *db.Tx) (err error) {
		if n, err = s.find(tx, object); err != nil || lent {
			return err
		}
		links, err := access.Links(tx, ref.Of(ref.Note, n.ID))
		if err == nil && len(links) == 0 {
			err = errGone
		}
		return err
	})
}

// find returns a note that is not in the bin.
func (s *Service) find(tx *db.Tx, object ref.Ref) (row, error) {
	x, ok := object.ID()
	if !ok || object.Kind != ref.Note {
		return row{}, errGone
	}
	n, err := tx.One[row]("SELECT "+columns+" FROM note_note t WHERE t.id = ? AND t.deleted = 0", x)
	if errs.KindOf(err) == errs.NotFound {
		err = errGone
	}
	return n, err
}

// Hide closes a note for all other people, or opens it again. The author keeps the note.
func (s *Service) Hide(tx *db.Tx, object ref.Ref, hide bool) error {
	n, err := s.find(tx, object)
	if err != nil {
		return err
	}
	_, err = tx.Exec("UPDATE note_note SET closed = ? WHERE id = ?", hide, n.ID)
	return err
}

// Remove deletes all links of a note, and takes it back from Options.Lent. The author keeps the note, because it is private again.
func (s *Service) Remove(tx *db.Tx, object ref.Ref) error {
	n, err := s.find(tx, object)
	if err != nil {
		return err
	}
	if s.opt.Withdraw != nil {
		if err := s.opt.Withdraw(tx, object); err != nil {
			return err
		}
	}
	return access.DeleteLinksOf(tx, ref.Of(ref.Note, n.ID))
}
