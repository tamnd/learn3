package post

import (
	"context"
	"strings"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// hidden says that a moderator hid a post. No other post is private.
func (p row) hidden() bool { return p.Level == access.Private }

type hidden struct {
	Post id.ID
	access.Audience
}

// was returns the audiences of posts, for a hidden one the audience that it had before.
func (s *Service) was(ctx context.Context, rows []row) (map[id.ID]access.Audience, error) {
	out := make(map[id.ID]access.Audience, len(rows))
	var ask []id.ID
	for _, p := range rows {
		out[p.ID] = p.Audience
		if p.hidden() {
			ask = append(ask, p.ID)
		}
	}
	if len(ask) == 0 {
		return out, nil
	}
	return out, s.db.Read(ctx, func(tx *db.Tx) error {
		for h, err := range tx.Rows[hidden]("SELECT post, aud, aud_id FROM post_hidden WHERE post {{in ids}}", db.List(ask)) {
			if err != nil {
				return err
			}
			out[h.Post] = h.Audience
		}
		return nil
	})
}

func (s *Service) mayWrite(ctx context.Context, v access.Viewer) error {
	if s.opt.MayWrite == nil {
		return nil
	}
	return s.opt.MayWrite(ctx, v)
}

// find reads the post of a reference. There is no filter for a viewer.
func (s *Service) find(tx *db.Tx, object ref.Ref) (row, error) {
	x, ok := object.ID()
	if !ok || object.Kind != ref.Post {
		return row{}, errGone
	}
	list, err := tx.All[row]("SELECT "+columns+" FROM post_post p WHERE p.id = ? AND p.deleted = 0", x)
	if err == nil && len(list) == 0 {
		err = errGone
	}
	if err != nil {
		return row{}, err
	}
	return list[0], nil
}

// Copy returns the card and the text of a post for a report to the moderators, with the choices of its poll. There is no filter for a viewer.
func (s *Service) Copy(ctx context.Context, object ref.Ref) (card ref.Card, text string, err error) {
	var p row
	var choices []string
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		if p, err = s.find(tx, object); err != nil {
			return err
		}
		choices, err = tx.All[string]("SELECT body FROM post_choice WHERE post = ? ORDER BY n", p.ID)
		return err
	})
	if err != nil {
		return card, "", err
	}
	text = p.Body
	for _, c := range choices {
		text += "\n\n- " + c
	}
	return ref.Card{Ref: ref.Of(ref.Post, p.ID), Title: s.title(p.Body, access.Person{}), URL: "/posts/" + p.ID.String(), Author: p.Author, Helps: p.Root != 0}, strings.TrimSpace(text), nil
}

// Inspect returns a post as its author sees it. It is for a moderator with a report, and the caller must check that.
func (s *Service) Inspect(ctx context.Context, lang string, post id.ID) (Post, error) {
	p, err := s.row(ctx, post)
	if err != nil {
		return Post{}, err
	}
	// The author can be out of the group now, so nobody asks the channel.
	in := p.Channel
	p.Channel = 0
	out, err := s.show(ctx, access.Viewer{User: p.Author, Spaces: []id.ID{p.Author}, Lang: lang}, p)
	if in != 0 {
		out.Channel, out.Audience = in, Group
	}
	return out, err
}

// Hide hides a post from everybody but its author, or shows it to its old audience again. The replies of other people stay.
func (s *Service) Hide(tx *db.Tx, object ref.Ref, hide bool) error {
	p, err := s.find(tx, object)
	if err != nil || p.hidden() == hide {
		return err
	}
	if hide {
		if _, err := tx.Exec("INSERT INTO post_hidden (post, aud, aud_id) VALUES (?, ?, ?)", p.ID, p.Level, p.Space); err != nil {
			return err
		}
		p.Audience = access.Audience{}
	} else {
		h, err := tx.One[hidden]("SELECT post, aud, aud_id FROM post_hidden WHERE post = ?", p.ID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec("DELETE FROM post_hidden WHERE post = ?", p.ID); err != nil {
			return err
		}
		p.Audience = h.Audience
	}
	if _, err := tx.Exec("UPDATE post_post SET aud = ?, aud_id = ? WHERE id = ?", p.Level, p.Space, p.ID); err != nil {
		return err
	}
	// Other features keep a copy of the audience, as the table of tags. The event brings the new one to them.
	d, _ := doc.Parse(p.Body, s.profile)
	return s.event(tx, "post.edited", 0, p, d, Details{Root: p.Root, ReplyTo: p.ReplyTo, Quote: p.Quote})
}

// Remove deletes a post for a moderator.
func (s *Service) Remove(tx *db.Tx, object ref.Ref) error {
	p, err := s.find(tx, object)
	if err != nil {
		return err
	}
	return s.remove(tx, 0, p)
}
