package want

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

const (
	offers    = "want_offer"
	maxOffers = 100                // that a person sees at once, the last ones
	maxSent   = 20                 // from one person to another in the time below
	sentIn    = 7 * 24 * time.Hour // a week
)

var errOff = errs.New(errs.NotFound, "nobody can send things here")

// Offer is a thing that one or more people sent to the viewer for their list.
type Offer struct {
	Object ref.Ref         `json:"object"`
	From   []access.Person `json:"from"` // the last one first
	At     time.Time       `json:"at"`   // the last time that somebody sent it
}

type offer struct {
	Object ref.Ref
	Sender id.ID
	At     time.Time
}

// Sends reports whether people can send things to each other here.
func (s *Service) Sends() bool { return s.opt.Friends != nil }

// Send offers a thing to another person for their list. Only Friends can do it. A person gets the same thing from the same person one time, and the sender does not hear about the answer.
func (s *Service) Send(ctx context.Context, v access.Viewer, thing ref.Ref, to id.ID) error {
	if err := s.may(v); err != nil {
		return err
	}
	if !s.Sends() {
		return errOff
	}
	if to == v.User {
		return errs.Field("to", "put it on your own list")
	}
	thing, err := s.thing(ctx, thing)
	if err != nil {
		return err
	}
	if yes, err := s.opt.Friends(ctx, v.User, to); err != nil {
		return err
	} else if !yes {
		return errs.Field("to", "you can send this only to a person who follows you and whom you follow, or to a member of one of your groups")
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		sent, err := tx.One[int]("SELECT COUNT(*) FROM want_offer WHERE person = ? AND sender = ? AND at > ?", to, v.User, s.opt.Now().Add(-sentIn))
		if err != nil {
			return err
		}
		if sent >= maxSent {
			return errs.New(errs.Conflict, "you sent this person %d things in a week. Give them some time", maxSent)
		}
		n, err := tx.Exec("INSERT INTO want_offer (person, sender, object, at, open) VALUES (?, ?, ?, ?, 1) ON CONFLICT (person, sender, object) DO NOTHING", to, v.User, thing, s.opt.Now())
		if err != nil || n == 0 {
			return err
		}
		return event.Append(tx, event.Event{Kind: "want.offered", Actor: v.User, Object: thing, Author: to, At: s.opt.Now()}, nil)
	})
}

// SendTo is Send to the person with a handle.
func (s *Service) SendTo(ctx context.Context, v access.Viewer, thing ref.Ref, handle string) error {
	if !v.SignedIn() {
		return errSignIn
	}
	if !s.Sends() {
		return errOff
	}
	handle = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(handle), "@"))
	found, err := s.opt.People.Handles(ctx, []string{handle})
	if err != nil {
		return err
	}
	to, ok := found[handle]
	if !ok {
		return errs.Field("to", "there is no person with this user name")
	}
	return s.Send(ctx, v, thing, to)
}

// Sent returns the people who got a thing from the viewer, also the ones who answered.
func (s *Service) Sent(ctx context.Context, v access.Viewer, thing ref.Ref) (to []id.ID, err error) {
	if !v.SignedIn() {
		return nil, errSignIn
	}
	if err := s.current(ctx, []*ref.Ref{&thing}); err != nil {
		return nil, err
	}
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		to, err = tx.All[id.ID]("SELECT person FROM want_offer WHERE sender = ? AND object = ?", v.User, thing)
		return err
	})
	return to, err
}

// Offers returns what other people sent to the viewer and the viewer did not answer, the last one first. It leaves out the people whom the viewer does not want to hear, the things that are on the list already, and the things that are gone.
func (s *Service) Offers(ctx context.Context, v access.Viewer) (out []Offer, err error) {
	if !v.SignedIn() {
		return nil, errSignIn
	}
	if !s.Sends() {
		return nil, nil
	}
	hidden, err := s.opt.People.Hidden(ctx, v.User)
	if err != nil {
		return nil, err
	}
	var rows []offer
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		rows, err = tx.All[offer]("SELECT object, sender, at FROM want_offer WHERE person = ? AND open = 1 AND NOT sender {{in ids}} ORDER BY at DESC, sender LIMIT ?", v.User, db.List(hidden), maxOffers)
		return err
	})
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	things, senders := make([]*ref.Ref, len(rows)), make([]id.ID, len(rows))
	for i := range rows {
		things[i], senders[i] = &rows[i].Object, rows[i].Sender
	}
	if err := s.current(ctx, things); err != nil {
		return nil, err
	}
	list, err := s.List(ctx, v)
	if err != nil {
		return nil, err
	}
	people, err := s.opt.People.People(ctx, senders)
	if err != nil {
		return nil, err
	}
	all := make([]ref.Ref, len(rows))
	for i, r := range rows {
		all[i] = r.Object
	}
	cards, err := s.opt.Cards(ctx, all)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		who, ok := people[r.Sender]
		if !ok || cards[r.Object].URL == "" || slices.ContainsFunc(list, func(i Item) bool { return i.Object == r.Object }) {
			continue
		}
		if i := slices.IndexFunc(out, func(o Offer) bool { return o.Object == r.Object }); i >= 0 {
			out[i].From = append(out[i].From, who)
			continue
		}
		out = append(out, Offer{Object: r.Object, From: []access.Person{who}, At: r.At})
	}
	return out, nil
}

// Refuse answers an offer with no. To take it, the person puts the thing on their list.
func (s *Service) Refuse(ctx context.Context, v access.Viewer, thing ref.Ref) error {
	if err := s.may(v); err != nil {
		return err
	}
	rows, err := s.names(ctx, v.User, offers, thing)
	if err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error { return answer(tx, v.User, rows) })
}

// gift is a thing that one person sent to another, as it stands in the archive of one of them.
type gift struct {
	Object ref.Ref   `json:"object"`
	Who    string    `json:"who" db:"-"` // the handle of the other person, or empty when they are gone
	Person id.ID     `json:"-"`
	At     time.Time `json:"at"`
}

// gifts returns all things that a person got, and the ones that they sent.
func (s *Service) gifts(ctx context.Context, person id.ID) (got, sent []gift, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		if got, err = tx.All[gift]("SELECT object, sender AS person, at FROM want_offer WHERE person = ? ORDER BY at, sender, object", person); err != nil {
			return err
		}
		sent, err = tx.All[gift]("SELECT object, person, at FROM want_offer WHERE sender = ? ORDER BY at, person, object", person)
		return err
	})
	if err != nil || len(got)+len(sent) == 0 || s.opt.People == nil {
		return got, sent, err
	}
	var ids []id.ID
	for _, x := range slices.Concat(got, sent) {
		ids = append(ids, x.Person)
	}
	people, err := s.opt.People.People(ctx, ids)
	for _, list := range [][]gift{got, sent} {
		for i := range list {
			list[i].Who = people[list[i].Person].Handle
		}
	}
	return got, sent, err
}

// answer closes the offers of some things.
func answer(tx *db.Tx, person id.ID, things []ref.Ref) error {
	_, err := tx.Exec("UPDATE want_offer SET open = 0 WHERE person = ? AND open = 1 AND object {{in texts}}", person, texts(things))
	return err
}

func texts(things []ref.Ref) any {
	list := make([]string, len(things))
	for i, x := range things {
		list[i] = x.String()
	}
	return db.List(list)
}
