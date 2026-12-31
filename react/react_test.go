package react

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

const (
	kim id.ID = 1 + iota
	lan
	minh
)

// Kim wrote the question and the post, and Lan wrote the answer. Nobody but Kim can see the secret. The tag has no author.
var (
	question = ref.Of(ref.Thread, 100)
	reply    = ref.Of(ref.Comment, 101)
	secret   = ref.Of(ref.Note, 102)
	told     = ref.Of(ref.Post, 103)
	tag      = ref.Ref{Kind: ref.Tag, Key: "groups"}
)

type world struct {
	*Service
	t      *testing.T
	ctx    context.Context
	d      *db.DB
	hidden []id.ID // for everybody
	gone   []id.ID
}

func (w *world) People(_ context.Context, ids []id.ID) (map[id.ID]access.Person, error) {
	out := map[id.ID]access.Person{}
	for _, i := range ids {
		if !slices.Contains(w.gone, i) {
			out[i] = access.Person{ID: i, Handle: []string{"", "kim", "lan", "minh"}[i]}
		}
	}
	return out, nil
}

func (w *world) Handles(context.Context, []string) (map[string]id.ID, error) { return nil, nil }

func (w *world) Hidden(context.Context, id.ID) ([]id.ID, error) { return w.hidden, nil }

func (w *world) Blocks(context.Context, id.ID, id.ID) (bool, error) { return false, nil }

func each(t *testing.T, fn func(w *world)) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		w := &world{t: t, d: d, ctx: t.Context()}
		s, err := New(d, Options{People: w, Cards: func(ctx context.Context, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
			all := map[ref.Ref]ref.Card{question: {Author: kim}, reply: {Author: lan, Helps: true}, told: {Author: kim}, tag: {Title: "groups"}}
			if access.From(ctx).User == kim {
				all[secret] = ref.Card{Author: kim}
			}
			out := map[ref.Ref]ref.Card{}
			for _, r := range refs {
				if c, ok := all[r]; ok {
					out[r] = c
				}
			}
			return out, nil
		}})
		if err != nil {
			t.Fatal(err)
		}
		w.Service = s
		fn(w)
	}, event.Migrations, db.Set{Feature: "react", FS: (*Service)(nil).Migrations()})
}

func (w *world) ok(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) kind(want errs.Kind, err error) {
	w.t.Helper()
	if e, ok := errors.AsType[*errs.Error](err); !ok || e.Kind != want {
		w.t.Fatalf("the error is %v, want the kind %v", err, want)
	}
}

func as(p id.ID) access.Viewer { return access.Viewer{User: p} }

// has checks the reactions to a thing for a viewer. An own one has a star.
func (w *world) has(p id.ID, object ref.Ref, want string) {
	w.t.Helper()
	all, err := w.Counts(w.ctx, as(p), object, tag)
	w.ok(err)
	var got []string
	for _, c := range all[object] {
		mine := ""
		if c.Mine {
			mine = "*"
		}
		got = append(got, fmt.Sprintf("%s%d%s", c.What, c.N, mine))
	}
	if s := strings.Join(got, " "); s != want {
		w.t.Fatalf("the reactions are %q, want %q", s, want)
	}
}

func (w *world) who(p id.ID, object ref.Ref, want string) {
	w.t.Helper()
	list, err := w.Who(w.ctx, as(p), object)
	w.ok(err)
	var got []string
	for _, p := range list {
		got = append(got, p.Person.Handle+" "+strings.Join(p.What, ""))
	}
	if s := strings.Join(got, ", "); s != want {
		w.t.Fatalf("the people are %q, want %q", s, want)
	}
}

func TestReact(t *testing.T) {
	each(t, func(w *world) {
		w.ok(w.Add(w.ctx, as(lan), question, "🎉"))
		w.ok(w.Add(w.ctx, as(lan), question, "👍"))
		w.ok(w.Add(w.ctx, as(lan), question, "👍")) // a second time changes nothing
		w.ok(w.Add(w.ctx, as(kim), question, "👍")) // an emoji on your own text is fine
		w.has(lan, question, "👍2* 🎉1*")
		w.has(minh, question, "👍2 🎉1")
		w.has(0, question, "👍2 🎉1")

		w.ok(w.Remove(w.ctx, as(lan), question, "👍"))
		w.ok(w.Remove(w.ctx, as(lan), question, "👍"))
		w.ok(w.Remove(w.ctx, as(minh), question, "🎉"))
		w.has(lan, question, "👍1 🎉1*")
		w.ok(w.Remove(w.ctx, as(lan), question, "🎉"))
		w.has(lan, question, "👍1")

		w.kind(errs.SignIn, w.Add(w.ctx, as(0), question, "👍"))
		w.kind(errs.SignIn, w.Remove(w.ctx, as(0), question, "👍"))
		w.kind(errs.Invalid, w.Add(w.ctx, as(lan), question, "🍕"))
		w.kind(errs.Invalid, w.Add(w.ctx, as(lan), question, ""))
		w.kind(errs.NotFound, w.Add(w.ctx, as(lan), secret, "👍"))
		w.kind(errs.NotFound, w.Add(w.ctx, as(lan), tag, "👍"))
	})
}

