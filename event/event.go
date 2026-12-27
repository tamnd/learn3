// Package event tells features what happened in other features.
//
// An event is a row that Append writes in the same transaction as the change. After the commit, each reader gets it at least once, one event at a time and in order.
//
// An event has no text of a person in it. A reader that needs the text loads the object.
package event

import (
	"embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"strings"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

//go:embed migrations/*.sql
var files embed.FS

// Migrations has the tables of this package.
var Migrations = db.Set{Feature: "event", FS: files}

// Event says that something happened.
type Event struct {
	Seq    int64
	Kind   string    // "note.created"
	Actor  id.ID     // who did it
	Object ref.Ref   // to what
	About  []ref.Ref `db:"-"` // what the object points to
	Author id.ID     // whose object it is, with Audience for the access filter
	access.Audience
	At   time.Time
	Data jsontext.Value `db:"-"` // details, in a type of the feature that wrote it
}

// Decode reads the details.
func (e Event) Decode[T any]() (T, error) {
	var v T
	if len(e.Data) == 0 {
		return v, nil
	}
	err := json.Unmarshal(e.Data, &v)
	return v, err
}

const topic = "event"

// Append writes an event. The value details can be nil, and becomes JSON. A zero time becomes the time now.
func Append(tx *db.Tx, e Event, details any) error {
	if e.Kind == "" {
		return fmt.Errorf("event: the kind is empty")
	}
	var data []byte
	if details != nil {
		var err error
		if data, err = json.Marshal(details); err != nil {
			return fmt.Errorf("event: %s: %w", e.Kind, err)
		}
	}
	if e.At.IsZero() {
		e.At = time.Now()
	}
	about := make([]string, len(e.About))
	for i, r := range e.About {
		about[i] = r.String()
	}
	_, err := tx.Exec("INSERT INTO event (kind, actor, object, about, author, aud, aud_id, at, data) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
		e.Kind, e.Actor, e.Object, strings.Join(about, " "), e.Author, e.Level, e.Space, e.At, string(data))
	if err != nil {
		return err
	}
	tx.After(func() { tx.DB().Notify(topic) })
	return nil
}

const columns = "xid, seq, kind, actor, object, about, author, aud, aud_id, at, data"

type row struct {
	XID int64 `db:"xid"`
	Event
	AboutText string `db:"about"`
	DataText  string `db:"data"`
}

func (r row) event() (Event, error) {
	e := r.Event
	for s := range strings.FieldsSeq(r.AboutText) {
		v, err := ref.Parse(s)
		if err != nil {
			return e, err
		}
		e.About = append(e.About, v)
	}
	e.Data = jsontext.Value(r.DataText)
	return e, nil
}
