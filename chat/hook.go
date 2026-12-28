package chat

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// hook is the kind of the thing that the secret of a webhook opens.
const hook ref.Kind = "webhook"

// Hook is a webhook: a secret address where a program writes messages to one channel, without an account. It belongs to the channel and stays when the person who made it leaves.
type Hook struct {
	ID   id.ID         `json:"id"` // also the author of its messages
	Name string        `json:"name"`
	By   access.Person `json:"by,omitzero"` // the person who made it. It is empty when the account was deleted
	Made time.Time     `json:"made"`
	Used time.Time     `json:"used,omitzero"` // the time of its newest message
}

// Post is a message from a program.
type Post struct {
	Text  string `json:"text"`
	Topic string `json:"topic,omitzero"` // the name. Without it, the message goes to the topic of the day
	Nonce string `json:"nonce,omitzero"` // as in a Draft
}

// Posted says where the message of a program is.
type Posted struct {
	Message id.ID `json:"message"`
	Topic   id.ID `json:"topic"`
}

type hookRow struct {
	ID    id.ID
	Space id.ID
	Name  string
	Maker id.ID
	Used  time.Time
	Ended time.Time
}

const hookColumns = "id, space, name, maker, used, ended"

var (
	errHooks  = errs.New(errs.Denied, "you cannot manage the webhooks of this channel")
	errMaker  = errs.New(errs.Denied, "the person who made this webhook cannot write now")
	errNoHook = errs.New(errs.NotFound, "this webhook does not exist")
)

// hooks returns a channel for a viewer who can manage its webhooks.
func (s *Service) hooks(ctx context.Context, v access.Viewer, channel id.ID) (Place, error) {
	if !v.SignedIn() {
		return Place{}, errSignIn
	}
	p, err := s.place(ctx, v, channel)
	if err == nil && (p.Direct() || !p.Rights.Hooks) {
		err = errHooks
	}
	return p, err
}

// Hooks returns the webhooks of a channel, the oldest first.
func (s *Service) Hooks(ctx context.Context, v access.Viewer, channel id.ID) ([]Hook, error) {
	if _, err := s.hooks(ctx, v, channel); err != nil {
		return nil, err
	}
	var rows []hookRow
	if err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		rows, err = tx.All[hookRow]("SELECT "+hookColumns+" FROM chat_hook WHERE space = ? AND ended = 0 ORDER BY id", channel)
		return err
	}); err != nil {
		return nil, err
	}
	var makers []id.ID
	for _, r := range rows {
		makers = append(makers, r.Maker)
	}
	slices.Sort(makers)
	people, err := s.opt.People.People(ctx, slices.Compact(makers))
	if err != nil {
		return nil, err
	}
	out := make([]Hook, len(rows))
	for i, r := range rows {
		out[i] = Hook{ID: r.ID, Name: r.Name, By: people[r.Maker], Made: r.ID.Time(), Used: r.Used}
	}
	return out, nil
}

// NewHook makes a webhook and returns it with its secret, which cannot be shown again.
func (s *Service) NewHook(ctx context.Context, v access.Viewer, channel id.ID, name string) (h Hook, secret string, err error) {
	p, err := s.hooks(ctx, v, channel)
	if err != nil {
		return h, "", err
	}
	if err := s.writes(ctx, v); err != nil {
		return h, "", err
	}
	name = strings.Join(strings.Fields(strings.ToValidUTF8(name, "")), " ")
	switch {
	case name == "":
		return h, "", errs.Field("name", "the webhook needs a name")
	case utf8.RuneCountInString(name) > MaxHook:
		return h, "", errs.Field("name", "the name of a webhook has at most %d characters", MaxHook)
	case strings.ContainsFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }):
		return h, "", errs.Field("name", "the name of a webhook has only letters, numbers and signs")
	}
	people, err := s.opt.People.People(ctx, []id.ID{v.User})
	if err != nil {
		return h, "", err
	}
	if err := s.opt.Pace.Person(v.User, 1); err != nil {
		return h, "", err
	}
	row := hookRow{ID: s.opt.IDs.Next(), Space: channel, Name: name, Maker: v.User}
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		if err := hold(tx, p); err != nil {
			return err
		}
		n, err := tx.One[int]("SELECT COUNT(*) FROM chat_hook WHERE space = ? AND ended = 0", channel)
		if err != nil {
			return err
		}
		if n >= MaxHooks {
			return errs.New(errs.Conflict, "a channel has at most %d webhooks", MaxHooks)
		}
		if _, err := tx.Exec("INSERT INTO chat_hook ("+hookColumns+") VALUES (?, ?, ?, ?, 0, 0)", row.ID, row.Space, row.Name, row.Maker); err != nil {
			return err
		}
		// The link has no author, because it stays when the account of the person is deleted.
		_, secret, err = access.NewLink(tx, 0, ref.Of(hook, row.ID), time.Time{})
		return err
	})
	if err != nil {
		return h, "", err
	}
	return Hook{ID: row.ID, Name: name, By: people[v.User], Made: row.ID.Time()}, secret, nil
}

