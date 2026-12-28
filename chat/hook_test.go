package chat

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

func (w *world) hook(p id.ID, name string) (Hook, string) {
	w.t.Helper()
	h, secret, err := w.NewHook(w.ctx, as(p), talk, name)
	w.ok(err)
	return h, secret
}

func (w *world) post(secret string, d Post) Posted {
	w.t.Helper()
	m, err := w.ByHook(w.ctx, secret, d)
	w.ok(err)
	return m
}

func (w *world) refuses(want errs.Kind, secret string, d Post) error {
	w.t.Helper()
	m, err := w.ByHook(w.ctx, secret, d)
	w.kind(want, err)
	if m != (Posted{}) {
		w.t.Errorf("a refused message is %+v", m)
	}
	return err
}

func TestHook(t *testing.T) {
	each(t, func(w *world) {
		w.in(kim, staff)
		h, secret := w.hook(kim, "  The \n builds ")
		if h.Name != "The builds" || h.By.ID != kim || h.Made.IsZero() || !h.Used.IsZero() || len(secret) < 20 {
			t.Errorf("the webhook is %+v with a secret of %d characters", h, len(secret))
		}
		var events []event.Event
		w.bus.On("test", []string{"message.created"}, func(_ context.Context, e event.Event) error {
			events = append(events, e)
			return nil
		})

		// The message has the name of the webhook, and it calls nobody.
		a := w.post(secret, Post{Text: "Hello @lan, look at **this**", Topic: "Builds", Nonce: "1"})
		m, err := w.Get(w.ctx, as(lan), a.Message)
		w.ok(err)
		if m.Author.Name != "The builds" || !m.Author.Bot || m.Author.Handle != "" || m.Removed || m.Topic != a.Topic || !strings.Contains(m.HTML, "<strong>this</strong>") {
			t.Errorf("the message is %+v", m)
		}
		w.ok(w.bus.Drain(w.ctx))
		if len(events) != 1 || events[0].Actor != h.ID || events[0].Audience != access.In(100) {
			t.Fatalf("the events are %+v", events)
		}
		if d, err := event.Event.Decode[Details](events[0]); err != nil || len(d.Mentions) != 0 || d.Topic != a.Topic {
			t.Errorf("the event has %+v, %v", d, err)
		}
		w.unread(lan, 1)

		// It joins a topic of people, and people answer it.
		if b := w.say(lan, "builds", "Good"); b.Topic != a.Topic {
			t.Error("a person starts a second topic with the same name")
		}
		answer := w.send(lan, Draft{Topic: a.Topic, Text: "Thanks", Reply: a.Message})
		if answer.Reply == nil || answer.Reply.Author.Name != "The builds" {
			t.Errorf("the answer is to %+v", answer.Reply)
		}
		if again := w.post(secret, Post{Text: "Hello @lan, look at **this**", Topic: "Builds", Nonce: "1"}); again != a {
			t.Errorf("the same nonce gives %+v and %+v", a, again)
		}
		if day := w.post(secret, Post{Text: "Without a topic"}); day.Topic == a.Topic {
			t.Error("a message without a topic is not in the one of the day")
		}
		list, err := w.Hooks(w.ctx, as(kim), talk)
		w.ok(err)
		if len(list) != 1 || list[0].ID != h.ID || list[0].By.Handle != "kim" || list[0].Used.IsZero() {
			t.Errorf("the webhooks are %+v", list)
		}

		_ = w.refuses(errs.Conflict, secret, Post{Text: "Another text", Nonce: "1"})
		_ = w.refuses(errs.Invalid, secret, Post{Text: " "})
		err = w.refuses(errs.Invalid, secret, Post{Text: "Hello", Topic: strings.Repeat("a", MaxName+1)})
		if e, ok := errors.AsType[*errs.Error](err); !ok || e.Field != "topic" {
			t.Errorf("the wrong field is in %+v", err)
		}
		_ = w.refuses(errs.NotFound, "", Post{Text: "Hello"})
		_ = w.refuses(errs.NotFound, "wrong", Post{Text: "Hello"})
		var other string
		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) (err error) {
			_, other, err = access.NewLink(tx, 0, ref.Of(ref.Note, h.ID), w.now.AddDate(100, 0, 0))
			return err
		}))
		_ = w.refuses(errs.NotFound, other, Post{Text: "The secret of another thing"})

		// The staff can delete a message of it.
		w.ok(w.Delete(w.ctx, as(kim), a.Message))
	})
}

