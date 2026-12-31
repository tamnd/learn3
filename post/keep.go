package post

import (
	"context"
	"strings"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// Kinds returns the kind of a post.
func (s *Service) Kinds() []ref.Kind { return []ref.Kind{ref.Post} }

// titleLength is the number of characters of a post in its card.
const titleLength = 80

// Resolve returns the cards of posts, with the first words as the title.
func (s *Service) Resolve(ctx context.Context, v access.Viewer, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
	ids := map[id.ID]ref.Ref{}
	var list []id.ID
	for _, r := range refs {
		if i, ok := r.ID(); ok {
			ids[i] = r
			list = append(list, i)
		}
	}
	out := map[ref.Ref]ref.Card{}
	if len(list) == 0 {
		return out, nil
	}
	hidden, err := s.hidden(ctx, v)
	if err != nil {
		return nil, err
	}
	filter, args := v.Where("p")
	var rows []row
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		rows, err = tx.All[row]("SELECT "+columns+" FROM post_post p WHERE p.id {{in ids}} AND p.deleted = 0 AND NOT (p.author {{in ids}}) AND "+filter, append([]any{db.List(list), db.List(hidden)}, args...)...)
		return err
	})
	if err != nil {
		return nil, err
	}
	authors := make([]id.ID, len(rows))
	for i, p := range rows {
		authors[i] = p.Author
	}
	persons, err := s.opt.People.People(ctx, authors)
	if err != nil {
		return nil, err
	}
	for _, p := range rows {
		if person, ok := persons[p.Author]; ok {
			r := ids[p.ID]
			out[r] = ref.Card{Ref: r, Title: s.title(p.Body, person), Subtitle: "@" + person.Handle, URL: "/posts/" + p.ID.String(), Author: p.Author, Helps: p.Root != 0}
		}
	}
	return out, nil
}

// title returns the first words of a text.
func (s *Service) title(body string, author access.Person) string {
	d, _ := doc.Parse(body, s.profile)
	words := []rune(strings.Join(strings.Fields(d.Text()), " "))
	switch {
	case len(words) == 0:
		return author.Name
	case len(words) <= titleLength:
		return string(words)
	}
	cut := string(words[:titleLength])
	if i := strings.LastIndexByte(cut, ' '); i > titleLength/2 {
		cut = cut[:i]
	}
	return cut + "…"
}

