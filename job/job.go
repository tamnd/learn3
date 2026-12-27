// Package job runs work on a schedule.
//
// The time of the next run is a row in the database. So a restart does not lose it, and a run that was missed while the server was off happens once when the server starts. With more processes on one database, each run happens in one of them.
package job

import (
	"context"
	"embed"
	"fmt"
	"log/slog"
	"runtime/debug"
	"slices"
	"sync"
	"time"

	"github.com/tamnd/learn3/db"
)

//go:embed migrations/*.sql
var files embed.FS

// Migrations has the table of this package.
var Migrations = db.Set{Feature: "job", FS: files}

// Job is work with a schedule.
type Job struct {
	Name  string // stored, so it must not change in a later version
	When  Schedule
	Limit time.Duration // the longest time of a run, 10 minutes when zero
	Run   func(context.Context) error
}

// Schedule returns the next time after a time.
type Schedule func(after time.Time) time.Time

// Every runs a job again and again with the same pause.
func Every(d time.Duration) Schedule {
	return func(after time.Time) time.Time { return after.Add(d) }
}

// Daily runs a job each day at a time of UTC.
func Daily(hour, minute int) Schedule {
	return func(after time.Time) time.Time {
		y, m, d := after.UTC().Date()
		t := time.Date(y, m, d, hour, minute, 0, 0, time.UTC)
		if !t.After(after) {
			t = t.AddDate(0, 0, 1)
		}
		return t
	}
}

const (
	defaultLimit = 10 * time.Minute
	look         = time.Minute // how often a process looks at a time that another process can change
)

// Runner runs jobs.
type Runner struct {
	db   *db.DB
	log  *slog.Logger
	jobs []Job
}

// NewRunner returns a runner with no jobs.
func NewRunner(d *db.DB, log *slog.Logger) *Runner {
	if log == nil {
		log = slog.Default()
	}
	return &Runner{db: d, log: log}
}

// Add adds jobs. Call it before Run.
func (r *Runner) Add(jobs ...Job) error {
	for _, j := range jobs {
		if j.Name == "" || j.When == nil || j.Run == nil {
			return fmt.Errorf("job: %q needs a name, a schedule and a function", j.Name)
		}
		if slices.ContainsFunc(r.jobs, func(o Job) bool { return o.Name == j.Name }) {
			return fmt.Errorf("job: two jobs have the name %s", j.Name)
		}
		if j.Limit <= 0 {
			j.Limit = defaultLimit
		}
		r.jobs = append(r.jobs, j)
	}
	return nil
}

// Run runs the jobs at their times until the context ends. Then it waits for the jobs that still run, and their context has ended too.
func (r *Runner) Run(ctx context.Context) error {
	var wg sync.WaitGroup
	for _, j := range r.jobs {
		wg.Go(func() { r.follow(ctx, j) })
	}
	<-ctx.Done() // also when there is nothing to do
	wg.Wait()
	return ctx.Err()
}

func (r *Runner) follow(ctx context.Context, j Job) {
	for ctx.Err() == nil {
		wait, err := r.step(ctx, j)
		if err != nil && ctx.Err() == nil {
			r.log.Error("job: the table of jobs", "job", j.Name, "err", err)
			wait = look
		}
		select {
		case <-ctx.Done():
		case <-time.After(min(wait, look)):
		}
	}
}

type state struct {
	Next  time.Time
	Until time.Time
	Last  time.Time
	Tries int
}

// step runs the job when its time is here, and returns the wait until the next look.
func (r *Runner) step(ctx context.Context, j Job) (time.Duration, error) {
	now := time.Now()
	var s state
	run := false
	err := r.db.Write(ctx, func(tx *db.Tx) (err error) {
		run = false
		if _, err := tx.Exec("INSERT INTO job (name, next, until, last, tries, error) VALUES (?, ?, 0, 0, 0, '') ON CONFLICT (name) DO NOTHING", j.Name, j.When(now)); err != nil {
			return err
		}
		if s, err = tx.One[state]("SELECT next, until, last, tries FROM job WHERE name = ?", j.Name); err != nil {
			return err
		}
		if s.Next.After(now) || s.Until.After(now) {
			return nil
		}
		run = true
		_, err = tx.Exec("UPDATE job SET until = ? WHERE name = ?", now.Add(j.Limit+time.Minute), j.Name)
		return err
	})
	if err != nil {
		return 0, err
	}
	if !run {
		return max(s.Next.Sub(now), s.Until.Sub(now), time.Millisecond), nil
	}
	jobErr := call(ctx, j)
	if ctx.Err() != nil {
		// The program stops. Leave the time as it is, so that the next process runs the job at once.
		return 0, r.end(context.WithoutCancel(ctx), j.Name, s.Next, s.Last, s.Tries, "")
	}
	end := time.Now()
	next, tries, text := j.When(end), 0, ""
	if jobErr != nil {
		tries, text = s.Tries+1, jobErr.Error()
		if again := end.Add(pause(tries)); again.Before(next) {
			next = again
		}
		r.log.Error("job: failed", "job", j.Name, "try", tries, "next", next, "err", jobErr)
	}
	return max(next.Sub(end), time.Millisecond), r.end(ctx, j.Name, next, end, tries, text)
}

// pause is the wait after an error. The schedule can bring the next run earlier.
func pause(tries int) time.Duration {
	steps := []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour}
	return steps[min(tries, len(steps))-1]
}

func (r *Runner) end(ctx context.Context, name string, next, last time.Time, tries int, text string) error {
	return r.db.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.Exec("UPDATE job SET next = ?, until = 0, last = ?, tries = ?, error = ? WHERE name = ?", next, last, tries, text, name)
		return err
	})
}

func call(ctx context.Context, j Job) (err error) {
	ctx, cancel := context.WithTimeout(ctx, j.Limit)
	defer cancel()
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic: %v\n%s", p, debug.Stack())
		}
	}()
	return j.Run(ctx)
}

// Status is the state of one job, for the page of the host.
type Status struct {
	Name  string
	Next  time.Time
	Last  time.Time // zero when it did not run yet
	Tries int       // failed runs after the last good one
	Error string
}

// Status returns the state of all jobs that ran or wait for their first time.
func (r *Runner) Status(ctx context.Context) (list []Status, err error) {
	err = r.db.Read(ctx, func(tx *db.Tx) (err error) {
		list, err = tx.All[Status]("SELECT name, next, last, tries, error FROM job ORDER BY name")
		return err
	})
	return list, err
}
