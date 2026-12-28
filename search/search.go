// Package search finds texts by their words: the books, the notes, the posts, the articles and the questions.
//
// The other features give their texts to this package, and each text says who can read it. The index is in the database of the program, so there is no second server. The database finds the texts that a viewer can read and that have the words, and the package puts them in order. So both databases give the same answers.
//
// Accents make no difference, but a text with the same accents comes first. A name in a formula is a word too: "ker" finds \ker.
package search

import (
	"context"
	"embed"
	"io/fs"
	"slices"
	"strings"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

//go:embed migrations/*.sql
var files embed.FS

// Source returns the texts of one kind with an id between two others, the lowest id first. A text that is deleted is not there.
type Source func(ctx context.Context, from, to id.ID, limit int) ([]access.Text, error)

// Books has the texts that do not come from people.
type Books struct {
	// Editions returns the edition of each subject that people read now.
	Editions func(ctx context.Context) (map[string]string, error)

	// Texts returns some texts of an edition, in the order of the books. The first call has from zero. The second result is for the next call, and zero at the end.
	Texts func(ctx context.Context, subject, edition string, from int) ([]access.Text, int, error)
}

// Options has what the service needs from the program.
type Options struct {
	// Sources has the texts of people by their kind, as ref.Post. The service reads the events "post.created", "post.edited" and "post.deleted".
	Sources map[ref.Kind]Source

	// Books can be nil.
	Books *Books

	// Cards gives the titles and the addresses of the results. It is necessary, and it has the last word: a thing without a card for the viewer is not a result.
	Cards ref.Lookup

	// People has the people whom a viewer does not see. It is necessary.
	People access.People

	// Names returns the things that have the words in their name, the best ones first, as a concept or a volume. It can be nil.
	Names func(ctx context.Context, words string) ([]ref.Card, error)

	// Math makes MathML from the formulas in the results. Without it, they show the TeX.
	Math doc.Math
}

// Service has all actions of the search.
type Service struct {
	db  *db.DB
	opt Options
}

// New returns the service.
func New(d *db.DB, opt Options) (*Service, error) {
	if opt.Cards == nil || opt.People == nil {
		return nil, errs.New(errs.Internal, "search: the options need Cards and People")
	}
	return &Service{d, opt}, nil
}

// Name returns "search".
func (s *Service) Name() string { return "search" }

// Migrations returns the tables.
func (s *Service) Migrations() fs.FS { return files }

// HasBooks reports whether the search has books.
func (s *Service) HasBooks() bool { return s.opt.Books != nil }

// Export writes nothing: the texts are in the parts of the other features.
func (s *Service) Export(context.Context, id.ID, *archive.Folder) error { return nil }

// Erase deletes the texts of a person.
func (s *Service) Erase(tx *db.Tx, person id.ID) error {
	_, err := tx.Exec("DELETE FROM search_doc WHERE author = ? AND author <> 0", person)
	return err
}

// Group is a part of the results.
type Group string

// The groups, in the order of the page.
const (
	Names  Group = "names"  // things with the words in their name
	InBook Group = "books"  // texts of the books
	Yours  Group = "yours"  // texts of the viewer
	Others Group = "others" // texts of other people
)

// Query is a question.
type Query struct {
	Words string
	In    Group // only this group, or all of them when it is empty
	Page  int   // from 1, for one group
}

// The sizes of the answers.
const (
	first      = 5  // results of a group when all groups are there
	pageSize   = 20 // of one group
	maxPage    = 10
	candidates = 300 // that the index gives for one condition
)

// Hit is a result.
type Hit struct {
	ref.Card
	Lang   string         `json:"lang,omitzero"`
	HTML   string         `json:"html,omitzero"` // the part of the text with the words, which are in <mark>
	Author *access.Person `json:"author,omitzero"`
	At     time.Time      `json:"at,omitzero"`
}

// Part is a group of results.
type Part struct {
	Group Group `json:"in"`
	Hits  []Hit `json:"items"`
	More  bool  `json:"more,omitzero"`
}

// Found is the answer to a question.
type Found struct {
	Match Match  `json:"match,omitzero"` // whether the results have all words. It is empty when the question has no word
	Parts []Part `json:"parts"`          // the groups with results

	// Filling says that the index does not have all books yet, so some results are not there.
	Filling bool `json:"filling,omitzero"`
}

// Search returns the texts with the words that the viewer can read. When no text has all words, it looks for the texts with all but one, and then for the ones with some of them.
func (s *Service) Search(ctx context.Context, v access.Viewer, q Query) (Found, error) {
	out := Found{Parts: []Part{}}
	groups := []Group{Names, InBook, Yours, Others}
	if q.In != "" {
		if !slices.Contains(groups[1:], q.In) {
			return out, errs.Field("in", "the parts of a search are books, yours and others")
		}
		groups = []Group{q.In}
	}
	if q.Page = max(q.Page, 1); q.Page > maxPage {
		return out, errs.Field("page", "a search shows at most %d pages", maxPage)
	}
	terms := parse(q.Words)
	ctx = access.With(ctx, v)
	if groups[0] == Names {
		groups = groups[1:]
		// A formula is not a name.
		if s.opt.Names != nil && q.Words != "" && !strings.ContainsAny(q.Words, `\^{$`) {
			cards, err := s.opt.Names(ctx, q.Words)
			if err != nil {
				return out, err
			}
			p := Part{Group: Names, More: len(cards) > first}
			for _, c := range cards[:min(len(cards), first)] {
				p.Hits = append(p.Hits, Hit{Card: c})
			}
			if len(p.Hits) > 0 {
				out.Parts = append(out.Parts, p)
			}
		}
	}
	if len(terms) == 0 {
		return out, nil
	}
	if slices.Contains(groups, InBook) {
		var err error
		if out.Filling, err = s.filling(ctx); err != nil {
			return out, err
		}
	}
	hidden := []id.ID{}
	if v.SignedIn() {
		list, err := s.opt.People.Hidden(ctx, v.User)
		if err != nil {
			return out, err
		}
		hidden = append(hidden, list...)
	}
	for _, m := range []Match{All, Most, Some} {
		if m == Most && len(terms) < 3 || m == Some && len(terms) < 2 {
			continue // the same as the step after or before it
		}
		out.Match = m
		empty := true
		for _, g := range groups {
			p, err := s.group(ctx, v, g, q, terms, m, hidden)
			if err != nil {
				return out, err
			}
			if len(p.Hits) > 0 {
				empty = false
				out.Parts = append(out.Parts, p)
			}
		}
		if !empty {
			return out, nil
		}
	}
	out.Match = All
	return out, nil
}

// row is a text of the index.
type row struct {
	Place int64
	Kind  string
	Name  string
	Lang  string
	Words string
}

func (r row) ref() ref.Ref { return ref.Ref{Kind: ref.Kind(r.Kind), Key: r.Name} }

// group returns the results of one group.
func (s *Service) group(ctx context.Context, v access.Viewer, g Group, q Query, terms []term, m Match, hidden []id.ID) (Part, error) {
	out := Part{Group: g}
	rows, err := s.candidates(ctx, v, g, terms, m, hidden)
	if err != nil || len(rows) == 0 {
		return out, err
	}
	rows = order(rows, terms, v.Lang)
	from, size := 0, first
	if q.In != "" {
		from, size = (q.Page-1)*pageSize, pageSize
	}
	// The index can be some moments behind, and the feature of a thing can know more. So only a thing with a card counts.
	var shown []row
	cards := map[ref.Ref]ref.Card{}
	for part := range slices.Chunk(rows, 2*pageSize) {
		refs := make([]ref.Ref, len(part))
		for i, r := range part {
			refs[i] = r.ref()
		}
		found, err := s.opt.Cards(ctx, refs)
		if err != nil {
			return out, err
		}
		for _, r := range part {
			if c, ok := found[r.ref()]; ok && c.URL != "" {
				cards[r.ref()] = c
				shown = append(shown, r)
			}
		}
		if len(shown) > from+size {
			break
		}
	}
	out.More = len(shown) > from+size && (q.In == "" || q.Page < maxPage)
	shown = shown[min(from, len(shown)):min(from+size, len(shown))]
	out.Hits, err = s.hits(ctx, shown, cards, terms)
	return out, err
}

// order puts the best texts first, and keeps one text of each thing. A text of the books is there in each language, and the one in the language of the viewer is better.
func order(rows []row, terms []term, lang string) []row {
	lines := make([]string, len(rows))
	for i, r := range rows {
		lines[i] = r.Words
	}
	points := rank(lines, terms)
	index := make([]int, len(rows))
	for i, r := range rows {
		index[i] = i
		if r.Lang != "" && r.Lang != lang {
			points[i] *= 0.9
		}
	}
	slices.SortFunc(index, func(a, b int) int {
		switch {
		case points[a] > points[b]:
			return -1
		case points[a] < points[b]:
			return 1
		case rows[a].Place > rows[b].Place:
			return -1
		case rows[a].Place < rows[b].Place:
			return 1
		}
		return 0
	})
	seen := map[ref.Ref]int{}
	var out []row
	for _, i := range index {
		r := rows[i]
		if at, ok := seen[r.ref()]; ok {
			if r.Lang == lang {
				out[at] = r
			}
			continue
		}
		seen[r.ref()] = len(out)
		out = append(out, r)
	}
	return out
}

const (
	taste   = 2000  // texts that a search on Postgres reads first
	farWalk = 30000 // the most texts that it reads one after the other
)

// fromPostgres returns the texts with the highest places for one condition.
//
// There are two ways. For a common word it is fast to read the texts in the order of their places until there are enough. For a rare word it is fast to take all its texts from the index of words and to sort them. Postgres can choose the way itself, but it knows only how common each word is in all texts. When a word is common in the books and nobody uses it in a post, Postgres can read all posts and find nothing. So the search looks at some texts first and chooses from what it finds.
func fromPostgres(tx *db.Tx, words string, g Group, filter string, args []any) ([]row, error) {
	const get = "SELECT d.place, d.kind, d.name, d.lang, d.words FROM "
	far := farWalk
	if strings.Contains(words, "<->") {
		// The index of words does not know which words are neighbours, so the second way must read each text with all the words.
		far *= 5
	}
	if g != Yours { // the texts of one person are never many
		half := "place > 0"
		if g == InBook {
			half = "place < 0"
		}
		for n := taste; ; {
			list, err := tx.All[row](get+"(SELECT * FROM search_doc WHERE "+half+" ORDER BY place DESC LIMIT ?) d WHERE d.found @@ CAST(? AS TSQUERY) AND "+filter+" ORDER BY d.place DESC LIMIT ?",
				slices.Concat([]any{n, words}, args, []any{candidates})...)
			if err != nil || len(list) == candidates {
				return list, err
			}
			if n > taste || len(list) == 0 {
				break
			}
			// Half as many again as the first texts promise.
			if n = taste * candidates / len(list) * 3 / 2; n > far {
				break
			}
		}
	}
	// The sum keeps Postgres from the first way.
	return tx.All[row](get+"search_doc d WHERE d.found @@ CAST(? AS TSQUERY) AND "+filter+" ORDER BY d.place + 0 DESC LIMIT ?",
		slices.Concat([]any{words}, args, []any{candidates})...)
}

// candidates asks the index. It takes the texts with the words in the title and then the other ones, each time the ones with the highest places.
func (s *Service) candidates(ctx context.Context, v access.Viewer, g Group, terms []term, m Match, hidden []id.ID) (rows []row, err error) {
	filter, args := v.Where("d")
	var scope node
	switch g {
	case InBook:
		var builds []int64
		if err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
			builds, err = tx.All[int64]("SELECT id FROM search_build WHERE live = 1 ORDER BY id")
			return err
		}); err != nil || len(builds) == 0 {
			return nil, err
		}
		for _, b := range builds {
			scope.kids = append(scope.kids, one(inBuild(b)))
		}
		filter += " AND d.author = 0 AND d.place < 0"
	case Yours:
		if !v.SignedIn() {
			return nil, nil
		}
		scope.kids = []node{one(byAuthor(v.User))}
		filter += " AND d.author = ?"
		args = append(args, v.User)
	case Others:
		scope.kids = []node{one(isPublic)}
		if len(v.Spaces) <= maxSpaces {
			for _, x := range v.Spaces {
				scope.kids = append(scope.kids, one(inSpace(x)))
			}
		} else {
			scope.kids = nil // the filter of the rows does it alone
		}
		filter += " AND d.place > 0 AND d.author <> ? AND NOT (d.author {{in ids}})"
		args = append(args, v.User, db.List(hidden))
	}
	scope.op = "or"
	seen := map[int64]bool{}
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		rows = nil
		clear(seen)
		postgres := s.db.Dialect().Name() == "postgres"
		if postgres {
			// Without the first one, Postgres makes one plan for all words after some questions, and a common word needs another plan than a rare one. The compiler of the second one takes longer than a question.
			for _, q := range []string{"SET LOCAL plan_cache_mode = force_custom_plan", "SET LOCAL jit = off"} {
				if _, err := tx.Exec(q); err != nil {
					return err
				}
			}
		}
		for _, c := range conditions(terms, m) {
			if scope.kids != nil {
				c = and(scope, c)
			}
			var list []row
			var err error
			if postgres {
				list, err = fromPostgres(tx, c.postgres(), g, filter, args)
			} else {
				list, err = tx.All[row]("SELECT d.place, d.kind, d.name, d.lang, d.words FROM search_word w JOIN search_doc d ON d.place = w.rowid WHERE search_word MATCH ? AND "+filter+" ORDER BY w.rowid DESC LIMIT ?",
					slices.Concat([]any{c.sqlite()}, args, []any{candidates})...)
			}
			if err != nil {
				return err
			}
			for _, r := range list {
				if !seen[r.Place] {
					seen[r.Place] = true
					rows = append(rows, r)
				}
			}
		}
		return nil
	})
	return rows, err
}

