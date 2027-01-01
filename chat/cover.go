package chat

import (
	"context"
	"slices"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

var errSection = errs.Field("section", "a message can be about a section of a book. This section does not exist, or you cannot see it")

// section checks the section of a draft.
func (s *Service) section(ctx context.Context, v access.Viewer, p Place, section ref.Ref) error {
	if section.IsZero() {
		return nil
	}
	if p.Direct() {
		return errs.Field("section", "a message in a conversation is never covered, so it has no section")
	}
	if section.Kind != ref.Section || s.opt.Cards == nil {
		return errSection
	}
	cards, err := s.opt.Cards(access.With(ctx, v), []ref.Ref{section})
	if _, ok := cards[section]; err == nil && !ok {
		err = errSection
	}
	return err
}

// part is what the cover needs to know about a message.
type part struct {
	space, author id.ID
	section       ref.Ref
}

// veil says which messages a viewer sees covered.
type veil struct {
	viewer id.ID
	cards  map[ref.Ref]ref.Card
	read   map[ref.Ref]bool
	open   []id.ID // the spaces where the viewer switched the cover off
	off    bool    // nothing is covered
}

// veil looks at the sections of some messages. Without a section it asks nobody.
func (s *Service) veil(ctx context.Context, v access.Viewer, list []part) (x veil, err error) {
	var sections []ref.Ref
	var spaces []id.ID
	for _, m := range list {
		if m.section.IsZero() {
			continue
		}
		if !slices.Contains(sections, m.section) {
			sections = append(sections, m.section)
		}
		if !slices.Contains(spaces, m.space) {
			spaces = append(spaces, m.space)
		}
	}
	x.viewer, x.off = v.User, !s.CanCover() || !v.SignedIn()
	if len(sections) == 0 || s.opt.Cards == nil {
		return x, nil
	}
	if x.cards, err = s.opt.Cards(access.With(ctx, v), sections); err != nil || x.off {
		return x, err
	}
	if x.read, err = s.opt.Known(ctx, v, sections); err != nil {
		return x, err
	}
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		x.open, err = tx.All[id.ID]("SELECT space FROM chat_open WHERE person = ? AND space {{in ids}}", v.User, db.List(spaces))
		return err
	})
	return x, err
}

// over returns the card of the section of a message, and whether the viewer sees the message covered. A section that is not in the library any more covers nothing, because nobody can read it.
func (x veil) over(m part) (*ref.Card, bool) {
	c, ok := x.cards[m.section]
	if !ok {
		return nil, false
	}
	return &c, !x.off && m.author != x.viewer && !x.read[m.section] && !slices.Contains(x.open, m.space)
}

// CanCover reports whether the site covers messages at all.
func (s *Service) CanCover() bool { return s.opt.Known != nil && s.opt.Cards != nil }

// Covers reports whether the viewer sees a message in a space covered when it is about a section that they did not read. It is so until the viewer changes it.
func (s *Service) Covers(ctx context.Context, v access.Viewer, space id.ID) (yes bool, err error) {
	if !s.CanCover() || !v.SignedIn() {
		return false, nil
	}
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		yes, err = tx.One[bool]("SELECT NOT EXISTS (SELECT 1 FROM chat_open WHERE person = ? AND space = ?)", v.User, space)
		return err
	})
	return yes, err
}

// Cover changes what Covers returns.
func (s *Service) Cover(ctx context.Context, v access.Viewer, space id.ID, yes bool) error {
	if !v.SignedIn() {
		return errs.New(errs.SignIn, "sign in to change this")
	}
	if _, err := s.place(ctx, v, space); err != nil {
		return err
	}
	query := "INSERT INTO chat_open (person, space) VALUES (?, ?) ON CONFLICT DO NOTHING"
	if yes {
		query = "DELETE FROM chat_open WHERE person = ? AND space = ?"
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.Exec(query, v.User, space)
		return err
	})
}

// On returns the topic about a thing in a space. Without one, the error has the kind errs.NotFound, and the first message with the field About of Draft starts it.
func (s *Service) On(ctx context.Context, v access.Viewer, space id.ID, thing ref.Ref) (Topic, error) {
	p, err := s.place(ctx, v, space)
	if err != nil {
		return Topic{}, err
	}
	var rows []topicRow
	if err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		rows, err = tx.All[topicRow]("SELECT "+topicColumns+" FROM chat_topic t WHERE t.space = ? AND t.mark = ? AND t.last > ?", space, aboutMark(thing), p.floor())
		return err
	}); err != nil {
		return Topic{}, err
	}
	if len(rows) == 0 {
		return Topic{}, errTopic
	}
	list, err := s.topics(ctx, v, p, rows)
	if err != nil {
		return Topic{}, err
	}
	return list[0], nil
}

// aboutMark is the mark of the topic about a thing.
func aboutMark(thing ref.Ref) string { return "about:" + thing.String() }
