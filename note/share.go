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
	people, err := s.opt.People.People(ctx, []id.ID{n.Author})
	if err != nil {
		return row{}, author, err
	}
	author, ok := people[n.Author]
	if !ok {
		return row{}, author, errLink // the account is closed
	}
	return n, author, nil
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

// Copy returns the card and the text of a note for a report to the moderators. A note without a link is private, so it does not exist for them.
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

// Inspect returns the HTML of a note with a link for the page of a report. The caller must check that the viewer is a moderator with a report about it.
func (s *Service) Inspect(ctx context.Context, v access.Viewer, view doc.View, object ref.Ref) (string, error) {
	n, err := s.reported(ctx, object)
	if err != nil {
		return "", err
	}
	return s.show(ctx, v, view, n)
}

// reported returns a note that has a link, also when a moderator closed it.
func (s *Service) reported(ctx context.Context, object ref.Ref) (n row, err error) {
	return n, s.db.Read(ctx, func(tx *db.Tx) (err error) {
		if n, err = s.find(tx, object); err != nil {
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

// Hide closes the links of a note, or opens them again. The author keeps the note.
func (s *Service) Hide(tx *db.Tx, object ref.Ref, hide bool) error {
	n, err := s.find(tx, object)
	if err != nil {
		return err
	}
	_, err = tx.Exec("UPDATE note_note SET closed = ? WHERE id = ?", hide, n.ID)
	return err
}

// Remove deletes all links of a note. The author keeps the note, because it is private again.
func (s *Service) Remove(tx *db.Tx, object ref.Ref) error {
	n, err := s.find(tx, object)
	if err != nil {
		return err
	}
	return access.DeleteLinksOf(tx, ref.Of(ref.Note, n.ID))
}
