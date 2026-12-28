package notify

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// Topics returns the topics of this site, in the order of the settings.
func (s *Service) Topics() []Topic {
	return slices.DeleteFunc(Topics(), func(t Topic) bool {
		return t == Questions && s.opt.Offer == nil || slices.Contains(s.opt.Without, t)
	})
}

// offerDue returns the last moment at which a person got a question, or could get one. It is one hour before the quiet hours end, so the question is in the digest of that morning, and a push message comes together with all others.
func (x Settings) offerDue(now time.Time) time.Time {
	y, m, d := now.In(x.where()).Date()
	// For quiet hours that end at midnight, it is the last hour of the day before. So the first one to look at is the one of tomorrow.
	for d++; ; d-- {
		if t := time.Date(y, m, d, x.QuietTo-1, 0, 0, 0, x.where()); !t.After(now) {
			return t
		}
	}
}

// offerAll gives a question to each person who asked for one a day and did not get it today.
func (s *Service) offerAll(ctx context.Context) error {
	var people []id.ID
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		people, err = tx.All[id.ID]("SELECT person FROM notify_channel WHERE topic = ? AND (page = 1 OR mail <> 'off' OR push = 1) ORDER BY person", string(Questions))
		return err
	})
	if err != nil {
		return err
	}
	var problems []error
	for _, p := range people {
		if err := s.offer(ctx, p); err != nil {
			if ctx.Err() != nil {
				return err
			}
			// The problem of one person must not stop the questions for all others.
			if problems = append(problems, err); len(problems) == mostErrors {
				break
			}
		}
	}
	return errors.Join(problems...)
}

func (s *Service) offer(ctx context.Context, person id.ID) error {
	now := s.now()
	var r personRow
	var had []ref.Ref
	due := false
	err := s.db.Read(ctx, func(tx *db.Tx) error {
		x, row, err := settings(tx, person)
		if err != nil {
			return err
		}
		r = row
		got, err := tx.One[bool]("SELECT EXISTS (SELECT 1 FROM notify_item WHERE person = ? AND what = ? AND at >= ?)", person, string(Offered), x.offerDue(now))
		if due = !got; err != nil || got {
			return err
		}
		had, err = tx.All[ref.Ref]("SELECT object FROM notify_item WHERE person = ? AND what = ?", person, string(Offered))
		return err
	})
	if err != nil || !due {
		return err
	}
	v, err := s.opt.Viewer(ctx, person)
	if err != nil {
		if errs.KindOf(err) == errs.NotFound {
			return nil
		}
		return err
	}
	if v.Lang == "" {
		v.Lang = r.Lang
	}
	n, err := s.opt.Offer(access.With(ctx, v), v, had)
	if err != nil || n.Object.IsZero() {
		return err
	}
	n.Person, n.What, n.Once = person, Offered, "offer:"+n.Object.String()
	return s.tell(ctx, n, now)
}
