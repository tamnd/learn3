package event_test

import (
	"context"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

var msg = db.Set{Feature: "msg", FS: fstest.MapFS{"0001_msg.sql": {Data: []byte(`CREATE TABLE msg (id {{id}}, topic {{int}} NOT NULL, author {{int}} NOT NULL, body TEXT NOT NULL) {{strict}};
CREATE INDEX msg_topic ON msg (topic, id);`)}}}

// One small write is a chat message with its event, and a reader gets the events. In "full" 32 callers write as fast as they can. In "steady" 1,000 writes come in each second, and the time of a write counts from the moment it came in.
func BenchmarkWrite(b *testing.B) {
	for _, c := range []struct {
		name string
		rate int
	}{{"full", 0}, {"steady", 1000}} {
		b.Run("sqlite/"+c.name, func(b *testing.B) { write(b, dbtest.SQLite(b, event.Migrations, msg), c.rate) })
		b.Run("postgres/"+c.name, func(b *testing.B) { write(b, dbtest.Postgres(b, event.Migrations, msg), c.rate) })
	}
}

func write(b *testing.B, d *db.DB, rate int) {
	ids, err := id.NewSource(0, nil)
	if err != nil {
		b.Fatal(err)
	}
	ctx, cancel := context.WithCancel(b.Context())
	bus := event.NewBus(d, quiet)
	bus.On("reader", nil, func(context.Context, event.Event) error { return nil })
	var wg sync.WaitGroup
	wg.Go(func() { _ = bus.Run(ctx) })
	defer wg.Wait()
	defer cancel()

	one := func() error {
		i := ids.Next()
		return d.Write(b.Context(), func(tx *db.Tx) error {
			if _, err := tx.Exec("INSERT INTO msg (id, topic, author, body) VALUES (?, ?, ?, ?)", i, i%1000, i%100, "The rank of a matrix is the size of its image."); err != nil {
				return err
			}
			return event.Append(tx, event.Event{Kind: "message.created", Actor: i % 100, Object: ref.Of(ref.Message, i), Author: i % 100, Audience: access.In(7)}, nil)
		})
	}
	all := make([]time.Duration, b.N)
	var next atomic.Int64
	b.ResetTimer()
	begin := time.Now()
	var writers sync.WaitGroup
	callers := 32
	if rate > 0 {
		callers = 256
	}
	for range callers {
		writers.Go(func() {
			for {
				n := int(next.Add(1)) - 1
				if n >= b.N {
					return
				}
				start := time.Now()
				if rate > 0 {
					start = begin.Add(time.Duration(n) * time.Second / time.Duration(rate))
					time.Sleep(time.Until(start))
				}
				if err := one(); err != nil {
					b.Error(err)
					return
				}
				all[n] = time.Since(start)
			}
		})
	}
	writers.Wait()
	b.StopTimer()
	slices.Sort(all)
	ms := func(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }
	b.ReportMetric(0, "ns/op")
	b.ReportMetric(float64(len(all))/b.Elapsed().Seconds(), "writes/s")
	b.ReportMetric(ms(all[len(all)/2]), "p50-ms")
	b.ReportMetric(ms(all[len(all)*95/100]), "p95-ms")
	b.ReportMetric(ms(all[len(all)*99/100]), "p99-ms")
}
