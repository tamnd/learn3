package post

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/id"
)

// TestMeasureTimelines reads timelines with many posts in the table. Set LEARN3_MEASURE to the number of posts, as 5000000.
//
// There are 50,000 authors, and few of them write most of the posts. A half of the posts are replies.
func TestMeasureTimelines(t *testing.T) {
	count, _ := strconv.Atoi(os.Getenv("LEARN3_MEASURE"))
	if count == 0 {
		t.Skip("set LEARN3_MEASURE to the number of posts")
	}
	each(t, func(w *world) {
		w.many = true
		start := time.Now()
		first := id.At(w.now.Add(-365 * 24 * time.Hour))
		step := (int64(id.At(w.now)) - int64(first)) / int64(count)
		const part = 250000
		for from := 0; from < count; from += part {
			w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error {
				_, err := tx.Exec(`WITH RECURSIVE n(i) AS (SELECT CAST(? AS BIGINT) UNION ALL SELECT i + 1 FROM n WHERE i < ?),
					u(i, r) AS (SELECT i, ((i * 7368787) % 1000003) / 1000003.0 FROM n)
					INSERT INTO post_post (id, author, aud, aud_id, body, html, html_v, about, quote, quote_version, reply_to, root, lang, replies, version, edited, deleted)
					SELECT ? + i * ?, 100 + CAST(r * r * r * 50000 AS BIGINT), 2, 0, ?, ?, 1, '', 0, 0, 0, (i % 2) * (? + (i - 1) * ?), 'en', 0, 1, 0, 0 FROM u`,
					from, min(from+part, count)-1, first, step, sample, "<p>"+sample+"</p>", first, step)
				return err
			}))
		}
		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { _, err := tx.Exec("ANALYZE"); return err }))
		if strings.HasSuffix(w.t.Name(), "/postgres") {
			// Postgres cleans a table that grows by itself. Before that, it looks into the table for each entry of an index.
			for clean := 0; clean == 0; time.Sleep(5 * time.Second) {
				w.ok(w.d.Read(w.ctx, func(tx *db.Tx) (err error) {
					clean, err = tx.One[int]("SELECT COUNT(*) FROM pg_class WHERE oid = 'post_post'::regclass AND relallvisible > relpages * 0.7")
					return err
				}))
			}
		}
		w.t.Logf("%d posts in %v", count, time.Since(start).Round(time.Second))
		people := func(from, step int) (list []id.ID) {
			for i := range 1000 {
				list = append(list, id.ID(100+from+i*step))
			}
			return list
		}
		for _, c := range []struct {
			name   string
			people []id.ID
		}{
			{"1,000 people who write much", people(0, 1)},
			{"1,000 people of all sorts", people(0, 50)},
			{"1,000 people who write little", people(48999, 1)},
			{"20 people of all sorts", people(0, 2500)[:20]},
			{"the public timeline", nil},
		} {
			w.follows[kim] = c.people
			v, read := w.as(kim), w.Following
			if c.people == nil {
				read = w.Public
			}
			for _, back := range []time.Duration{0, 200 * 24 * time.Hour} {
				var before id.ID
				if back > 0 {
					before = id.At(w.now.Add(-back))
				}
				times := make([]time.Duration, 50)
				posts := 0
				for i := range times {
					at := time.Now()
					page, err := read(w.ctx, v, before)
					w.ok(err)
					times[i] = time.Since(at)
					posts = len(page.Posts)
				}
				slices.Sort(times)
				w.t.Logf("%-32s from %3.0f days back: %2d posts, median %v, p95 %v", c.name, back.Hours()/24, posts, times[25].Round(10*time.Microsecond), times[47].Round(10*time.Microsecond))
			}
		}
	})
}

const sample = "The rank of a matrix is the number of its pivots, and this is why the rank of the product is not larger than the rank of each factor. Does somebody know a proof without coordinates?"
