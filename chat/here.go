package chat

import (
	"context"
	"slices"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/live"
)

// WritesKind is the kind of the signal that a person writes a message now.
const WritesKind = "chat.writes"

// Writes is what a signal of WritesKind says.
type Writes struct {
	Topic  id.ID `json:"topic"`
	Person id.ID `json:"person"`
}

var errMany = errs.New(errs.Off, "this group is too large to show who is here")

// ShowsHere reports whether the site can show who is in a chat.
func (s *Service) ShowsHere() bool { return s.opt.Live != nil }

// Here says that the viewer has a channel or a conversation open, and it returns the other people who have it open now. An open page calls it again before live.Stay ends. When the viewer writes a message in a topic, the topic is not zero, and the others hear it.
//
// Nothing of it is stored. A person who chose not to be shown sees the others and stays unseen. The error has the kind errs.Off when the site or the group does not show who is there.
func (s *Service) Here(ctx context.Context, v access.Viewer, space, topic id.ID) ([]access.Person, error) {
	if s.opt.Live == nil {
		return nil, errMany
	}
	p, err := s.place(ctx, v, space)
	if err != nil {
		return nil, err
	}
	if p.Since == 0 {
		return nil, errPlace // a person who only looks
	}
	if !p.Direct() {
		n := MaxHere + 1
		if s.opt.Crowd != nil {
			if n, err = s.opt.Crowd(ctx, v, space); err != nil {
				return nil, err
			}
		}
		if n > MaxHere {
			return nil, errMany
		}
	}
	hub := s.opt.Live()
	shown, err := s.Shown(ctx, v)
	if err != nil {
		return nil, err
	}
	if shown {
		if err := hub.Come(ctx, space, v.User); err != nil {
			return nil, err
		}
		if topic != 0 && p.Rights.Write && s.typing.Person(v.User, 1) == nil {
			if err := s.tellWrites(ctx, hub, v, p, topic); err != nil {
				return nil, err
			}
		}
	}
	list := hub.Here(space)
	hidden, err := s.opt.People.Hidden(ctx, v.User)
	if err != nil {
		return nil, err
	}
	list = slices.DeleteFunc(list, func(x id.ID) bool {
		left := p.Direct() && !slices.ContainsFunc(p.People, func(o access.Person) bool { return o.ID == x })
		return x == v.User || left || slices.Contains(hidden, x)
	})
	if len(list) == 0 {
		return nil, nil
	}
	people, err := s.opt.People.People(ctx, list)
	if err != nil {
		return nil, err
	}
	var out []access.Person
	for _, x := range list {
		if person, ok := people[x]; ok {
			out = append(out, person)
		}
	}
	return out, nil
}

// tellWrites tells the others that the viewer writes. The signal has no name: a page knows the name from Here, which leaves out the people whom its reader does not want to see.
func (s *Service) tellWrites(ctx context.Context, hub *live.Hub, v access.Viewer, p Place, topic id.ID) error {
	t, err := s.Topic(ctx, v, topic)
	if errs.KindOf(err) == errs.NotFound || err == nil && t.Channel != p.ID {
		return nil // somebody moved it a moment ago
	}
	if err != nil {
		return err
	}
	data := Writes{t.ID, v.User}
	if !p.Direct() {
		return hub.Say(ctx, live.Signal{Space: p.Audience.Space, Kind: WritesKind, Data: data})
	}
	for _, x := range p.People {
		if x.ID == v.User {
			continue
		}
		if err := hub.Say(ctx, live.Signal{Person: x.ID, Kind: WritesKind, Data: data}); err != nil {
			return err
		}
	}
	return nil
}

// Shown reports whether the others see when the viewer is in a chat and when the viewer writes. It is so until the viewer changes it.
func (s *Service) Shown(ctx context.Context, v access.Viewer) (yes bool, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		yes, err = tx.One[bool]("SELECT NOT EXISTS (SELECT 1 FROM chat_away WHERE person = ?)", v.User)
		return err
	})
	return yes, err
}

// Show changes what Shown returns.
func (s *Service) Show(ctx context.Context, v access.Viewer, yes bool) error {
	if !v.SignedIn() {
		return errSignIn
	}
	query := "INSERT INTO chat_away (person) VALUES (?) ON CONFLICT DO NOTHING"
	if yes {
		query = "DELETE FROM chat_away WHERE person = ?"
	}
	err := s.db.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.Exec(query, v.User)
		return err
	})
	if err != nil || yes || s.opt.Live == nil {
		return err
	}
	return s.opt.Live().Leave(ctx, v.User)
}
