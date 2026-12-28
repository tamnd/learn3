package discuss

import (
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
)

// Newcomers has the limits for new accounts. The texts in the channels of groups have no limit, and they do not count, because a group looks after its own members. A person is new for some days and until some answers or questions stayed up for one day. A text does not count while a moderator hides it. The zero value has no limits.
type Newcomers struct {
	Days      int // the age of the account
	Stayed    int // the number of texts that stayed up
	Questions int // how many questions and reports a new person can write in 24 hours
	Answers   int // how many answers and replies in 24 hours
}

// Limits are the numbers when the options have none.
var Limits = Newcomers{Days: 3, Stayed: 3, Questions: 5, Answers: 20}

const day = 24 * time.Hour

// newcomer returns an error for a new person who wrote enough for one day. The id of a person has the time of the sign-up.
func (s *Service) newcomer(tx *db.Tx, v access.Viewer, answer bool) error {
	n := s.opt.Newcomers
	if v.Staff || *n == (Newcomers{}) {
		return nil
	}
	const up = " AND id < ? AND deleted = 0 AND hidden = 0"
	public := [2]string{
		"WHERE author = ? AND channel = 0",
		"WHERE author = ? AND NOT EXISTS (SELECT 1 FROM discuss_thread t WHERE t.id = discuss_comment.thread AND t.channel <> 0)",
	}
	yesterday := id.At(s.now().Add(-day))
	if s.now().Sub(v.User.Time()) >= time.Duration(n.Days)*day {
		stayed, err := tx.One[int]("SELECT COUNT(*) FROM (SELECT id FROM discuss_thread "+public[0]+up+" UNION ALL SELECT id FROM discuss_comment "+public[1]+up+" LIMIT ?) x", v.User, yesterday, v.User, yesterday, n.Stayed)
		if err != nil || stayed >= n.Stayed {
			return err
		}
	}
	from, most := "discuss_thread "+public[0], n.Questions
	if answer {
		from, most = "discuss_comment "+public[1], n.Answers
	}
	wrote, err := tx.One[int]("SELECT COUNT(*) FROM "+from+" AND id >= ?", v.User, yesterday)
	switch {
	case err != nil || wrote < most:
		return err
	case answer:
		return errs.New(errs.TooMany, "you are new here, so you can write %d answers in one day. This limit goes away after some days", most)
	}
	return errs.New(errs.TooMany, "you are new here, so you can write %d questions and reports in one day. This limit goes away after some days", most)
}
