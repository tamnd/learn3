package account

import (
	"context"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// The kinds in account_block.
const (
	muted   = 1
	blocked = 2
)

// ties is what two people have to do with each other, from the side of the first.
type ties struct {
	Follows   bool
	Asked     bool
	FollowsMe bool
	Muted     bool
	Blocked   bool
	BlocksMe  bool
}

func tie(tx *db.Tx, me, other id.ID) (t ties, err error) {
	if me == 0 || me == other {
		return t, nil
	}
	return tx.One[ties](`SELECT
		(SELECT COUNT(*) FROM account_follow WHERE follower = ? AND person = ? AND accepted = 1) AS follows,
		(SELECT COUNT(*) FROM account_follow WHERE follower = ? AND person = ? AND accepted = 0) AS asked,
		(SELECT COUNT(*) FROM account_follow WHERE follower = ? AND person = ? AND accepted = 1) AS follows_me,
		(SELECT COUNT(*) FROM account_block WHERE author = ? AND person = ? AND kind = 1) AS muted,
		(SELECT COUNT(*) FROM account_block WHERE author = ? AND person = ? AND kind = 2) AS blocked,
		(SELECT COUNT(*) FROM account_block WHERE author = ? AND person = ? AND kind = 2) AS blocks_me`,
		me, other, me, other, other, me, me, other, me, other, other, me)
}

// maxFollows is the limit of people that one person can follow. The access filter of each list has all of them.
const maxFollows = 5000

// Follow follows a person, or asks them when they accept each follower. It returns true when the follow holds now.
func (s *Service) Follow(ctx context.Context, me, other id.ID) (now bool, err error) {
	if me == other {
		return false, errs.New(errs.Invalid, "you cannot follow yourself")
	}
	if err := s.opt.Pace.Person(me, 1); err != nil {
		return false, err
	}
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		u, err := tx.One[user]("SELECT "+userColumns+" FROM account_user WHERE id = ? AND "+visible, other)
		if err != nil {
			return err
		}
		t, err := tie(tx, me, other)
		switch {
		case err != nil:
			return err
		case t.BlocksMe:
			return errs.New(errs.NotFound, "this person does not exist")
		case t.Blocked:
			return errs.New(errs.Conflict, "you blocked this person")
		case t.Follows, t.Asked:
			now = t.Follows
			return nil
		}
		n, err := tx.One[int]("SELECT COUNT(*) FROM account_follow WHERE follower = ?", me)
		if err != nil {
			return err
		}
		if n >= maxFollows {
			return errs.New(errs.TooMany, "you can follow %d people at most", maxFollows)
		}
		now = !u.Approves
		if _, err := tx.Exec("INSERT INTO account_follow (follower, person, accepted, at) VALUES (?, ?, ?, ?)", me, other, now, s.now()); err != nil {
			return err
		}
		kind := "account.followed"
		if !now {
			kind = "account.follow_asked"
		}
		return s.event(tx, kind, me, other)
	})
	return now, err
}

func (s *Service) event(tx *db.Tx, kind string, actor, person id.ID) error {
	return event.Append(tx, event.Event{Kind: kind, Actor: actor, Object: ref.Of(ref.User, person), Author: person, At: s.now()}, nil)
}

// Unfollow ends a follow or takes back the question.
func (s *Service) Unfollow(ctx context.Context, me, other id.ID) error {
	return s.exec(ctx, "DELETE FROM account_follow WHERE follower = ? AND person = ?", me, other)
}

// Accept lets a person follow me who asked for it.
func (s *Service) Accept(ctx context.Context, me, follower id.ID) error {
	return s.db.Write(ctx, func(tx *db.Tx) error {
		n, err := tx.Exec("UPDATE account_follow SET accepted = 1 WHERE follower = ? AND person = ? AND accepted = 0", follower, me)
		if err != nil {
			return err
		}
		if n == 0 {
			return errs.New(errs.NotFound, "this person does not ask to follow you")
		}
		return s.event(tx, "account.follow_accepted", me, follower)
	})
}

// RemoveFollower refuses a question or ends the follow of a person who follows me. The person does not get a message about it.
func (s *Service) RemoveFollower(ctx context.Context, me, follower id.ID) error {
	return s.exec(ctx, "DELETE FROM account_follow WHERE follower = ? AND person = ?", follower, me)
}

// Mute hides the texts of a person for me. The person does not know it.
func (s *Service) Mute(ctx context.Context, me, other id.ID) error {
	return s.block(ctx, me, other, muted)
}

// Block hides two people from each other and ends the follows between them.
func (s *Service) Block(ctx context.Context, me, other id.ID) error {
	return s.block(ctx, me, other, blocked)
}

func (s *Service) block(ctx context.Context, me, other id.ID, kind int) error {
	if me == other {
		return errs.New(errs.Invalid, "you cannot do this with yourself")
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		if _, err := tx.One[id.ID]("SELECT id FROM account_user WHERE id = ?", other); err != nil {
			return err
		}
		// A mute does not make a block weaker.
		_, err := tx.Exec("INSERT INTO account_block (author, person, kind, at) VALUES (?, ?, ?, ?) ON CONFLICT (author, person) DO UPDATE SET kind = excluded.kind, at = excluded.at WHERE account_block.kind < excluded.kind",
			me, other, kind, s.now())
		if err != nil || kind != blocked {
			return err
		}
		if _, err := tx.Exec("DELETE FROM account_follow WHERE (follower = ? AND person = ?) OR (follower = ? AND person = ?)", me, other, other, me); err != nil {
			return err
		}
		return s.event(tx, "account.blocked", me, other)
	})
}

