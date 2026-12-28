package chat

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/live"
)

// near is a world whose pages say who is there.
type near struct {
	*world
	got   chan string // the signals that a person writes
	crowd int
}

func withHub(t *testing.T) *near {
	n := &near{world: start(t, dbtest.SQLite(t, sets...)), got: make(chan string, 10), crowd: MaxHere}
	hub := live.NewHub(n.d, live.Options{Log: slog.New(slog.DiscardHandler)})
	go func() { _ = hub.Run(t.Context()) }()
	ready := make(chan bool)
	go func() {
		_ = n.d.Hear(t.Context(), "live", func() { close(ready) }, func(text string) {
			if strings.Contains(text, WritesKind) {
				n.got <- text
			}
		})
	}()
	<-ready
	for !hub.Running() {
		time.Sleep(time.Millisecond)
	}
	n.opt.Live = func() *live.Hub { return hub }
	n.opt.Crowd = func(context.Context, access.Viewer, id.ID) (int, error) { return n.crowd, nil }
	return n
}

// finds says that a person has a space open, and checks who else is there.
func (n *near) finds(p, space, topic id.ID, want ...string) {
	n.t.Helper()
	list, err := n.Here(n.ctx, as(p), space, topic)
	n.ok(err)
	var got []string
	for _, x := range list {
		got = append(got, x.Handle)
	}
	n.same(strings.Join(got, " "), strings.Join(want, " "))
}

func (n *near) same(got, want string) {
	n.t.Helper()
	if got != want {
		n.t.Errorf("there is %q, want %q", got, want)
	}
}

// writes checks the signals since the last call.
func (n *near) writes(want ...string) {
	n.t.Helper()
	for _, w := range want {
		select {
		case text := <-n.got:
			if !strings.Contains(text, w) {
				n.t.Errorf("the signal is %s, want %s in it", text, w)
			}
		default:
			n.t.Errorf("there is no signal with %s", w)
		}
	}
	for len(n.got) > 0 {
		n.t.Errorf("there is one more signal: %s", <-n.got)
	}
}

// TestHere has some people in a channel.
func TestHere(t *testing.T) {
	n := withHub(t)
	topic := n.say(kim, "Rank", "Hello").Topic
	n.finds(kim, talk, 0)
	n.finds(lan, talk, 0, "kim")
	n.finds(minh, talk, 0, "kim", "lan")
	n.finds(minh, other, 0)

	// The signal goes to the group, and it has no name.
	n.writes()
	n.finds(kim, talk, topic, "lan", "minh")
	n.writes(fmt.Sprintf(`"space":"%v","data":{"topic":"%v","person":"%v"}`, id.ID(100), topic, kim))
	n.finds(minh, other, topic) // the topic is in another channel
	n.finds(kim, talk, 12345, "lan", "minh")
	n.writes()

	// Nobody sees a person whom they do not want to see, and a deleted account has no name.
	n.hides[kim] = []id.ID{lan}
	n.finds(kim, talk, 0, "minh")
	n.finds(lan, talk, 0, "kim", "minh")
	n.gone[minh] = true
	n.finds(lan, talk, 0, "kim")
	delete(n.gone, minh)

	// A person without the right to write is there and sends no signal.
	p := n.places[[2]id.ID{talk, lan}]
	p.Rights.Write = false
	n.places[[2]id.ID{talk, lan}] = p
	n.finds(lan, talk, topic, "kim", "minh")
	n.writes()

	// A person who only looks, or who cannot see the channel, learns nothing.
	p.Since = 0
	n.places[[2]id.ID{talk, lan}] = p
	for _, x := range []id.ID{lan, thu} {
		_, err := n.Here(n.ctx, as(x), talk, 0)
		n.kind(errs.NotFound, err)
	}

	// A large group does not show it.
	n.crowd = MaxHere + 1
	_, err := n.Here(n.ctx, as(kim), talk, 0)
	n.kind(errs.Off, err)
	n.opt.Crowd = nil
	_, err = n.Here(n.ctx, as(kim), talk, 0)
	n.kind(errs.Off, err)
	n.opt.Live = nil
	_, err = n.Here(n.ctx, as(kim), talk, 0)
	n.kind(errs.Off, err)
}

// TestHereDirect has a conversation, which shows only the people who are in it.
func TestHereDirect(t *testing.T) {
	n := withHub(t)
	n.opt.Crowd = nil
	n.private()
	n.finds(lan, talk, 0)
	n.ok(n.opt.Live().Come(n.ctx, talk, minh))
	topic := n.say(kim, "", "Hello").Topic
	n.finds(kim, talk, topic, "lan")
	n.writes(fmt.Sprintf(`{"person":"%v"`, lan))
}

// TestShow has a person who does not want to be seen.
func TestShow(t *testing.T) {
	n := withHub(t)
	topic := n.say(kim, "Rank", "Hello").Topic
	n.finds(kim, talk, 0)
	n.finds(lan, talk, 0, "kim")
	for range 2 {
		n.ok(n.Show(n.ctx, as(kim), false))
	}
	n.finds(lan, talk, 0)
	n.finds(kim, talk, topic, "lan")
	n.finds(lan, talk, 0)
	n.writes()
	n.kind(errs.SignIn, n.Show(n.ctx, access.Viewer{}, false))

	var buf bytes.Buffer
	z := archive.New(&buf)
	n.ok(n.Export(n.ctx, kim, z.Folder("chat")))
	n.ok(z.Close("Test"))
	if text := unzip(t, buf.Bytes(), "chat/chat-settings.json"); !strings.Contains(text, "false") {
		t.Errorf("the export has %s", text)
	}

	n.ok(n.d.Write(n.ctx, func(tx *db.Tx) error { return n.Erase(tx, kim) }))
	shown, err := n.Shown(n.ctx, as(kim))
	n.ok(err)
	if !shown {
		t.Error("the choice of a deleted account is still there")
	}
	n.ok(n.Show(n.ctx, as(kim), false))
	n.ok(n.Show(n.ctx, as(kim), true))
	n.finds(kim, talk, 0, "lan")
	n.finds(lan, talk, 0, "kim")
}

// TestAway keeps the choice on both databases.
func TestAway(t *testing.T) {
	each(t, func(w *world) {
		for _, want := range []bool{true, false, false, true} {
			w.ok(w.Show(w.ctx, as(lan), want))
			if got, err := w.Shown(w.ctx, as(lan)); err != nil || got != want {
				t.Errorf("the choice is %t, %v, want %t", got, err, want)
			}
		}
		_, err := w.Here(w.ctx, as(lan), talk, 0)
		w.kind(errs.Off, err)
	})
}
