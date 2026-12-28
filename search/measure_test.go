package search

import (
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// TestMeasureSearch asks an index with many texts. Set LEARN3_MEASURE to the number of texts, as 1000000.
//
// A fifth of the texts are from the books. The others are by 50,000 people, and one in ten is private. A text has 40 words from a list of 50,000, and the word n of the list is n times as rare as the first one.
func TestMeasureSearch(t *testing.T) {
	count, _ := strconv.Atoi(os.Getenv("LEARN3_MEASURE"))
	if count == 0 {
		t.Skip("set LEARN3_MEASURE to the number of texts")
	}
	each(t, func(w *world) {
		dice := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // the texts must be the same each time
		zipf := rand.NewZipf(dice, 1.05, 1, 50000)
		start := time.Now()
		w.ok(w.d.Write(t.Context(), func(tx *db.Tx) error {
			_, err := tx.Exec("INSERT INTO search_build (id, subject, edition, version, at, n, live) VALUES (1, 'math', 'one', 1, 0, ?, 1)", count/5)
			return err
		}))
		w.edition = "one"
		const part = 5000
		for from := 0; from < count; from += part {
			w.ok(w.d.Write(t.Context(), func(tx *db.Tx) error {
				for n := from; n < min(from+part, count); n++ {
					words := make([]string, 40)
					for i := range words {
						words[i] = name(zipf.Uint64())
					}
					x := access.Text{Lang: "en", Audience: access.Everybody, Body: strings.Join(words, " ") + "."}
					if n%5 == 0 {
						x.Ref, x.Title = ref.Ref{Kind: ref.Statement, Key: "math/" + strconv.Itoa(n)}, strings.Join(words[:3], " ")
						if err := put(tx, x, -int64(inOrder+n), []string{inBuild(1)}); err != nil {
							return err
						}
						continue
					}
					r := dice.Float64()
					x.Ref, x.Author, x.At = ref.Of(ref.Post, id.ID(1000+n)), id.ID(1+r*r*r*50000), id.ID(1000+n)
					if n%10 == 1 {
						x.Audience = access.Audience{}
					}
					if err := put(tx, x, int64(x.At), scopes(x)); err != nil {
						return err
					}
				}
				return nil
			}))
		}
		w.t.Logf("%d texts in %v", count, time.Since(start).Round(time.Second))
		w.ok(w.d.Write(t.Context(), func(tx *db.Tx) error { _, err := tx.Exec("ANALYZE"); return err }))
		w.times()
	})
}

// name returns the word n of the list.
func name(n uint64) string {
	s := "q"
	for ; n > 0; n /= 15 {
		s += string("bcdfghklmnprtvz"[n%15]) + "a"
	}
	return s
}

// times asks each question 30 times and writes down how long the answers take.
func (w *world) times() {
	w.any = true
	v := access.Viewer{User: kim, Lang: "en", Spaces: []id.ID{5, 6, 7}}
	for _, c := range []struct{ name, words string }{
		{"the most common word", name(1)},
		{"a common word", name(10)},
		{"a word in one of 100 texts", name(100)},
		{"a rare word", name(10000)},
		{"two common words", name(5) + " " + name(8)},
		{"four common words", name(2) + " " + name(3) + " " + name(5) + " " + name(8)},
		{"a common and a rare word", name(2) + " " + name(3000)},
		{"two words in quotes", `"` + name(5) + " " + name(8) + `"`},
		{"four words, never together", name(900) + " " + name(1700) + " " + name(2500) + " " + name(4000)},
		{"no text", "zebra"},
	} {
		times := make([]time.Duration, 30)
		hits := 0
		for i := range times {
			at := time.Now()
			f, err := w.Search(w.t.Context(), v, Query{Words: c.words})
			w.ok(err)
			times[i], hits = time.Since(at), 0
			for _, p := range f.Parts {
				hits += len(p.Hits)
			}
		}
		slices.Sort(times)
		w.t.Logf("%-28s %2d results, median %v, p95 %v", c.name, hits, times[15].Round(100*time.Microsecond), times[28].Round(100*time.Microsecond))
	}
}
