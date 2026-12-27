package post

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
)

// The limits of a poll.
const (
	MinChoices = 2
	MaxChoices = 5
	MaxChoice  = 100 // characters in one choice
	MaxDays    = 7
)

// Ask is a new poll. Its question is the text of the post.
type Ask struct {
	Choices []string `json:"choices"` // each one is one line, which can have formulas
	Days    int      `json:"days"`    // how long the poll is open, from 1 to 7
}

// Poll is a poll as one viewer sees it. Nobody can see who voted for what.
type Poll struct {
	Choices []Choice  `json:"choices"`
	Voters  int       `json:"voters"`
	Ends    time.Time `json:"ends"`
	Ended   bool      `json:"ended,omitzero"`
	Voted   int       `json:"voted,omitzero"`   // the number of the choice of the viewer
	Results bool      `json:"results,omitzero"` // the viewer sees the votes: after an own vote, at the end, or as the author
}

// Choice is one answer of a poll.
type Choice struct {
	N     int    `json:"n"` // from 1
	Text  string `json:"text"`
	HTML  string `json:"html"`
	Votes int    `json:"votes,omitzero"` // zero when the viewer does not see the results
}

type choice struct {
	Post        id.ID
	N           int
	Body        string
	HTML        string
	HTMLVersion int `db:"html_v"`
	Votes       int
}

// line makes the HTML of a choice.
func (s *Service) line(text string) string {
	d, _ := doc.Parse(text, doc.Line)
	html, _ := s.html.Render(d)
	return html
}

// ask checks a new poll and returns its choices.
func (s *Service) ask(n Draft, text string) ([]choice, error) {
	if n.Poll == nil {
		return nil, nil
	}
	if n.Quote != 0 || !n.About.IsZero() {
		return nil, errs.Field("poll", "a post with a poll has no quote and no card")
	}
	if text == "" {
		return nil, errs.Field("text", "write the question of the poll")
	}
	if n.Poll.Days < 1 || n.Poll.Days > MaxDays {
		return nil, errs.Field("days", "a poll is open for 1 to %d days", MaxDays)
	}
	if k := len(n.Poll.Choices); k < MinChoices || k > MaxChoices {
		return nil, errs.Field("choice", "a poll has %d to %d choices, and this one has %d", MinChoices, MaxChoices, k)
	}
	var list []choice
	for i, c := range n.Poll.Choices {
		c = strings.Join(strings.Fields(strings.ToValidUTF8(c, "")), " ")
		switch k := utf8.RuneCountInString(c); {
		case k == 0:
			return nil, errs.Field("choice", "a choice is empty")
		case k > MaxChoice:
			return nil, errs.Field("choice", "a choice has at most %d characters, and this one has %d", MaxChoice, k)
		case slices.ContainsFunc(list, func(o choice) bool { return strings.EqualFold(o.Body, c) }):
			return nil, errs.Field("choice", "two choices of the poll are the same")
		}
		list = append(list, choice{N: i + 1, Body: c, HTML: s.line(c)})
	}
	return list, nil
}

func (s *Service) open(tx *db.Tx, post id.ID, choices []choice, days int) error {
	if _, err := tx.Exec("INSERT INTO post_poll (post, ends, voters) VALUES (?, ?, 0)", post, s.now().AddDate(0, 0, days)); err != nil {
		return err
	}
	for _, c := range choices {
		if _, err := tx.Exec("INSERT INTO post_choice (post, n, body, html, html_v, votes) VALUES (?, ?, ?, ?, ?, 0)", post, c.N, c.Body, c.HTML, doc.Version); err != nil {
			return err
		}
	}
	return nil
}

// close deletes the poll of a post with its votes.
func (s *Service) close(tx *db.Tx, post id.ID) error {
	n, err := tx.Exec("DELETE FROM post_poll WHERE post = ?", post)
	if err != nil || n == 0 {
		return err
	}
	for _, q := range []string{"DELETE FROM post_choice WHERE post = ?", "DELETE FROM post_vote WHERE post = ?"} {
		if _, err := tx.Exec(q, post); err != nil {
			return err
		}
	}
	return nil
}