func TestHookRights(t *testing.T) {
	each(t, func(w *world) {
		w.in(kim, staff)
		h, secret := w.hook(kim, "Builds")
		for p, want := range map[id.ID]errs.Kind{0: errs.SignIn, lan: errs.Denied, thu: errs.NotFound} {
			_, _, err := w.NewHook(w.ctx, as(p), talk, "Mine")
			w.kind(want, err)
			_, err = w.Hooks(w.ctx, as(p), talk)
			w.kind(want, err)
			w.kind(want, w.DeleteHook(w.ctx, as(p), h.ID))
		}
		for _, name := range []string{"", " ", strings.Repeat("a", MaxHook+1), "a\x00b"} {
			_, _, err := w.NewHook(w.ctx, as(kim), talk, name)
			w.kind(errs.Invalid, err)
		}

		// While its maker cannot write, the webhook cannot too, and the program does not hear why.
		w.stop = kim
		_, _, err := w.NewHook(w.ctx, as(kim), talk, "Second")
		w.kind(errs.Denied, err)
		if err := w.refuses(errs.Denied, secret, Post{Text: "Hello"}); strings.Contains(fmt.Sprint(err), "stopped") {
			t.Errorf("the program hears %v", err)
		}
		w.stop = 0

		// It writes after the audience of the channel changed too, because it always has the present one.
		w.post(secret, Post{Text: "Before"})
		w.shift(access.In(talk))
		w.post(secret, Post{Text: "After"})
		w.shift(access.In(100))

		w.ok(w.DeleteHook(w.ctx, as(kim), h.ID))
		_ = w.refuses(errs.NotFound, secret, Post{Text: "Hello"})
		w.kind(errs.NotFound, w.DeleteHook(w.ctx, as(kim), h.ID))
		list, err := w.Hooks(w.ctx, as(kim), talk)
		w.ok(err)
		if len(list) != 0 {
			t.Errorf("the webhooks are %+v", list)
		}
		for i := range MaxHooks {
			w.hook(kim, fmt.Sprint("Number ", i))
		}
		_, _, err = w.NewHook(w.ctx, as(kim), talk, "Too many")
		w.kind(errs.Conflict, err)
	})
}

func TestHookKeep(t *testing.T) {
	each(t, func(w *world) {
		w.in(kim, staff)
		w.in(minh, staff)
		_, secret := w.hook(kim, "Builds")
		ended, _ := w.hook(kim, "Old")
		m := w.post(secret, Post{Text: "Hello", Topic: "Builds"})
		w.ok(w.DeleteHook(w.ctx, as(kim), ended.ID))

		var buf bytes.Buffer
		z := archive.New(&buf)
		w.ok(w.Export(w.ctx, kim, z.Folder("chat")))
		w.ok(z.Close("Test"))
		if text := unzip(t, buf.Bytes(), "chat/webhooks.json"); !strings.Contains(text, "Builds") || strings.Contains(text, secret) {
			t.Errorf("the export has %s", text)
		}
		if text := unzip(t, buf.Bytes(), "chat/messages.json"); strings.Contains(text, "Hello") {
			t.Error("the messages of the webhook are the ones of the person")
		}

		// The webhook belongs to the channel and not to the person.
		w.gone[kim] = true
		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error {
			if err := access.EraseLinks(tx, kim); err != nil {
				return err
			}
			return w.Erase(tx, kim)
		}))
		w.post(secret, Post{Text: "Still here", Topic: "Builds"})
		list, err := w.Hooks(w.ctx, as(minh), talk)
		w.ok(err)
		if len(list) != 1 || list[0].By.ID != 0 {
			t.Errorf("the webhooks are %+v", list)
		}
		w.reads(minh, m.Topic, ": Hello, : Still here")

		// It stops with the channel, before the messages are deleted.
		w.shift(access.Audience{})
		_ = w.refuses(errs.NotFound, secret, Post{Text: "Hello"})
		w.ok(w.bus.Drain(w.ctx))
		w.ok(w.d.Read(w.ctx, func(tx *db.Tx) error {
			n, err := tx.One[int]("SELECT (SELECT COUNT(*) FROM chat_hook) + (SELECT COUNT(*) FROM access_link)")
			if n != 0 {
				t.Errorf("%d rows of the webhooks are left", n)
			}
			return err
		}))
	})
}
