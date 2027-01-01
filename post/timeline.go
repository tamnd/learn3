package post

import (
	"context"
	"math"
	"slices"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
)

const pageSize = 50

// top returns the id before which a page starts. Zero is the newest page.
func top(before id.ID) id.ID {
	if before <= 0 {
		return math.MaxInt64
	}
	return before
}

// Following returns the posts of the people whom the viewer follows, their own, and the news of their groups. Replies are only in their talks. Before is zero for the newest page.
func (s *Service) Following(ctx context.Context, v access.Viewer, before id.ID) (Page, error) {
	if !v.SignedIn() {
		return Page{}, errs.New(errs.SignIn, "sign in to follow people")
	}
	people := []id.ID{v.User}
	if s.opt.Follows != nil {
		list, err := s.opt.Follows(ctx, v.User)
		if err != nil {
			return Page{}, err
		}
		people = append(people, list...)
	}
	return s.by(ctx, v, people, before, s.opt.Channels != nil)
}

// By returns the posts of some people that the viewer can read, without replies, without the ones in channels, and without the people whom the viewer blocked or muted. There can be thousands of people.
func (s *Service) By(ctx context.Context, v access.Viewer, people []id.ID, before id.ID) (Page, error) {
	return s.by(ctx, v, people, before, false)
}

func (s *Service) by(ctx context.Context, v access.Viewer, people []id.ID, before id.ID, news bool) (Page, error) {
	hidden, err := s.hidden(ctx, v)
	if err != nil {
		return Page{}, err
	}
	people = slices.DeleteFunc(slices.Clone(people), func(p id.ID) bool { return slices.Contains(hidden, p) })
	return s.page(ctx, v, hidden, func(tx *db.Tx) ([]row, error) {
		list, err := newest(tx, v, people, top(before))
		if err != nil || !news {
			return list, err
		}
		more, err := joined(tx, v, hidden, top(before))
		return merge(list, more), err
	})
}

// newest returns one post more than a page, by people who can be thousands.
//
// A plain query for all of them reads every post that they ever wrote, or walks over the posts of everybody else. So this one first finds where the page can end. No post of the page is by a person who is not among the first in the list of newest posts, one for each person, and none is older than the last one in that list. When one person alone fills the page, none is older than the last post of that person on it. With these limits the last query looks at a few people and at most a page of posts for each.
func newest(tx *db.Tx, v access.Viewer, people []id.ID, before id.ID) ([]row, error) {
	filter, more := v.Where("p")
	// nth finds one post of each person, the newest one after skip others.
	nth := func(people []id.ID, skip int) ([]last, error) {
		// Postgres would run the inner query two times for each person without MATERIALIZED.
		return tx.All[last]("WITH x AS MATERIALIZED (SELECT a.v AS author, (SELECT p.id FROM post_post p WHERE p.author = a.v AND p.root = 0 AND p.channel = 0 AND p.id < ? AND "+filter+" ORDER BY p.id DESC LIMIT 1 OFFSET ?) AS id FROM {{rows ids}} a) SELECT author, id FROM x WHERE id > 0 ORDER BY id DESC LIMIT ?",
			slices.Concat([]any{before}, more, []any{skip, db.List(people), pageSize + 1})...)
	}
	list, err := nth(people, 0)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	var oldest id.ID
	if len(list) > pageSize {
		oldest = list[pageSize].ID
	}
	few := make([]id.ID, len(list))
	for i, l := range list {
		few[i] = l.Author
	}
	if list, err = nth(few, pageSize); err != nil {
		return nil, err
	}
	if len(list) > 0 {
		oldest = max(oldest, list[0].ID)
	}
	return tx.All[row]("SELECT "+columns+" FROM post_post p WHERE p.author {{in ids}} AND p.root = 0 AND p.channel = 0 AND p.id >= ? AND p.id < ? AND "+filter+" ORDER BY p.id DESC LIMIT ?",
		slices.Concat([]any{db.List(few), oldest, before}, more, []any{pageSize + 1})...)
}

type last struct{ Author, ID id.ID }

// Public returns the posts for everybody, without the ones in channels.
func (s *Service) Public(ctx context.Context, v access.Viewer, before id.ID) (Page, error) {
	hidden, err := s.hidden(ctx, v)
	if err != nil {
		return Page{}, err
	}
	return s.page(ctx, v, hidden, func(tx *db.Tx) ([]row, error) {
		return tx.All[row]("SELECT "+columns+" FROM post_post p WHERE p.aud = 2 AND p.root = 0 AND p.deleted = 0 AND p.channel = 0 AND p.id < ? AND NOT (p.author {{in ids}}) ORDER BY p.id DESC LIMIT ?", top(before), db.List(hidden), pageSize+1)
	})
}

// Find returns the ids of posts that belong together, as the posts with one tag. Before is zero for the first page, and next is zero at the end.
type Find func(ctx context.Context, v access.Viewer, before id.ID) (posts []id.ID, next id.ID, err error)