// DeleteHook stops a webhook at once. Its messages stay.
func (s *Service) DeleteHook(ctx context.Context, v access.Viewer, x id.ID) error {
	if !v.SignedIn() {
		return errSignIn
	}
	var row hookRow
	if err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		row, err = tx.One[hookRow]("SELECT "+hookColumns+" FROM chat_hook WHERE id = ? AND ended = 0", x)
		return err
	}); err != nil {
		return missing(err)
	}
	if _, err := s.hooks(ctx, v, row.Space); err != nil {
		if errs.KindOf(err) == errs.NotFound {
			err = errNoHook // nobody hears of a channel that they cannot see
		}
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		if _, err := tx.Exec("UPDATE chat_hook SET ended = ? WHERE id = ? AND ended = 0", s.now(), x); err != nil {
			return err
		}
		return access.DeleteLinksOf(tx, ref.Of(hook, x))
	})
}

func missing(err error) error {
	if errs.KindOf(err) == errs.NotFound {
		return errNoHook
	}
	return err
}

// ByHook writes the message of a program that has the secret of a webhook. A name in the text calls nobody. While the person who made the webhook cannot write, the webhook cannot too.
func (s *Service) ByHook(ctx context.Context, secret string, d Post) (Posted, error) {
	var row hookRow
	var p Place
	if err := s.db.Read(ctx, func(tx *db.Tx) error {
		x, err := access.OpenLink(tx, secret)
		if err != nil {
			return err
		}
		n, ok := x.ID()
		if !ok || x.Kind != hook {
			return errNoHook
		}
		if row, err = tx.One[hookRow]("SELECT "+hookColumns+" FROM chat_hook WHERE id = ? AND ended = 0", n); err != nil {
			return err
		}
		p.Audience, err = tx.One[access.Audience]("SELECT aud, aud_id FROM chat_space WHERE id = ?", row.Space)
		return err
	}); err != nil {
		return Posted{}, missing(err)
	}
	if p.Audience == (access.Audience{}) {
		return Posted{}, errNoHook // the channel was deleted a moment ago
	}
	if s.opt.MayWrite != nil && row.Maker != 0 {
		err := s.opt.MayWrite(ctx, access.Viewer{User: row.Maker})
		if errs.KindOf(err) == errs.Denied {
			err = errMaker // the reason is only for the person
		}
		if err != nil {
			return Posted{}, err
		}
	}
	p.ID, p.Rights = row.Space, Rights{Read: true, History: true, Write: true, Start: true}
	m, err := s.send(ctx, access.Viewer{}, p, row.ID, Draft{Name: d.Topic, Text: d.Text, Nonce: d.Nonce}, func(tx *db.Tx) error {
		n, err := tx.Exec("UPDATE chat_hook SET used = ? WHERE id = ? AND ended = 0", s.now(), row.ID)
		if err == nil && n == 0 {
			err = errNoHook
		}
		return err
	})
	if e, ok := errors.AsType[*errs.Error](err); ok && e.Field == "name" {
		named := *e
		named.Field = "topic"
		err = &named
	}
	if err != nil {
		return Posted{}, err
	}
	return Posted{m.ID, m.Topic}, nil
}

// authors returns the people and the webhooks that wrote some messages.
func (s *Service) authors(ctx context.Context, ids []id.ID) (map[id.ID]access.Person, error) {
	people, err := s.opt.People.People(ctx, ids)
	if err != nil {
		return nil, err
	}
	var others []id.ID
	for _, x := range ids {
		if _, ok := people[x]; !ok && x != 0 {
			others = append(others, x)
		}
	}
	if len(others) == 0 {
		return people, nil
	}
	return people, s.db.Read(ctx, func(tx *db.Tx) error {
		for r, err := range tx.Rows[hookRow]("SELECT "+hookColumns+" FROM chat_hook WHERE id {{in ids}}", db.List(others)) {
			if err != nil {
				return err
			}
			people[r.ID] = access.Person{ID: r.ID, Name: r.Name, Bot: true}
		}
		return nil
	})
}

// called returns the user name of an author. A webhook has only its name.
func called(p access.Person) string {
	if p.Handle == "" {
		return p.Name
	}
	return "@" + p.Handle
}

// unhook deletes the webhooks of a channel that was deleted.
func unhook(tx *db.Tx, space id.ID) error {
	list, err := tx.All[id.ID]("DELETE FROM chat_hook WHERE space = ? RETURNING id", space)
	if err != nil {
		return err
	}
	for _, x := range list {
		if err := access.DeleteLinksOf(tx, ref.Of(hook, x)); err != nil {
			return err
		}
	}
	return nil
}

// exportHooks writes the webhooks that a person made, without their secrets.
func (s *Service) exportHooks(ctx context.Context, person id.ID, f *archive.Folder) error {
	type made struct {
		Channel id.ID     `json:"channel" db:"space"`
		Name    string    `json:"name"`
		ID      id.ID     `json:"id"`
		At      time.Time `json:"at" db:"-"`
	}
	var list []made
	if err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		list, err = tx.All[made]("SELECT id, space, name FROM chat_hook WHERE maker = ? ORDER BY id", person)
		return err
	}); err != nil || len(list) == 0 {
		return err
	}
	for i := range list {
		list[i].At = list[i].ID.Time()
	}
	return f.JSON("webhooks.json", list)
}