// A site can change its set. The old reactions stay, at the end, and a person can still take them back.
func TestSet(t *testing.T) {
	each(t, func(w *world) {
		w.ok(w.Add(w.ctx, as(lan), question, "👍"))
		w.opt.Emoji = []string{"🧮", "🎯"}
		w.ok(w.Add(w.ctx, as(lan), question, "🎯"))
		w.ok(w.Add(w.ctx, as(kim), question, "🧮"))
		w.has(lan, question, "🧮1 🎯1* 👍1*")
		w.kind(errs.Invalid, w.Add(w.ctx, as(kim), question, "👍"))
		w.ok(w.Remove(w.ctx, as(lan), question, "👍"))
		w.has(lan, question, "🧮1 🎯1*")
	})
}

func TestHelped(t *testing.T) {
	each(t, func(w *world) {
		w.kind(errs.Invalid, w.Add(w.ctx, as(lan), question, Helped)) // it is not an answer
		w.kind(errs.Denied, w.Add(w.ctx, as(lan), reply, Helped))     // Lan wrote it
		w.ok(w.Add(w.ctx, as(kim), reply, "👍"))
		w.ok(w.Add(w.ctx, as(kim), reply, Helped))
		w.ok(w.Add(w.ctx, as(minh), reply, Helped))
		w.has(0, reply, "helped2 👍1")

		// Everybody sees the number, and only the author sees the people.
		w.who(lan, reply, "minh helped, kim helped👍")
		w.who(minh, reply, "kim 👍")
		w.who(0, reply, "kim 👍")
	})
}

func TestWellDone(t *testing.T) {
	each(t, func(w *world) {
		w.kind(errs.Invalid, w.Add(w.ctx, as(kim), reply, Well)) // an answer has another mark
		w.kind(errs.Invalid, w.Add(w.ctx, as(lan), question, Well))
		w.kind(errs.Denied, w.Add(w.ctx, as(kim), told, Well)) // Kim wrote it
		w.ok(w.Add(w.ctx, as(lan), told, "👍"))
		w.ok(w.Add(w.ctx, as(lan), told, Well))
		w.ok(w.Add(w.ctx, as(minh), told, Well))
		w.has(lan, told, "well2* 👍1*")

		// Everybody sees who said it.
		w.who(0, told, "minh well, lan well👍")
	})
}

func TestWho(t *testing.T) {
	each(t, func(w *world) {
		w.ok(w.Add(w.ctx, as(minh), question, "🎉"))
		w.ok(w.Add(w.ctx, as(lan), question, "👍"))
		w.ok(w.Add(w.ctx, as(minh), question, "👍"))
		w.who(kim, question, "minh 👍🎉, lan 👍")
		w.hidden = []id.ID{minh}
		w.who(kim, question, "lan 👍")
		w.who(0, question, "minh 👍🎉, lan 👍")
		w.gone = []id.ID{lan}
		w.who(kim, question, "")
		_, err := w.Who(w.ctx, as(lan), secret)
		w.kind(errs.NotFound, err)
	})
}

func TestEvents(t *testing.T) {
	each(t, func(w *world) {
		var got []string
		bus := event.NewBus(w.d, nil)
		bus.On("test", []string{"react.added"}, func(_ context.Context, e event.Event) error {
			d, err := e.Decode[Details]()
			got = append(got, fmt.Sprintf("%t %t %t %t %s", e.Actor == lan, e.Author == kim, e.Object == question, e.Level == access.Private, d.What))
			return err
		})
		w.Subscribe(bus)
		w.ok(w.Add(w.ctx, as(lan), question, "👍"))
		w.ok(w.Add(w.ctx, as(lan), question, "👍"))
		w.ok(w.Add(w.ctx, as(kim), reply, "👍"))
		w.ok(bus.Drain(w.ctx))
		if len(got) != 2 || got[0] != "true true true true 👍" {
			t.Errorf("the events are %q", got)
		}
		w.has(lan, question, "👍1*")

		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error {
			return event.Append(tx, event.Event{Kind: "thread.deleted", Actor: kim, Object: question}, nil)
		}))
		w.ok(bus.Drain(w.ctx))
		w.has(lan, question, "")
		w.who(lan, question, "")
		w.has(lan, reply, "👍1")
	})
}

func TestExportAndErase(t *testing.T) {
	each(t, func(w *world) {
		w.ok(w.Add(w.ctx, as(kim), question, "👍"))
		w.ok(w.Add(w.ctx, as(lan), question, "👍"))
		w.ok(w.Add(w.ctx, as(minh), question, "🎉"))
		w.ok(w.Add(w.ctx, as(kim), reply, Helped))
		w.ok(w.Add(w.ctx, as(minh), reply, Helped))

		var buf bytes.Buffer
		z := archive.New(&buf)
		w.ok(w.Export(w.ctx, lan, z.Folder("react")))
		w.ok(z.Close("Test"))
		zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
		w.ok(err)
		f, err := zr.Open("react/reactions.json")
		w.ok(err)
		out, err := io.ReadAll(f)
		w.ok(err)
		if s := string(out); strings.Count(s, `"object"`) != 1 || !strings.Contains(s, question.String()) || !strings.Contains(s, "👍") {
			t.Errorf("the export is %s", s)
		}

		// Lan leaves: the answer of Lan has no reactions any more, and the question loses one.
		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Erase(tx, lan) }))
		w.has(kim, question, "👍1* 🎉1")
		w.has(kim, reply, "")
		w.who(kim, question, "minh 🎉, kim 👍")
	})
}