// Found returns the posts that another feature found, with the replies among them, the newest first. Posts that the viewer cannot read are left out, so a page can have fewer posts than the feature found.
func (s *Service) Found(ctx context.Context, v access.Viewer, find Find, before id.ID) (page Page, err error) {
	ids, next, err := find(ctx, v, before)
	if err != nil {
		return page, err
	}
	hidden, err := s.hidden(ctx, v)
	if err != nil {
		return page, err
	}
	filter, more := v.Where("p")
	var rows []row
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		rows, err = tx.All[row]("SELECT "+columns+" FROM post_post p WHERE p.id {{in ids}} AND p.deleted = 0 AND NOT (p.author {{in ids}}) AND "+filter+" ORDER BY p.id DESC",
			slices.Concat([]any{db.List(ids), db.List(hidden)}, more)...)
		return err
	})
	if err != nil {
		return page, err
	}
	list, err := s.posts(ctx, v, rows, hidden)
	return Page{slices.DeleteFunc(list, func(p Post) bool { return p.Removed }), next}, err
}

// Of returns the posts of one person that the viewer can read, without replies.
func (s *Service) Of(ctx context.Context, v access.Viewer, person, before id.ID) (Page, error) {
	return s.of(ctx, v, person, func(tx *db.Tx) ([]row, error) { return newest(tx, v, []id.ID{person}, top(before)) })
}

// Sentences returns what one person understood, as far as the viewer can read it. Others returns the other posts of the person.
func (s *Service) Sentences(ctx context.Context, v access.Viewer, person, before id.ID) (Page, error) {
	return s.of(ctx, v, person, func(tx *db.Tx) ([]row, error) { return kind(tx, v, sentences, person, before) })
}

// Understood returns the last sentences of some people that the viewer can read, at most n. The caller gives a few people only, as the ones of a small group.
func (s *Service) Understood(ctx context.Context, v access.Viewer, people []id.ID, n int) (Page, error) {
	hidden, err := s.hidden(ctx, v)
	if err != nil {
		return Page{}, err
	}
	filter, more := v.Where("p")
	return s.page(ctx, v, hidden, func(tx *db.Tx) ([]row, error) {
		return tx.All[row]("SELECT "+columns+" FROM post_post p WHERE p.author {{in ids}} AND NOT (p.author {{in ids}}) AND p.root = 0 AND p.channel = 0 AND p.deleted = 0 AND "+sentences+" AND "+filter+" ORDER BY p.id DESC LIMIT ?",
			slices.Concat([]any{db.List(people), db.List(hidden)}, more, []any{min(n, pageSize)})...)
	})
}

// Others returns the posts of one person without the ones that Sentences returns.
func (s *Service) Others(ctx context.Context, v access.Viewer, person, before id.ID) (Page, error) {
	return s.of(ctx, v, person, func(tx *db.Tx) ([]row, error) { return kind(tx, v, "p.kind <> 'understood'", person, before) })
}

// sentences has the same words as the index, so that the databases use it.
const sentences = "p.kind = 'understood'"

func kind(tx *db.Tx, v access.Viewer, which string, person, before id.ID) ([]row, error) {
	filter, more := v.Where("p")
	return tx.All[row]("SELECT "+columns+" FROM post_post p WHERE p.author = ? AND p.root = 0 AND p.channel = 0 AND p.deleted = 0 AND "+which+" AND p.id < ? AND "+filter+" ORDER BY p.id DESC LIMIT ?",
		slices.Concat([]any{person, top(before)}, more, []any{pageSize + 1})...)
}

// Count returns how many sentences a person has that the viewer can read.
func (s *Service) Count(ctx context.Context, v access.Viewer, person id.ID) (n int, err error) {
	if away, err := s.away(ctx, v, person); err != nil || away {
		return 0, err
	}
	filter, more := v.Where("p")
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		n, err = tx.One[int]("SELECT COUNT(*) FROM post_post p WHERE p.author = ? AND p.root = 0 AND p.channel = 0 AND p.deleted = 0 AND "+sentences+" AND "+filter, append([]any{person}, more...)...)
		return err
	})
	return n, err
}

// away says that one of two people blocked the other. A mute hides a person in the timelines, and not on their own page.
func (s *Service) away(ctx context.Context, v access.Viewer, person id.ID) (bool, error) {
	if !v.SignedIn() || v.User == person {
		return false, nil
	}
	return s.opt.People.Blocks(ctx, v.User, person)
}

func (s *Service) of(ctx context.Context, v access.Viewer, person id.ID, query func(tx *db.Tx) ([]row, error)) (Page, error) {
	if away, err := s.away(ctx, v, person); err != nil || away {
		return Page{}, err
	}
	return s.page(ctx, v, []id.ID{}, query)
}

// hidden returns the people whose posts a viewer does not see. It is never nil.
func (s *Service) hidden(ctx context.Context, v access.Viewer) ([]id.ID, error) {
	if !v.SignedIn() {
		return []id.ID{}, nil
	}
	list, err := s.opt.People.Hidden(ctx, v.User)
	return append([]id.ID{}, list...), err
}