// Export writes the posts of a person, with their old texts, and the votes of the person. The feature that keeps the pictures writes the files, and each file has the id of its picture as its name.
func (s *Service) Export(ctx context.Context, person id.ID, f *archive.Folder) error {
	type old struct {
		Text string    `json:"text"`
		At   time.Time `json:"at"`
	}
	type answer struct {
		Text  string `json:"text"`
		Votes int    `json:"votes"`
	}
	type post struct {
		ID       id.ID     `json:"id"`
		At       time.Time `json:"at"`
		Audience Audience  `json:"audience"`
		Channel  id.ID     `json:"channel,omitzero"`
		Kind     Kind      `json:"kind,omitzero"`
		Facts    *Facts    `json:"facts,omitzero"`
		Text     string    `json:"text"`
		About    ref.Ref   `json:"about,omitzero"`
		Quote    id.ID     `json:"quote,omitzero"`
		ReplyTo  id.ID     `json:"reply_to,omitzero"`
		Edited   time.Time `json:"edited,omitzero"`
		Hidden   bool      `json:"hidden,omitzero"` // by a moderator
		Before   []old     `json:"before,omitzero"`
		Pictures []Attach  `json:"pictures,omitzero"`
		Poll     []answer  `json:"poll,omitzero"`
	}
	type vote struct {
		Post id.ID  `json:"post"`
		Text string `json:"choice"`
	}
	list, votes := []post{}, []vote{}
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		texts := map[id.ID][]old{}
		for v, err := range tx.Rows[version]("SELECT v.post, v.n, v.body, v.html, v.html_v, v.at FROM post_version v JOIN post_post p ON p.id = v.post WHERE p.author = ? ORDER BY v.post, v.n", person) {
			if err != nil {
				return err
			}
			texts[v.Post] = append(texts[v.Post], old{v.Body, v.At})
		}
		pictures := map[id.ID][]Attach{}
		for a, err := range tx.Rows[attached]("SELECT a.post, a.n, a.picture, a.alt FROM post_picture a JOIN post_post p ON p.id = a.post WHERE p.author = ? ORDER BY a.post, a.n", person) {
			if err != nil {
				return err
			}
			pictures[a.Post] = append(pictures[a.Post], Attach{a.Picture, a.Alt})
		}
		polls := map[id.ID][]answer{}
		for c, err := range tx.Rows[choice]("SELECT c.post, c.n, c.body, c.html, c.html_v, c.votes FROM post_choice c JOIN post_post p ON p.id = c.post WHERE p.author = ? ORDER BY c.post, c.n", person) {
			if err != nil {
				return err
			}
			polls[c.Post] = append(polls[c.Post], answer{c.Body, c.Votes})
		}
		if votes, err = tx.All[vote]("SELECT v.post, c.body AS text FROM post_vote v JOIN post_choice c ON c.post = v.post AND c.n = v.n WHERE v.person = ? ORDER BY v.post", person); err != nil {
			return err
		}
		was := map[id.ID]access.Audience{}
		for h, err := range tx.Rows[hidden]("SELECT h.post, h.aud, h.aud_id FROM post_hidden h JOIN post_post p ON p.id = h.post WHERE p.author = ?", person) {
			if err != nil {
				return err
			}
			was[h.Post] = h.Audience
		}
		for p, err := range tx.Rows[row]("SELECT "+columns+" FROM post_post p WHERE p.author = ? ORDER BY p.id", person) {
			if err != nil {
				return err
			}
			to := p.Audience
			if p.hidden() {
				to = was[p.ID]
			}
			list = append(list, post{p.ID, p.ID.Time(), p.audience(to), p.Channel, p.Kind, p.facts(), p.Body, p.About, p.Quote, p.ReplyTo, p.Edited, p.hidden(), texts[p.ID], pictures[p.ID], polls[p.ID]})
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err := f.JSON("posts.json", list); err != nil {
		return err
	}
	return f.JSON("votes.json", votes)
}

// Erase deletes the posts and the votes of a person. The feature that keeps the pictures deletes those. A post that somebody answered leaves an empty place in the talk.
func (s *Service) Erase(tx *db.Tx, person id.ID) error {
	const mine = "SELECT COUNT(*) FROM post_post c WHERE c.author = ? AND c.deleted = 0 AND "
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{"UPDATE post_post SET replies = replies - (" + mine + "c.root = post_post.id) WHERE id IN (SELECT root FROM post_post WHERE author = ? AND root > 0)", []any{person, person}},
		{"UPDATE post_post SET replies = replies - (" + mine + "c.reply_to = post_post.id) WHERE root > 0 AND id IN (SELECT reply_to FROM post_post WHERE author = ? AND root > 0)", []any{person, person}},
		{"DELETE FROM post_version WHERE post IN (SELECT id FROM post_post WHERE author = ?)", []any{person}},
		{"DELETE FROM post_hidden WHERE post IN (SELECT id FROM post_post WHERE author = ?)", []any{person}},
		{"DELETE FROM post_picture WHERE post IN (SELECT id FROM post_post WHERE author = ?)", []any{person}},
		{"DELETE FROM post_vote WHERE post IN (SELECT id FROM post_post WHERE author = ?)", []any{person}},
		{"DELETE FROM post_choice WHERE post IN (SELECT id FROM post_post WHERE author = ?)", []any{person}},
		{"DELETE FROM post_poll WHERE post IN (SELECT id FROM post_post WHERE author = ?)", []any{person}},
		{"UPDATE post_choice SET votes = votes - 1 WHERE post IN (SELECT post FROM post_vote WHERE person = ?) AND n = (SELECT v.n FROM post_vote v WHERE v.person = ? AND v.post = post_choice.post)", []any{person, person}},
		{"UPDATE post_poll SET voters = voters - 1 WHERE post IN (SELECT post FROM post_vote WHERE person = ?)", []any{person}},
		{"DELETE FROM post_vote WHERE person = ?", []any{person}},
		{"DELETE FROM post_post WHERE author = ? AND replies = 0", []any{person}},
		{empty + " WHERE author = ?", []any{s.now(), person}},
		{"DELETE FROM post_seen WHERE person = ?", []any{person}},
	} {
		if _, err := tx.Exec(q.sql, q.args...); err != nil {
			return err
		}
	}
	return nil
}
