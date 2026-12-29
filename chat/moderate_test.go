package chat

import (
	"testing"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// hold hides a message or shows it again, as a moderator of the site does.
func (w *world) hold(m id.ID, hide bool) {
	w.t.Helper()
	w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Hide(tx, ref.Of(ref.Message, m), hide) }))
}

func (w *world) see(p id.ID, m id.ID, want string, held bool) Message {
	w.t.Helper()
	got, err := w.Get(w.ctx, as(p), m)
	w.ok(err)
	if got.Text != want || got.Held != held || got.There() != (want != "") || (got.HTML == "") != (want == "") || (got.Author.ID == 0) != (want == "") {
		w.t.Fatalf("%s sees %+v, want the text %q", handles[p], got, want)
	}
	return got
}

// TestModerate hides a message that somebody reported, shows it again and removes it.
func TestModerate(t *testing.T) {
	each(t, func(w *world) {
		a := w.say(lan, "Lines", "Buy my *watches*")
		b := w.send(minh, Draft{Topic: a.Topic, Text: "Please stop", Reply: a.ID})
		w.edit(lan, a, "Buy my **new** watches")
		object := ref.Of(ref.Message, a.ID)

		card, text, err := w.Copy(w.ctx, object)
		w.ok(err)
		if card.Ref != object || card.Title != "Buy my new watches" || card.Author != lan || card.URL != MessageURL(a.ID) || text != "Buy my **new** watches" {
			t.Errorf("the copy is %+v with the text %q", card, text)
		}
		for _, x := range []ref.Ref{ref.Of(ref.Message, 7), ref.Of(ref.Post, a.ID), {Kind: ref.Message, Key: "x"}} {
			_, _, err := w.Copy(w.ctx, x)
			w.kind(errs.NotFound, err)
		}

		// Only its author sees the text then, and the answer stays.
		w.unread(kim, 2)
		w.hold(a.ID, true)
		w.hold(a.ID, true)
		w.see(kim, a.ID, "", true)
		w.see(lan, a.ID, "Buy my **new** watches", true)
		if m := w.see(minh, b.ID, "Please stop", false); m.Reply == nil || !m.Reply.Held || m.Reply.Text != "" || m.Reply.Author.ID != 0 {
			t.Errorf("the answer shows %+v above it", m.Reply)
		}
		if m := w.see(lan, b.ID, "Please stop", false); m.Reply == nil || !m.Reply.Held || m.Reply.Text == "" {
			t.Errorf("the author sees %+v above the answer", m.Reply)
		}
		w.unread(kim, 1)
		_, err = w.Versions(w.ctx, as(kim), a.ID)
		w.kind(errs.NotFound, err)
		if list, err := w.Versions(w.ctx, as(lan), a.ID); err != nil || len(list) != 2 {
			t.Errorf("the author sees %d texts, %v", len(list), err)
		}
		for p, want := range map[id.ID]int{kim: 0, lan: 1} {
			cards, err := w.Resolve(w.ctx, as(p), []ref.Ref{object})
			w.ok(err)
			shorts, err := w.Shorts(w.ctx, as(p), 80, a.ID)
			w.ok(err)
			if len(cards) != want || len(shorts) != want {
				t.Errorf("%s sees %d cards and %d beginnings, want %d", handles[p], len(cards), len(shorts), want)
			}
		}
		w.fails(errs.Invalid, kim, Draft{Topic: a.Topic, Text: "Why?", Reply: a.ID})

		// A new text of the author does not bring it back, and the moderators read the new text.
		m, err := w.Get(w.ctx, as(lan), a.ID)
		w.ok(err)
		w.edit(lan, m, "Buy my clocks")
		w.see(kim, a.ID, "", true)
		if _, text, err := w.Copy(w.ctx, object); err != nil || text != "Buy my clocks" {
			t.Errorf("the copy has the text %q, %v", text, err)
		}
		w.hold(a.ID, false)
		w.see(kim, a.ID, "Buy my clocks", false)
		w.unread(kim, 2)

		// An empty place stays above the answer.
		remove := func(x ref.Ref) error {
			return w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Remove(tx, x) })
		}
		w.hold(a.ID, true)
		w.ok(remove(object))
		w.kind(errs.NotFound, remove(object))
		for _, p := range []id.ID{kim, lan} {
			talk, err := w.Messages(w.ctx, as(p), a.Topic, Range{})
			w.ok(err)
			if len(talk.Messages) != 2 || !talk.Messages[0].Removed || talk.Messages[0].Held || talk.Messages[0].Text != "" {
				t.Errorf("%s sees %+v", handles[p], talk.Messages)
			}
		}
		w.unread(kim, 1)

		// Nobody works on the messages of a deleted channel.
		w.shift(access.Audience{})
		_, _, err = w.Copy(w.ctx, ref.Of(ref.Message, b.ID))
		w.kind(errs.NotFound, err)
	})
}

// TestModerateHook reports the message of a webhook. Its maker answers for it.
func TestModerateHook(t *testing.T) {
	each(t, func(w *world) {
		w.in(kim, staff)
		_, secret := w.hook(kim, "Builds")
		m := w.post(secret, Post{Text: "The build failed", Topic: "Builds", Nonce: "1"})
		card, _, err := w.Copy(w.ctx, ref.Of(ref.Message, m.Message))
		if err != nil || card.Author != kim {
			t.Errorf("the author is %v, %v", card.Author, err)
		}
		w.hold(m.Message, true)
		w.see(kim, m.Message, "", true)
	})
}
