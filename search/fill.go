package search

import (
	"cmp"
	"context"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/job"
	"github.com/tamnd/learn3/ref"
)

// step is how many texts of people one event of the first filling brings.
const step = 200

// filling is the kind of the events that bring the texts from before the search. The reader of the other events handles them too, so an old text never comes after a new one.
const filling = "search.fill"

type rest struct {
	Kind  ref.Kind `json:"kind"`
	After id.ID    `json:"after"`
}

// Subscribe keeps the index in step with the texts of people.
func (s *Service) Subscribe(b *event.Bus) {
	kinds := []string{filling}
	for _, k := range slices.Sorted(maps.Keys(s.opt.Sources)) {
		kinds = append(kinds, string(k)+".created", string(k)+".edited", string(k)+".deleted")
	}
	b.On("search.put", kinds, s.store)
}

// Jobs has the work that brings the books and the texts from before into the index.
func (s *Service) Jobs() []job.Job {
	return []job.Job{{Name: "search.fill", When: job.Every(time.Minute), Limit: time.Hour, Run: s.Fill}}
}

// store reads a thing after an event about it, and puts it in the index or takes it away.
func (s *Service) store(ctx context.Context, e event.Event) error {
	if e.Kind == filling {
		r, err := e.Decode[rest]()
		if err != nil {
			return err
		}
		return s.more(ctx, r)
	}
	x, ok := e.Object.ID()
	source := s.opt.Sources[e.Object.Kind]
	if !ok || source == nil {
		return nil
	}
	list, err := source(ctx, x, x, 1)
	if err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		if err := remove(tx, e.Object); err != nil || len(list) == 0 {
			return err
		}
		return put(tx, list[0], int64(cmp.Or(list[0].At, x)), scopes(list[0]))
	})
}

// more puts the next texts of a kind in the index.
func (s *Service) more(ctx context.Context, r rest) error {
	source := s.opt.Sources[r.Kind]
	if source == nil {
		return nil
	}
	list, err := source(ctx, r.After+1, math.MaxInt64, step)
	if err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		for _, x := range list {
			if err := remove(tx, x.Ref); err != nil {
				return err
			}
			if err := put(tx, x, int64(x.At), scopes(x)); err != nil {
				return err
			}
		}
		if len(list) < step {
			return nil
		}
		r.After, _ = list[len(list)-1].Ref.ID()
		return event.Append(tx, event.Event{Kind: filling}, r)
	})
}

func remove(tx *db.Tx, r ref.Ref) error {
	_, err := tx.Exec("DELETE FROM search_doc WHERE kind = ? AND name = ?", string(r.Kind), r.Key)
	return err
}

// put writes a text. A text without words has no row.
func put(tx *db.Tx, x access.Text, place int64, scope []string) error {
	if x.Title == "" && x.Body == "" {
		return nil
	}
	words := line(x, scope...)
	columns, values := "place, kind, name, lang, author, aud, aud_id, body, words", "?, ?, ?, ?, ?, ?, ?, ?, ?"
	args := []any{place, string(x.Ref.Kind), x.Ref.Key, x.Lang, x.Author, x.Level, x.Space, x.Body, words}
	if tx.DB().Dialect().Name() == "postgres" {
		columns, values, args = columns+", found", values+", CAST(? AS TSVECTOR)", append(args, vector(words))
	}
	_, err := tx.Exec("INSERT INTO search_doc ("+columns+") VALUES ("+values+")", args...)
	return err
}

// The limits of Postgres for the places of a word.
const (
	maxPlace  = 16383
	maxPlaces = 255
)

// vector writes the words as a tsvector. The marks have no place, and so have the words far behind in a very long text.
func vector(words string) string {
	places := map[string][]int{}
	n, part := 0, 0
	for w := range strings.SplitSeq(words, " ") {
		if n++; w == border {
			part++
		}
		list := places[w]
		if part < 2 && n <= maxPlace && len(list) < maxPlaces {
			list = append(list, n)
		}
		places[w] = list
	}
	var b strings.Builder
	for i, w := range slices.Sorted(maps.Keys(places)) {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString("'" + w + "'")
		for j, p := range places[w] {
			if j == 0 {
				b.WriteByte(':')
			} else {
				b.WriteByte(',')
			}
			b.WriteString(strconv.Itoa(p))
		}
	}
	return b.String()
}

// Fill starts the filling for the kinds that are not in the index yet, and brings the current edition of the books into it. The job calls it each minute, and most of the time there is nothing to do.
func (s *Service) Fill(ctx context.Context) error {
	if err := s.start(ctx); err != nil {
		return err
	}
	return s.books(ctx)
}