// page makes a page from a query that returns up to one post more than the page has.
func (s *Service) page(ctx context.Context, v access.Viewer, hidden []id.ID, query func(tx *db.Tx) ([]row, error)) (page Page, err error) {
	var rows []row
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		rows, err = query(tx)
		return err
	})
	if err != nil {
		return page, err
	}
	if len(rows) > pageSize {
		rows = rows[:pageSize]
		page.Next = rows[pageSize-1].ID
	}
	list, err := s.posts(ctx, v, rows, hidden)
	page.Posts = slices.DeleteFunc(list, func(p Post) bool { return p.Removed })
	return page, err
}

// Talk is a post with the replies below it, the oldest first.
type Talk struct {
	Post    Post   // the first post of the talk
	Replies []Post // from the place that was asked for
	Earlier bool   // there are replies before the first one here
	Next    id.ID  // the first reply of the next part, zero at the end
}

// Talk returns the talk that a post is in. From is the first reply to show, or zero. With zero the list starts with the first reply, but when a whole page of replies is before the post, it starts with the post.
func (s *Service) Talk(ctx context.Context, v access.Viewer, post, from id.ID) (t Talk, err error) {
	p, err := s.row(ctx, post)
	if err != nil {
		return t, err
	}
	root, choose := p, false
	if p.Root != 0 {
		if from == 0 {
			from, choose = p.ID, true
		}
		if root, err = s.row(ctx, p.Root); err != nil {
			return t, err
		}
	}
	// The talk goes on when a moderator hid its first post, for the people who could read it.
	was, err := s.was(ctx, []row{root})
	if err != nil {
		return t, err
	}
	can, err := s.readable(ctx, v, &root, was[root.ID])
	if err != nil {
		return t, err
	}
	if !can {
		return t, errGone
	}
	hidden := []id.ID{}
	if !root.tends() {
		if hidden, err = s.hidden(ctx, v); err != nil {
			return t, err
		}
	}
	if v.SignedIn() && !root.tends() {
		for _, author := range []id.ID{root.Author, p.Author} {
			if author == 0 || author == v.User {
				continue
			}
			blocks, err := s.opt.People.Blocks(ctx, v.User, author)
			if err != nil {
				return t, err
			}
			if blocks {
				return t, errGone
			}
		}
	}
	// SQLite uses the index only when it sees that the root is not zero.
	where, args := "p.root > 0 AND p.root = ?", []any{root.ID}
	if len(hidden) > 0 {
		where += " AND NOT (p.author {{in ids}})"
		args = append(args, db.List(hidden))
	}
	var rows []row
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		if from != 0 {
			n, err := tx.One[int]("SELECT COUNT(*) FROM (SELECT 1 FROM post_post p WHERE "+where+" AND p.id < ? LIMIT ?) x", append(slices.Clone(args), from, pageSize)...)
			if err != nil {
				return err
			}
			if choose && n < pageSize {
				n, from = 0, 0
			}
			t.Earlier = n > 0
		}
		rows, err = tx.All[row]("SELECT "+columns+" FROM post_post p WHERE "+where+" AND p.id >= ? ORDER BY p.id LIMIT ?", append(slices.Clone(args), from, pageSize+1)...)
		return err
	})
	if err != nil {
		return t, err
	}
	if len(rows) > pageSize {
		t.Next = rows[pageSize].ID
		rows = rows[:pageSize]
	}
	list, err := s.posts(ctx, v, append([]row{root}, rows...), hidden)
	if err != nil {
		return t, err
	}
	t.Post, t.Replies = list[0], list[1:]
	if t.Post.Removed && len(t.Replies) == 0 && !t.Earlier {
		return Talk{}, errGone
	}
	return t, nil
}

// visit is how long a person can be away before the line "You have seen everything below" moves.
const visit = 30 * time.Minute

// Visit stores the newest post that a person saw in the timeline Following, and returns the newest one of the visit before. It is zero on the first visit. A call with a post of zero only asks.
func (s *Service) Visit(ctx context.Context, person, newest id.ID) (id.ID, error) {
	type mark struct {
		Seen, Was id.ID
		At        time.Time
	}
	read := func(tx *db.Tx) (mark, error) {
		list, err := tx.All[mark]("SELECT seen, was, at FROM post_seen WHERE person = ?", person)
		if err != nil || len(list) == 0 {
			return mark{}, err
		}
		return list[0], nil
	}
	now := s.now()
	next := func(m mark) mark {
		if now.Sub(m.At) > visit {
			m.Was = m.Seen
		}
		return mark{max(m.Seen, newest), m.Was, now}
	}
	var m mark
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		m, err = read(tx)
		return err
	})
	if err != nil || newest == 0 || newest <= m.Seen && now.Sub(m.At) < visit/10 {
		return m.Was, err
	}
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		if m, err = read(tx); err != nil {
			return err
		}
		m = next(m)
		_, err := tx.Exec("INSERT INTO post_seen (person, seen, was, at) VALUES (?, ?, ?, ?) ON CONFLICT (person) DO UPDATE SET seen = excluded.seen, was = excluded.was, at = excluded.at", person, m.Seen, m.Was, m.At)
		return err
	})
	return m.Was, err
}
