// Package once keeps the first answer of a request for one day, so that a program can send the same request again and nothing happens two times.
//
// The package httpx uses it for the header Idempotency-Key. The name of a request is the key that the program made, and it belongs to one person.
package once

import (
	"bytes"
	"context"
	"embed"
	"time"

	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/job"
)

//go:embed migrations/*.sql
var files embed.FS

// Migrations has the table of answers.
var Migrations = db.Set{Feature: "once", FS: files}

// Keep is how long an answer stays.
const Keep = 24 * time.Hour

// Answers keeps the answers in the database, so all processes on the same database know them.
type Answers struct{ DB *db.DB }

type row struct {
	Print  []byte
	Answer []byte
	Done   bool
}

// Start says that the work of a request starts now. The print stands for the content of the request.
//
// It returns the first answer and true when the request has one. While the first request has no answer, a second one gets a conflict. This is also so after the server stopped in the middle, because then nobody knows whether the work is done.
func (a Answers) Start(ctx context.Context, person id.ID, name string, print []byte) (answer []byte, done bool, err error) {
	err = a.DB.Write(ctx, func(tx *db.Tx) error {
		answer, done = nil, false
		now := time.Now()
		if _, err := tx.Exec("DELETE FROM once_answer WHERE person = ? AND name = ? AND at <= ?", person, name, now.Add(-Keep)); err != nil {
			return err
		}
		n, err := tx.Exec("INSERT INTO once_answer (person, name, print, at) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING", person, name, print, now)
		if err != nil || n > 0 {
			return err
		}
		r, err := tx.One[row]("SELECT print, answer, answer IS NOT NULL AS done FROM once_answer WHERE person = ? AND name = ?", person, name)
		switch {
		case err != nil:
			return err
		case !bytes.Equal(r.Print, print):
			return errs.New(errs.Invalid, "this Idempotency-Key belongs to another request, so make a new one")
		case !r.Done:
			return errs.New(errs.Conflict, "the first request with this Idempotency-Key has no answer yet. Wait, or look whether it did its work")
		}
		answer, done = r.Answer, true
		return nil
	})
	return answer, done, err
}

// Finish keeps the answer.
func (a Answers) Finish(ctx context.Context, person id.ID, name string, answer []byte) error {
	return a.DB.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.Exec("UPDATE once_answer SET answer = ? WHERE person = ? AND name = ?", answer, person, name)
		return err
	})
}

// Forget is for a request that did nothing, so the same name can try again.
func (a Answers) Forget(ctx context.Context, person id.ID, name string) error {
	return a.DB.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.Exec("DELETE FROM once_answer WHERE person = ? AND name = ? AND answer IS NULL", person, name)
		return err
	})
}

// Clean returns the job that deletes old answers.
func (a Answers) Clean() job.Job {
	return job.Job{Name: "once.clean", When: job.Every(time.Hour), Run: func(ctx context.Context) error {
		return a.DB.Write(ctx, func(tx *db.Tx) error {
			_, err := tx.Exec("DELETE FROM once_answer WHERE at <= ?", time.Now().Add(-Keep))
			return err
		})
	}}
}

// Erase deletes all answers for a person.
func Erase(tx *db.Tx, person id.ID) error {
	_, err := tx.Exec("DELETE FROM once_answer WHERE person = ?", person)
	return err
}