// maxSpaces is how many spaces a question to the index has.
const maxSpaces = 100

// hits makes the results from rows.
func (s *Service) hits(ctx context.Context, rows []row, cards map[ref.Ref]ref.Card, terms []term) ([]Hit, error) {
	places := make([]id.ID, len(rows))
	var authors []id.ID
	for i, r := range rows {
		places[i] = id.ID(r.Place)
		if a := cards[r.ref()].Author; a != 0 {
			authors = append(authors, a)
		}
	}
	type body struct {
		Place int64
		Body  string
	}
	texts := map[int64]string{}
	err := s.db.Read(ctx, func(tx *db.Tx) error {
		for b, err := range tx.Rows[body]("SELECT place, body FROM search_doc WHERE place {{in ids}}", db.List(places)) {
			if err != nil {
				return err
			}
			texts[b.Place] = b.Body
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	people := map[id.ID]access.Person{}
	if len(authors) > 0 {
		if people, err = s.opt.People.People(ctx, authors); err != nil {
			return nil, err
		}
	}
	out := make([]Hit, len(rows))
	for i, r := range rows {
		h := Hit{Card: cards[r.ref()], Lang: r.Lang, HTML: part(texts[r.Place], terms, s.opt.Math)}
		if r.Place > 0 {
			h.At = id.ID(r.Place).Time()
		}
		if p, ok := people[h.Card.Author]; ok {
			h.Author = &p
		}
		out[i] = h
	}
	return out, nil
}
