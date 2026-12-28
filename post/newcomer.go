package post

import (
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
)

// Newcomers has the limits for new accounts. A person is new for some days and until some posts stayed up for one day. A post does not count while a moderator hides it. The zero value has no limits.
type Newcomers struct {
	Days    int // the age of the account
	Stayed  int // the number of posts that stayed up
	Posts   int // how many posts a new person can write in 24 hours
	Replies int // how many replies in 24 hours
}

// Limits are the numbers when the options have none.
var Limits = Newcomers{Days: 3, Stayed: 3, Posts: 5, Replies: 20}

const day = 24 * time.Hour

// newcomer returns an error for a new person who wrote enough for one day. The posts in a channel have no limit, because the people who run the group decide who writes there, and they do not count. The id of a person has the time of the sign-up.
func (s *Service) newcomer(tx *db.Tx, v access.Viewer, p row) error {
	n, reply := s.opt.Newcomers, p.Root != 0
	if v.Staff || p.Channel != 0 || *n == (Newcomers{}) {
		return nil
	}
	yesterday := id.At(s.now().Add(-day))
	if s.now().Sub(v.User.Time()) >= time.Duration(n.Days)*day {
		stayed, err := tx.One[int]("SELECT COUNT(*) FROM (SELECT 1 FROM post_post WHERE author = ? AND id < ? AND deleted = 0 AND aud > 0 AND channel = 0 LIMIT ?) t", v.User, yesterday, n.Stayed)
		if err != nil || stayed >= n.Stayed {
			return err
		}
	}
	kind, most := "root = 0", n.Posts
	if reply {
		kind, most = "root > 0", n.Replies
	}
	wrote, err := tx.One[int]("SELECT COUNT(*) FROM post_post WHERE author = ? AND "+kind+" AND channel = 0 AND id >= ?", v.User, yesterday)
	switch {
	case err != nil || wrote < most:
		return err
	case reply:
		return errs.New(errs.TooMany, "you are new here, so you can write %d replies in one day. This limit goes away after some days", most)
	}
	return errs.New(errs.TooMany, "you are new here, so you can write %d posts in one day. This limit goes away after some days", most)
}