// polls returns the polls of posts for a viewer.
func (s *Service) polls(ctx context.Context, v access.Viewer, rows []row) (map[id.ID]*Poll, error) {
	author := make(map[id.ID]id.ID, len(rows))
	posts := make([]id.ID, len(rows))
	for i, p := range rows {
		posts[i], author[p.ID] = p.ID, p.Author
	}
	type poll struct {
		Post   id.ID
		Ends   time.Time
		Voters int
	}
	type vote struct {
		Post id.ID
		N    int
	}
	out := map[id.ID]*Poll{}
	err := s.db.Read(ctx, func(tx *db.Tx) error {
		list, err := tx.All[poll]("SELECT post, ends, voters FROM post_poll WHERE post {{in ids}}", db.List(posts))
		if err != nil || len(list) == 0 {
			return err
		}
		with := make([]id.ID, len(list))
		for i, p := range list {
			ended := !s.now().Before(p.Ends)
			with[i] = p.Post
			out[p.Post] = &Poll{Voters: p.Voters, Ends: p.Ends, Ended: ended, Results: ended || v.SignedIn() && author[p.Post] == v.User}
		}
		if v.SignedIn() {
			votes, err := tx.All[vote]("SELECT post, n FROM post_vote WHERE person = ? AND post {{in ids}}", v.User, db.List(with))
			if err != nil {
				return err
			}
			for _, o := range votes {
				out[o.Post].Voted, out[o.Post].Results = o.N, true
			}
		}
		choices, err := tx.All[choice]("SELECT post, n, body, html, html_v, votes FROM post_choice WHERE post {{in ids}} ORDER BY post, n", db.List(with))
		if err != nil {
			return err
		}
		for _, c := range choices {
			p := out[c.Post]
			o := Choice{N: c.N, Text: c.Body, HTML: c.HTML}
			if c.HTMLVersion != doc.Version {
				o.HTML = s.line(c.Body)
			}
			if p.Results {
				o.Votes = c.Votes
			}
			p.Choices = append(p.Choices, o)
		}
		return nil
	})
	return out, err
}

// Vote gives the vote of the viewer to a choice of a poll. It is final. There is no event, because the vote is secret.
func (s *Service) Vote(ctx context.Context, v access.Viewer, post id.ID, n int) (Post, error) {
	if !v.SignedIn() {
		return Post{}, errs.New(errs.SignIn, "sign in to vote")
	}
	p, err := s.one(ctx, v, post)
	if err != nil {
		return Post{}, err
	}
	polls, err := s.polls(ctx, v, []row{p})
	if err != nil {
		return Post{}, err
	}
	poll := polls[p.ID]
	switch {
	case poll == nil:
		return Post{}, errs.New(errs.NotFound, "this post has no poll")
	case p.Author == v.User:
		return Post{}, errs.New(errs.Denied, "you cannot vote in your own poll")
	case n < 1 || n > len(poll.Choices):
		return Post{}, errs.Field("choice", "this choice does not exist")
	}
	if err := s.opt.Pace.Person(v.User, 1); err != nil {
		return Post{}, err
	}
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		// The end and the vote before can come at the same time as this one, so the SQL decides.
		k, err := tx.Exec("UPDATE post_poll SET voters = voters + 1 WHERE post = ? AND ends > ?", p.ID, s.now())
		if err != nil {
			return err
		}
		if k == 0 {
			return errs.New(errs.Conflict, "this poll has ended")
		}
		if k, err = tx.Exec("INSERT INTO post_vote (post, person, n) VALUES (?, ?, ?) ON CONFLICT DO NOTHING", p.ID, v.User, n); err != nil {
			return err
		}
		if k == 0 {
			return errs.New(errs.Conflict, "you voted already, and a vote is final")
		}
		_, err = tx.Exec("UPDATE post_choice SET votes = votes + 1 WHERE post = ? AND n = ?", p.ID, n)
		return err
	})
	if err != nil {
		return Post{}, err
	}
	return s.show(ctx, v, p)
}
