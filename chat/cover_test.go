package chat

import (
	"archive/zip"
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// covers returns a message as one viewer sees it, as "1.2 covered" or "1.2 open".
func (w *world) covers(p, message id.ID, want string) Message {
	w.t.Helper()
	m, err := w.Get(w.ctx, as(p), message)
	w.ok(err)
	got := ""
	if m.Card != nil {
		got = m.Card.Title
	}
	if m.Covered {
		got += " covered"
	} else {
		got += " open"
	}
	if got != want || m.Text == "" {
		w.t.Fatalf("%s sees the message %q with the text %q, want %q", handles[p], got, m.Text, want)
	}
	return m
}

// export returns the files in the archive of a person.
func (w *world) export(p id.ID) map[string]string {
	w.t.Helper()
	var buf bytes.Buffer
	z := archive.New(&buf)
	w.ok(w.Export(w.ctx, p, z.Folder("chat")))
	w.ok(z.Close("Test"))
	r, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	w.ok(err)
	out := map[string]string{}
	for _, f := range r.File {
		in, err := f.Open()
		w.ok(err)
		text, err := io.ReadAll(in)
		w.ok(err)
		w.ok(in.Close())
		out[strings.TrimPrefix(f.Name, "chat/")] = string(text)
	}
	return out
}

func TestCover(t *testing.T) {
	each(t, func(w *world) {
		room := func(p id.ID, section ref.Ref, reply id.ID, text string) Message {
			t.Helper()
			return w.send(p, Draft{About: lines1, Section: section, Reply: reply, Text: text})
		}
		free := room(kim, ref.Ref{}, 0, "Who is free on Friday?")
		a := room(kim, lines2, 0, "They meet in one point")
		w.covers(lan, free.ID, " open")
		w.covers(kim, a.ID, "1.2 open") // the own message
		w.covers(lan, a.ID, "1.2 covered")
		w.read[minh] = []ref.Ref{lines2}
		w.covers(minh, a.ID, "1.2 open")
		w.places[[2]id.ID{talk, 0}] = Place{ID: talk, Rights: Rights{Read: true, History: true}}
		w.covers(0, a.ID, "1.2 open") // a visitor has no sections

		// The list of topics, an answer and a card do not say what is below the cover.
		if x, err := w.Topic(w.ctx, as(lan), a.Topic); err != nil || !x.Last.Covered || x.Last.Text != "" || x.Last.Author.Handle != "kim" || x.Last.Card.Title != "1.2" {
			t.Errorf("the topic is %+v, %v", x.Last, err)
		}
		r := ref.Of(ref.Message, a.ID)
		for p, want := range map[id.ID]string{lan: "1.2", minh: "They meet in one point"} {
			if cards, err := w.Resolve(w.ctx, as(p), []ref.Ref{r}); err != nil || cards[r].Title != want {
				t.Errorf("the card for %s is %+v, %v", handles[p], cards[r], err)
			}
		}

		// An answer is about the same section, or about the one that it names.
		b := room(minh, ref.Ref{}, a.ID, "Only when they are not parallel")
		if b.Section != lines2 || b.Reply.Text != "They meet in one point" {
			t.Errorf("the answer is %+v", b)
		}
		if b = w.covers(lan, b.ID, "1.2 covered"); !b.Reply.Covered || b.Reply.Text != "" {
			t.Errorf("the answer is to %+v", b.Reply)
		}
		w.covers(lan, room(minh, lines1, a.ID, "See 1.1").ID, "1.1 covered")
		w.covers(lan, room(minh, ref.Ref{}, free.ID, "I am").ID, " open")

		// After the section, or after the switch, the text is there. The switch is for one channel.
		if yes, err := w.Covers(w.ctx, as(lan), talk); err != nil || !yes {
			t.Errorf("the cover is %v, %v", yes, err)
		}
		w.ok(w.Cover(w.ctx, as(lan), talk, false))
		w.ok(w.Cover(w.ctx, as(lan), talk, false))
		w.covers(lan, a.ID, "1.2 open")
		far, err := w.Send(w.ctx, as(kim), other, Draft{Name: "Far", Section: lines2, Text: "Elsewhere"})
		w.ok(err)
		w.covers(lan, far.ID, "1.2 covered")
		if yes, err := w.Covers(w.ctx, as(lan), talk); err != nil || yes {
			t.Errorf("the cover is %v, %v after the switch", yes, err)
		}
		files := w.export(lan)
		if !strings.Contains(files["chat-settings.json"], `"uncovered"`) || !strings.Contains(files["chat-settings.json"], `"shown": true`) {
			t.Errorf("the archive has the settings %s", files["chat-settings.json"])
		}
		if files := w.export(kim); !strings.Contains(files["messages.json"], "section:math/1.2") || files["chat-settings.json"] != "" {
			t.Errorf("the archive has the files %v", files)
		}
		w.ok(w.Cover(w.ctx, as(lan), talk, true))
		w.covers(lan, a.ID, "1.2 covered")
		w.read[lan] = []ref.Ref{lines2}
		w.covers(lan, a.ID, "1.2 open")

		w.fails(errs.Invalid, kim, Draft{Text: "x", Section: exercise})
		w.fails(errs.Invalid, kim, Draft{Text: "x", Section: ref.Ref{Kind: ref.Section, Key: "math/9.9"}})
		w.kind(errs.SignIn, w.Cover(w.ctx, access.Viewer{}, talk, false))
		w.kind(errs.NotFound, w.Cover(w.ctx, as(thu), talk, false))
	})
}

// The room of a chapter is the topic about its first section.
func TestOn(t *testing.T) {
	each(t, func(w *world) {
		_, err := w.On(w.ctx, as(kim), talk, lines1)
		w.kind(errs.NotFound, err)
		m := w.send(kim, Draft{About: lines1, Text: "Hello"})
		if x, err := w.On(w.ctx, as(lan), talk, lines1); err != nil || x.ID != m.Topic || x.Unread != 1 {
			t.Errorf("the room is %+v, %v", x, err)
		}
		_, err = w.On(w.ctx, as(lan), other, lines1)
		w.kind(errs.NotFound, err)
		_, err = w.On(w.ctx, as(thu), talk, lines1)
		w.kind(errs.NotFound, err)
	})
}

// A space that goes away, and a person who goes away, take the switch with them.
func TestCoverGoes(t *testing.T) {
	each(t, func(w *world) {
		m := w.send(kim, Draft{About: lines1, Section: lines2, Text: "Hello"})
		w.send(lan, Draft{About: lines1, Reply: m.ID, Text: "Hi"})
		w.ok(w.Cover(w.ctx, as(lan), talk, false))
		w.ok(w.Cover(w.ctx, as(minh), talk, false))
		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Erase(tx, lan) }))
		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Erase(tx, kim) }))
		count := func(what string) (n int) {
			w.ok(w.d.Read(w.ctx, func(tx *db.Tx) (err error) {
				n, err = tx.One[int]("SELECT COUNT(*) FROM " + what)
				return err
			}))
			return n
		}
		if n := count("chat_open"); n != 1 {
			t.Errorf("%d rows are left after the first person", n)
		}
		if n := count("chat_message WHERE section <> ''"); n != 0 {
			t.Errorf("%d messages without an author have a section", n)
		}
		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Shift(tx, talk, access.Audience{}) }))
		w.ok(w.bus.Drain(w.ctx))
		if n := count("chat_open"); n != 0 {
			t.Errorf("%d rows are left after the channel", n)
		}
	})
}
