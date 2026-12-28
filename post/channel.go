package post

import (
	"cmp"
	"context"
	"slices"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// Channel is a place in a group for the news of the people who run it, as one viewer sees it.
type Channel struct {
	ID       id.ID
	Name     string
	About    string          // some words about it
	Above    ref.Card        // the group, for a link
	Audience access.Audience // everybody who can read the posts
	Rights   ChannelRights
}

// ChannelRights says what a viewer can do in a channel with news.
type ChannelRights struct {
	Read   bool
	Start  bool // new posts
	Write  bool // replies
	Delete bool // the posts of other people. The person then also sees the posts of people whom they blocked
}

// May says what the viewer can do with a post in a channel.
type May struct {
	Answer bool `json:"answer"`
	Edit   bool `json:"edit"`   // their own post
	Delete bool `json:"delete"` // also when another person wrote it
}

var (
	errNoChannel = errs.New(errs.NotFound, "this channel does not exist, or you cannot see it")
	errNoNews    = errs.New(errs.Denied, "you cannot post in this channel")
	errSilent    = errs.New(errs.Denied, "you cannot reply in this channel")
)

// Channel returns a channel with news that the viewer can read.
func (s *Service) Channel(ctx context.Context, v access.Viewer, channel id.ID) (Channel, error) {
	if s.opt.Channels == nil || channel == 0 {
		return Channel{}, errNoChannel
	}
	c, err := s.opt.Channels(ctx, v, channel)
	if err == nil && (c.ID != channel || !c.Rights.Read) {
		err = errNoChannel
	}
	if err != nil {
		return Channel{}, err
	}
	return c, nil
}

// channel returns the channel of a post. It is nil for a post that is not in one, and for a channel that the viewer cannot read.
func (s *Service) channel(ctx context.Context, v access.Viewer, p row) (*Channel, error) {
	if p.Channel == 0 || p.place != nil {
		return p.place, nil
	}
	c, err := s.Channel(ctx, v, p.Channel)
	switch {
	case err == nil:
		return &c, nil
	case errs.KindOf(err) == errs.NotFound:
		return nil, nil
	}
	return nil, err
}

// readable says that a viewer can read a post with an audience. For a post in a channel it fills the channel, which alone says who can read. So a person who left the group cannot open their own posts there.
func (s *Service) readable(ctx context.Context, v access.Viewer, p *row, aud access.Audience) (bool, error) {
	if p.Channel == 0 {
		return v.CanRead(p.Author, aud), nil
	}
	c, err := s.channel(ctx, v, *p)
	p.place = c
	return c != nil && (aud.Level != access.Private || p.by(v)), err
}

// tends says that the viewer looks after the channel of the post.
func (p row) tends() bool { return p.place != nil && p.place.Rights.Delete }

// silent returns an error for a viewer who cannot write such a post in its channel.
func (p row) silent() error {
	switch {
	case p.place == nil:
	case p.Root != 0 && !p.place.Rights.Write:
		return errSilent
	case p.Root == 0 && !p.place.Rights.Start:
		return errNoNews
	}
	return nil
}

func (p row) may(v access.Viewer) *May {
	if p.place == nil {
		return nil
	}
	return &May{Answer: p.place.Rights.Write && !p.hidden(), Edit: p.by(v) && p.silent() == nil, Delete: p.by(v) || p.tends()}
}

// guard stops a new post when another audience can read the channel since the look at it. Shift changes the same row.
func (s *Service) guard(tx *db.Tx, c *Channel) error {
	if c == nil {
		return nil
	}
	if _, err := tx.Exec("INSERT INTO post_channel (id, aud, aud_id) VALUES (?, ?, ?) ON CONFLICT DO NOTHING", c.ID, c.Audience.Level, c.Audience.Space); err != nil {
		return err
	}
	now, err := tx.One[access.Audience]("SELECT aud, aud_id FROM post_channel WHERE id = ?", c.ID)
	if err == nil && now != c.Audience {
		err = errs.New(errs.Conflict, "the channel changed at this moment. Try again")
	}
	return err
}

// News returns a channel with its posts, without the replies. Before is zero for the newest page.
func (s *Service) News(ctx context.Context, v access.Viewer, channel, before id.ID) (Channel, Page, error) {
	c, err := s.Channel(ctx, v, channel)
	if err != nil {
		return c, Page{}, err
	}
	hidden := []id.ID{}
	if !c.Rights.Delete {
		if hidden, err = s.hidden(ctx, v); err != nil {
			return c, Page{}, err
		}
	}
	page, err := s.page(ctx, v, hidden, func(tx *db.Tx) ([]row, error) {
		list, err := tx.All[row]("SELECT "+columns+" FROM post_post p WHERE p.channel > 0 AND p.channel = ? AND p.root = 0 AND p.id < ? AND p.deleted = 0 AND (p.aud > 0 OR p.author = ?) AND NOT (p.author {{in ids}}) ORDER BY p.id DESC LIMIT ?",
			channel, top(before), v.User, db.List(hidden), pageSize+1)
		for i := range list {
			list[i].place = &c
		}
		return list, err
	})
	return c, page, err
}

// joined returns the news in the channels of the groups that the viewer is in, one post more than a page.
func joined(tx *db.Tx, v access.Viewer, hidden []id.ID, before id.ID) ([]row, error) {
	return tx.All[row]("SELECT "+columns+" FROM post_post p WHERE p.channel > 0 AND p.root = 0 AND p.aud = 1 AND p.aud_id {{in ids}} AND p.id < ? AND p.deleted = 0 AND NOT (p.author {{in ids}}) ORDER BY p.id DESC LIMIT ?",
		db.List(v.Spaces), before, db.List(hidden), pageSize+1)
}

// merge puts two lists together, the newest post first, and keeps one post more than a page.
func merge(a, b []row) []row {
	list := slices.Concat(a, b)
	slices.SortFunc(list, func(a, b row) int { return cmp.Compare(b.ID, a.ID) })
	return list[:min(len(list), pageSize+1)]
}

const shiftKind = "news.shifted"

// shiftStep is the number of posts that one step takes after a channel was opened, closed or deleted.
const shiftStep = 200

// shift is the data of the event news.shifted: the last post of the step before.
type shift struct {
	After id.ID `json:"after,omitzero"`
}

// Shift says who can read the posts of a channel from now on. The feature that has the channels calls it in the transaction that opens, closes or deletes one. With the empty audience, the channel is deleted: nobody can read it from this moment, and its posts go away a little later. The program needs the event bus for it.
func (s *Service) Shift(tx *db.Tx, channel id.ID, to access.Audience) error {
	if _, err := tx.Exec("INSERT INTO post_channel (id, aud, aud_id) VALUES (?, ?, ?) ON CONFLICT (id) DO UPDATE SET aud = excluded.aud, aud_id = excluded.aud_id", channel, to.Level, to.Space); err != nil {
		return err
	}
	const in = "channel > 0 AND channel = ?"
	if _, err := tx.Exec("UPDATE post_hidden SET aud = ?, aud_id = ? WHERE post IN (SELECT id FROM post_post WHERE "+in+")", to.Level, to.Space, channel); err != nil {
		return err
	}
	// A hidden post stays private.
	if _, err := tx.Exec("UPDATE post_post SET aud = ?, aud_id = ? WHERE "+in+" AND aud > 0", to.Level, to.Space, channel); err != nil {
		return err
	}
	some, err := tx.One[bool]("SELECT EXISTS (SELECT 1 FROM post_post WHERE "+in+")", channel)
	if err != nil || !some {
		return err
	}
	return s.shifted(tx, channel, shift{})
}

func (s *Service) shifted(tx *db.Tx, channel id.ID, next shift) error {
	return event.Append(tx, event.Event{Kind: shiftKind, Object: ref.Of(ref.Channel, channel), At: s.now()}, next)
}

// Subscribe adds the reader that finishes the work of Shift.
func (s *Service) Subscribe(b *event.Bus) {
	b.On("post.news", []string{shiftKind}, s.follow)
}

// follow takes one step after a shift. It deletes the posts of a deleted channel. For another one, it writes an event for each post, because other features keep a copy of the audience. The row of the channel says which of the two it is, so an old event does no harm.
func (s *Service) follow(ctx context.Context, e event.Event) error {
	from, err := e.Decode[shift]()
	channel, ok := e.Object.ID()
	if err != nil || !ok {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		to, err := tx.One[access.Audience]("SELECT aud, aud_id FROM post_channel WHERE id = ?", channel)
		if err != nil {
			return err
		}
		list, err := tx.All[row]("SELECT "+columns+" FROM post_post p WHERE p.channel > 0 AND p.channel = ? AND p.id > ? ORDER BY p.id LIMIT ?", channel, from.After, shiftStep)
		if err != nil || len(list) == 0 {
			return err
		}
		if err := s.pass(tx, list, to == access.Audience{}); err != nil {
			return err
		}
		return s.shifted(tx, channel, shift{After: list[len(list)-1].ID})
	})
}

// pass does the work of follow for some posts.
func (s *Service) pass(tx *db.Tx, list []row, dead bool) error {
	gone := make([]id.ID, len(list))
	for i, p := range list {
		gone[i] = p.ID
		if !p.Deleted.IsZero() {
			continue
		}
		det := Details{Root: p.Root, ReplyTo: p.ReplyTo, Quote: p.Quote}
		if !dead {
			d, _ := doc.Parse(p.Body, s.profile)
			if err := s.event(tx, "post.edited", 0, p, d, det); err != nil {
				return err
			}
			continue
		}
		if err := s.drop(tx, p.ID); err != nil {
			return err
		}
		if err := s.close(tx, p.ID); err != nil {
			return err
		}
		if err := s.event(tx, "post.deleted", 0, p, nil, det); err != nil {
			return err
		}
	}
	if !dead {
		return nil
	}
	for _, q := range []string{"DELETE FROM post_version WHERE post {{in ids}}", "DELETE FROM post_hidden WHERE post {{in ids}}", "DELETE FROM post_post WHERE id {{in ids}}"} {
		if _, err := tx.Exec(q, db.List(gone)); err != nil {
			return err
		}
	}
	return nil
}