func (s *Service) start(ctx context.Context) error {
	type have struct {
		Kind    string
		Version int
	}
	var ready []have
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		ready, err = tx.All[have]("SELECT kind, version FROM search_kind")
		return err
	})
	if err != nil {
		return err
	}
	for _, k := range slices.Sorted(maps.Keys(s.opt.Sources)) {
		if slices.Contains(ready, have{string(k), version}) {
			continue
		}
		err := s.db.Write(ctx, func(tx *db.Tx) error {
			if _, err := tx.Exec("INSERT INTO search_kind (kind, version) VALUES (?, ?) ON CONFLICT (kind) DO UPDATE SET version = excluded.version", string(k), version); err != nil {
				return err
			}
			return event.Append(tx, event.Event{Kind: filling}, rest{Kind: k})
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// build is an edition of the books in the index.
type build struct {
	ID      int64
	Subject string
	Edition string
	Version int
	At      int
	N       int
	Live    bool
}

// inOrder is the number of places of one build.
const inOrder = 1 << 24

func (b build) place() int64 { return -(b.ID*inOrder + int64(b.N)) }

func (s *Service) books(ctx context.Context) error {
	if s.opt.Books == nil {
		return nil
	}
	want, err := s.opt.Books.Editions(ctx)
	if err != nil {
		return err
	}
	var builds []build
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		builds, err = tx.All[build]("SELECT id, subject, edition, version, at, n, live FROM search_build ORDER BY id")
		return err
	})
	if err != nil {
		return err
	}
	for _, subject := range slices.Sorted(maps.Keys(want)) {
		b := build{Subject: subject, Edition: want[subject], Version: version}
		if i := slices.IndexFunc(builds, func(o build) bool {
			return o.Subject == b.Subject && o.Edition == b.Edition && o.Version == b.Version
		}); i >= 0 {
			b = builds[i]
		} else if b, err = s.begin(ctx, b); err != nil {
			return err
		}
		if err := s.write(ctx, &b); err != nil {
			return err
		}
		for _, o := range builds {
			if o.Subject == subject && o.ID != b.ID {
				if err := s.drop(ctx, o); err != nil {
					return err
				}
			}
		}
	}
	for _, o := range builds {
		if _, ok := want[o.Subject]; !ok {
			if err := s.drop(ctx, o); err != nil {
				return err
			}
		}
	}
	return nil
}

// filling says that a subject has books, and no edition of them is in the index yet.
func (s *Service) filling(ctx context.Context) (bool, error) {
	if s.opt.Books == nil {
		return false, nil
	}
	want, err := s.opt.Books.Editions(ctx)
	if err != nil || len(want) == 0 {
		return false, err
	}
	var live []string
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		live, err = tx.All[string]("SELECT subject FROM search_build WHERE live = 1")
		return err
	})
	for subject := range want {
		if !slices.Contains(live, subject) {
			return true, err
		}
	}
	return false, err
}

func (s *Service) begin(ctx context.Context, b build) (build, error) {
	err := s.db.Write(ctx, func(tx *db.Tx) (err error) {
		if b.ID, err = tx.One[int64]("SELECT COALESCE(MAX(id), 0) + 1 FROM search_build"); err != nil {
			return err
		}
		_, err = tx.Exec("INSERT INTO search_build (id, subject, edition, version, at, n, live) VALUES (?, ?, ?, ?, 0, 0, 0)", b.ID, b.Subject, b.Edition, b.Version)
		return err
	})
	return b, err
}

// write brings an edition into the index in many small transactions, so other work can go on. After a stop, the next call goes on from the same place. At the end, the search changes to this edition in one step.
func (s *Service) write(ctx context.Context, b *build) error {
	for !b.Live {
		list, next, err := s.opt.Books.Texts(ctx, b.Subject, b.Edition, b.At)
		if err != nil {
			return err
		}
		after := *b
		err = s.db.Write(ctx, func(tx *db.Tx) error {
			after = *b
			for _, x := range list {
				after.N++
				if err := put(tx, x, after.place(), []string{inBuild(b.ID)}); err != nil {
					return err
				}
			}
			after.At, after.Live = next, next == 0
			if after.Live {
				if _, err := tx.Exec("UPDATE search_build SET live = 0 WHERE subject = ?", b.Subject); err != nil {
					return err
				}
			}
			_, err := tx.Exec("UPDATE search_build SET at = ?, n = ?, live = ? WHERE id = ?", after.At, after.N, after.Live, b.ID)
			return err
		})
		if err != nil {
			return err
		}
		*b = after
	}
	return nil
}

// drop deletes an edition from the index, also in small steps.
func (s *Service) drop(ctx context.Context, b build) error {
	const part = 500
	for from := b.ID * inOrder; from <= b.place()*-1; from += part {
		err := s.db.Write(ctx, func(tx *db.Tx) error {
			_, err := tx.Exec("DELETE FROM search_doc WHERE place <= ? AND place > ?", -from, -from-part)
			return err
		})
		if err != nil {
			return err
		}
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.Exec("DELETE FROM search_build WHERE id = ?", b.ID)
		return err
	})
}

// Reset empties the index. The job Fill makes it again.
func (s *Service) Reset(ctx context.Context) error {
	for {
		var n int64
		err := s.db.Write(ctx, func(tx *db.Tx) (err error) {
			if _, err := tx.Exec("DELETE FROM search_kind"); err != nil {
				return err
			}
			if _, err := tx.Exec("UPDATE search_build SET live = 0, version = 0"); err != nil {
				return err
			}
			n, err = tx.Exec("DELETE FROM search_doc WHERE place IN (SELECT place FROM search_doc LIMIT 1000)")
			return err
		})
		if err != nil {
			return err
		}
		if n == 0 {
			break
		}
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.Exec("DELETE FROM search_build")
		return err
	})
}