// Unmute ends a mute. It does not end a block.
func (s *Service) Unmute(ctx context.Context, me, other id.ID) error {
	return s.exec(ctx, "DELETE FROM account_block WHERE author = ? AND person = ? AND kind = ?", me, other, muted)
}

// Unblock ends a block. The follows from before do not come back.
func (s *Service) Unblock(ctx context.Context, me, other id.ID) error {
	return s.exec(ctx, "DELETE FROM account_block WHERE author = ? AND person = ? AND kind = ?", me, other, blocked)
}

func (s *Service) exec(ctx context.Context, query string, args ...any) error {
	return s.db.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.Exec(query, args...)
		return err
	})
}

// Hidden returns the people whom the viewer blocked or muted, and the people who blocked the viewer.
func (s *Service) Hidden(ctx context.Context, viewer id.ID) (list []id.ID, err error) {
	if viewer == 0 {
		return nil, nil
	}
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		list, err = tx.All[id.ID]("SELECT person FROM account_block WHERE author = ? UNION SELECT author FROM account_block WHERE person = ? AND kind = 2", viewer, viewer)
		return err
	})
	return list, err
}

// Blocks says whether one of two people blocked the other. A mention or a reply asks this.
func (s *Service) Blocks(ctx context.Context, a, b id.ID) (yes bool, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		yes, err = tx.One[bool]("SELECT EXISTS (SELECT 1 FROM account_block WHERE kind = 2 AND ((author = ? AND person = ?) OR (author = ? AND person = ?)))", a, b, b, a)
		return err
	})
	return yes, err
}

// Following returns the ids of all people whom a person follows.
func (s *Service) Following(ctx context.Context, person id.ID) (list []id.ID, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		list, err = following(tx, person)
		return err
	})
	return list, err
}

func following(tx *db.Tx, person id.ID) ([]id.ID, error) {
	return tx.All[id.ID]("SELECT person FROM account_follow WHERE follower = ? AND accepted = 1", person)
}

// Mutual returns the people whom a person follows and who follow the person.
func (s *Service) Mutual(ctx context.Context, person id.ID) (list []id.ID, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		list, err = tx.All[id.ID]("SELECT a.person FROM account_follow a JOIN account_follow b ON b.follower = a.person AND b.person = a.follower WHERE a.follower = ? AND a.accepted = 1 AND b.accepted = 1", person)
		return err
	})
	return list, err
}

// circles returns the spaces of the followers that a person can read: of the people whom they follow, and their own.
func circles(tx *db.Tx, person id.ID) ([]id.ID, error) {
	list, err := following(tx, person)
	return append(list, person), err
}

// Side chooses a list of People.
type Side string

// The lists that a person has. Only the person can see them.
const (
	Follows   Side = "following"
	Asked     Side = "asked"     // I asked them
	Followers Side = "followers" // they follow me
	Waiting   Side = "waiting"   // they asked me
	Muted     Side = "muted"
	Blocked   Side = "blocked"
)

var sides = map[Side]string{
	Follows:   "account_follow t ON t.person = u.id WHERE t.follower = ? AND t.accepted = 1",
	Asked:     "account_follow t ON t.person = u.id WHERE t.follower = ? AND t.accepted = 0",
	Followers: "account_follow t ON t.follower = u.id WHERE t.person = ? AND t.accepted = 1",
	Waiting:   "account_follow t ON t.follower = u.id WHERE t.person = ? AND t.accepted = 0",
	Muted:     "account_block t ON t.person = u.id WHERE t.author = ? AND t.kind = 1",
	Blocked:   "account_block t ON t.person = u.id WHERE t.author = ? AND t.kind = 2",
}

// List returns one of my lists of people, 50 at a time, in the order of their ids from new to old. Before is zero for the first part.
func (s *Service) List(ctx context.Context, me id.ID, side Side, before id.ID) (list []access.Person, next id.ID, err error) {
	join, ok := sides[side]
	if !ok {
		return nil, 0, errs.New(errs.NotFound, "there is no list with this name")
	}
	if before == 0 {
		before = 1<<63 - 1
	}
	const page = 50
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		all, err := tx.All[user]("SELECT "+userColumns+" FROM account_user u JOIN "+join+" AND u.id < ? AND "+visible+" ORDER BY u.id DESC LIMIT ?", me, before, page+1)
		if err != nil {
			return err
		}
		if len(all) > page {
			all = all[:page]
			next = all[page-1].ID
		}
		for _, u := range all {
			list = append(list, s.person(u))
		}
		return nil
	})
	return list, next, err
}

// Counts returns how many people a person follows, how many follow them, and how many wait. Only the person sees these numbers.
type Counts struct {
	Following int `json:"following"`
	Followers int `json:"followers"`
	Waiting   int `json:"waiting"`
}

// Counts counts the lists of a person.
func (s *Service) Counts(ctx context.Context, me id.ID) (c Counts, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		c, err = tx.One[Counts](`SELECT
			(SELECT COUNT(*) FROM account_follow WHERE follower = ? AND accepted = 1) AS following,
			(SELECT COUNT(*) FROM account_follow WHERE person = ? AND accepted = 1) AS followers,
			(SELECT COUNT(*) FROM account_follow WHERE person = ? AND accepted = 0) AS waiting`, me, me, me)
		return err
	})
	return c, err
}
