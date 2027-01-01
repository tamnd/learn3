package crosspost

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/outside"
	"github.com/tamnd/learn3/ref"
)

const (
	tries  = 50 // with the waits between them, this is about one day
	slower = 5  // the tries after which the wait does not grow any more. It is then 32 minutes, because a server of Mastodon knows the key of a request for one hour, and later the same request makes a second post
	batch  = 40 // posts in one run of the job
)

// waitsFor is one post in the queue, and what became of it.
type waitsFor struct {
	ID      id.ID
	Person  id.ID
	Network Network
	Thing   string
	Tries   int

	gone    bool // the thing or the account is not there any more
	url     string
	problem Problem
	made    time.Time // of the account
}

// Deliver sends the posts that are due. A job calls it each minute.
func (s *Service) Deliver(ctx context.Context) error {
	var list []waitsFor
	err := s.db.Read(ctx, func(tx *db.Tx) error {
		for r, err := range tx.Rows[struct {
			ID      id.ID
			Person  id.ID
			Network Network
			Thing   string
			Tries   int
		}]("SELECT id, person, network, thing, tries FROM crosspost_post WHERE look <> 0 AND look <= ? ORDER BY look, id LIMIT ?", s.now(), batch) {
			if err != nil {
				return err
			}
			list = append(list, waitsFor{ID: r.ID, Person: r.Person, Network: r.Network, Thing: r.Thing, Tries: r.Tries})
		}
		return nil
	})
	if err != nil {
		return err
	}
	var wait sync.WaitGroup
	failed := make([]error, len(list))
	slots := make(chan struct{}, 4)
	for i := range list {
		slots <- struct{}{}
		wait.Go(func() {
			defer func() { <-slots }()
			if failed[i] = s.deliver(ctx, &list[i]); failed[i] == nil {
				failed[i] = s.store(ctx, list[i])
			}
		})
	}
	wait.Wait()
	return errors.Join(failed...)
}

// deliver sends one post. The error is one of this server. What the other network says is in the post.
func (s *Service) deliver(ctx context.Context, x *waitsFor) error {
	thing, err := ref.Parse(x.Thing)
	if err != nil {
		return err
	}
	t, ok, err := s.opt.Text(ctx, thing)
	if err != nil {
		return err
	}
	var a account
	if ok {
		if err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
			a, ok, err = find(tx, x.Person, x.Network)
			return err
		}); err != nil {
			return err
		}
	}
	if !ok {
		x.gone = true
		return nil
	}
	x.made = a.Made
	key, err := s.seal.open(a.Secret, box(x.Person, x.Network, a.Host))
	if err != nil {
		x.problem = Key // the server has a new key, as after a move without its old one
		return nil      //nolint:nilerr // the person sees the problem and connects the account again
	}
	send := s.toMastodon
	if x.Network == Bluesky {
		send = s.toBluesky
	}
	x.url, err = send(ctx, a, key, x.ID, t)
	x.Tries++
	no, refused := errors.AsType[outside.Refusal](err)
	switch {
	case err == nil:
	case ctx.Err() != nil:
		return ctx.Err()
	case refused && no.Key():
		x.problem = Key
	case refused && no.Final():
		x.problem = Refused
	case x.Tries >= tries:
		x.problem = Down
	}
	return nil
}

// store keeps what became of a post.
func (s *Service) store(ctx context.Context, x waitsFor) error {
	return s.db.Write(ctx, func(tx *db.Tx) error {
		if x.gone {
			_, err := tx.Exec("DELETE FROM crosspost_post WHERE id = ?", x.ID)
			return err
		}
		if x.problem == Key {
			// The person can have a new key since the try, and then the account has no problem.
			if _, err := tx.Exec("UPDATE crosspost_account SET problem = ? WHERE person = ? AND network = ? AND made = ?", Key, x.Person, x.Network, x.made); err != nil {
				return err
			}
		}
		var look time.Time
		if x.url == "" && x.problem == "" {
			look = s.now().Add(time.Minute << min(x.Tries, slower))
		}
		_, err := tx.Exec("UPDATE crosspost_post SET url = ?, problem = ?, tries = ?, look = ? WHERE id = ?", x.url, x.problem, x.Tries, look, x.ID)
		return err
	})
}
