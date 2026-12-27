package job_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/job"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func start(t *testing.T, d *db.DB, jobs ...job.Job) (r *job.Runner, stop func()) {
	t.Helper()
	r = job.NewRunner(d, quiet)
	if err := r.Add(jobs...); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { _ = r.Run(ctx); close(done) }()
	return r, func() { cancel(); <-done }
}

func TestSchedules(t *testing.T) {
	at := func(d, h, m int) time.Time { return time.Date(2026, 12, d, h, m, 0, 0, time.UTC) }
	for _, c := range []struct {
		s           job.Schedule
		after, want time.Time
	}{
		{job.Every(time.Hour), at(1, 2, 30), at(1, 3, 30)},
		{job.Daily(3, 0), at(1, 2, 30), at(1, 3, 0)},
		{job.Daily(3, 0), at(1, 3, 0), at(2, 3, 0)},
		{job.Daily(3, 0), at(31, 4, 0), time.Date(2027, 1, 1, 3, 0, 0, 0, time.UTC)},
		{job.Daily(3, 0), at(2, 4, 0).In(time.FixedZone("", 7*3600)), at(3, 3, 0)},
	} {
		if got := c.s(c.after); !got.Equal(c.want) {
			t.Errorf("after %v: %v, want %v", c.after, got, c.want)
		}
	}
}

func TestRestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := dbtest.SQLite(t, job.Migrations)
		var runs []time.Time
		j := job.Job{Name: "j", When: job.Every(time.Hour), Run: func(context.Context) error { runs = append(runs, time.Now()); return nil }}
		begin := time.Now()

		_, stop := start(t, d, j)
		time.Sleep(90 * time.Minute)
		stop()
		if len(runs) != 1 || runs[0].Sub(begin) < time.Hour || runs[0].Sub(begin) > time.Hour+time.Second {
			t.Fatalf("runs = %v, want one after an hour", runs)
		}
		time.Sleep(20 * time.Minute) // the server is off before the next time
		_, stop = start(t, d, j)
		time.Sleep(15 * time.Minute)
		stop()
		if len(runs) != 2 || runs[1].Sub(begin) > 2*time.Hour+time.Second {
			t.Fatalf("runs = %v, want the second after two hours", runs)
		}
		time.Sleep(10 * time.Hour) // the server is off for many runs
		r, stop := start(t, d, j)
		time.Sleep(time.Minute)
		stop()
		if len(runs) != 3 {
			t.Errorf("%d runs, want one run for all that were missed", len(runs))
		}
		st, err := r.Status(t.Context())
		if err != nil || len(st) != 1 || st[0].Tries != 0 || !st[0].Last.Equal(runs[2]) || !st[0].Next.Equal(runs[2].Add(time.Hour)) {
			t.Errorf("Status = %+v, %v", st, err)
		}
	})
}

func TestErrors(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := dbtest.SQLite(t, job.Migrations)
		var runs []time.Time
		r, stop := start(t, d, job.Job{Name: "j", When: job.Daily(3, 0), Limit: time.Minute, Run: func(ctx context.Context) error {
			runs = append(runs, time.Now())
			switch len(runs) {
			case 1:
				return errors.New("no")
			case 2:
				panic("a fault")
			case 3:
				<-ctx.Done() // too slow
				return ctx.Err()
			}
			return nil
		}})
		time.Sleep(4 * time.Hour) // the clock of synctest starts at midnight
		st, err := r.Status(t.Context())
		stop()
		if err != nil || len(st) != 1 || st[0].Tries != 0 || st[0].Error != "" {
			t.Errorf("Status = %+v, %v", st, err)
		}
		if len(runs) != 4 {
			t.Fatalf("%d runs, want 4", len(runs))
		}
		for i, want := range []time.Duration{time.Minute, 5 * time.Minute, 31 * time.Minute} {
			if got := runs[i+1].Sub(runs[i]); got < want || got > want+time.Second {
				t.Errorf("wait %d is %v, want %v", i+1, got, want)
			}
		}
	})
}

// Three runners, as in three processes. Each run happens in one of them.
func TestOneProcessRuns(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		var runs, now atomic.Int64
		j := job.Job{Name: "j", When: job.Every(50 * time.Millisecond), Run: func(context.Context) error {
			if now.Add(1) != 1 {
				t.Error("two runs at one time")
			}
			time.Sleep(20 * time.Millisecond)
			now.Add(-1)
			runs.Add(1)
			return nil
		}}
		var stops []func()
		for range 3 {
			_, stop := start(t, d, j)
			stops = append(stops, stop)
		}
		for i := 0; runs.Load() < 5 && i < 2000; i++ {
			time.Sleep(10 * time.Millisecond)
		}
		var wg sync.WaitGroup
		for _, s := range stops {
			wg.Go(s)
		}
		wg.Wait()
		if n := runs.Load(); n < 5 {
			t.Errorf("%d runs in 20 seconds, want 5", n)
		}
	}, job.Migrations)
}

func TestAdd(t *testing.T) {
	r := job.NewRunner(nil, nil)
	ok := job.Job{Name: "a", When: job.Every(1), Run: func(context.Context) error { return nil }}
	if err := r.Add(ok); err != nil {
		t.Error(err)
	}
	if r.Add(ok) == nil || r.Add(job.Job{Name: "b"}) == nil {
		t.Error("a wrong job gives no error")
	}
}
