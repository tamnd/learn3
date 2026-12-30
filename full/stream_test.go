package full_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/live"
	"github.com/tamnd/learn3/ui/uitest"
)

// A person has a page open and hears about the messages of a group. When the person may not read the chat any more, the open stream has nothing more about it, and a new stream too.
func TestStreamForgets(t *testing.T) {
	withDB(t, full.Options{NoLimits: true}, func(t *testing.T, d *db.DB, site *full.Site, url string) {
		ctx, stop := context.WithCancel(t.Context())
		done := make(chan bool)
		go func() {
			defer close(done)
			_ = site.App.Live().Run(ctx)
		}()
		defer func() {
			stop()
			<-done
		}()
		for !site.App.Live().Running() {
			time.Sleep(time.Millisecond)
		}
		lan, minh, thu := enter(t, site, url, "lan", "Lan"), enter(t, site, url, "minh", "Minh"), enter(t, site, url, "thu", "Thu")
		kim := program(t, site, url, "kim", "groups:read", "groups:write", "chat:write")
		person, err := site.Accounts.Find(t.Context(), "lan")
		if err != nil {
			t.Fatal(err)
		}
		other, err := site.Accounts.Find(t.Context(), "minh")
		if err != nil {
			t.Fatal(err)
		}
		third, err := site.Accounts.Find(t.Context(), "thu")
		if err != nil {
			t.Fatal(err)
		}

		// until reads the signals up to the end of the stream or to the mark, and says if one of them is about a message.
		until := func(next func() string) (chat bool) {
			for {
				got := next()
				if got == "" || strings.Contains(got, `"kind":"test.mark"`) {
					return chat
				}
				chat = chat || strings.Contains(got, `"kind":"chat"`)
			}
		}
		mark := func(who access.Viewer) {
			t.Helper()
			if err := d.Write(t.Context(), func(tx *db.Tx) error {
				return live.Send(tx, live.Signal{Person: who.User, Kind: "test.mark"})
			}); err != nil {
				t.Fatal(err)
			}
		}
		listen := func(b *uitest.Browser) func() string {
			next := b.Listen("/api/v1/stream")
			next() // The first signal says that the stream is ready.
			return next
		}

		for _, way := range []struct {
			name  string
			close func(group, talk string)
			write int // what Kim gets for a message after this
		}{
			{"leaves", func(group, _ string) { lan.Open("/groups/" + group + "/leave").Press("Leave the group").Is(200) }, 201},
			{"is removed", func(group, _ string) { kim("DELETE /groups/"+group+"/members/lan", "", 204) }, 201},
			{"cannot see the channel", func(_, talk string) {
				kim("PUT /channels/"+talk+"/rules", `{"rules": [{"person": "`+person.String()+`", "deny": ["view"]}]}`, 204)
			}, 201},
			{"cannot see a channel that was closed for another person", func(_, talk string) {
				kim("PUT /channels/"+talk+"/rules", `{"rules": [{"person": "`+third.String()+`", "deny": ["view"]}, {"person": "`+person.String()+`", "deny": ["view"]}]}`, 204)
			}, 201},
			{"has no channel", func(_, talk string) { kim("DELETE /channels/"+talk, "", 204) }, 404},
			{"has no group", func(group, _ string) { kim("DELETE /groups/"+group, "", 204) }, 404},
			{"signs out", func(_, _ string) { lan.Open("/").Press("Sign out").Is(200) }, 201},
		} {
			group := kim("POST /groups", `{"name": "Topology", "template": "community"}`, 201).ID
			lan.Open("/groups/" + group).Press("Join").Is(200).Click("Talk").Is(200)
			_, talk, _ := strings.Cut(lan.URL, "/chat/")
			messages := "POST /chat/" + talk + "/messages"
			if strings.Contains(way.name, "another person") {
				thu.Open("/groups/" + group).Press("Join").Is(200)
				kim("PUT /channels/"+talk+"/rules", `{"rules": [{"person": "`+third.String()+`", "deny": ["view"]}]}`, 204)
			}

			// The signals before this one, as the end of the older streams, are heard when the mark comes. So they cannot end the new stream.
			outside := listen(minh)
			settle := func() {
				mark(access.Viewer{User: other})
				if until(outside) {
					t.Error("a person outside the group hears about a message")
				}
			}
			settle()
			hears := listen(lan)
			kim(messages, `{"text": "One"}`, 201)
			mark(access.Viewer{User: person})
			if !until(hears) {
				t.Errorf("a member who %s later does not hear about a message", way.name)
			}
			settle()

			way.close(group, talk)
			kim(messages, `{"text": "Two"}`, way.write)
			mark(access.Viewer{User: person})
			if until(hears) {
				t.Errorf("a person who %s hears about a message", way.name)
			}
			if way.name == "signs out" {
				continue
			}
			settle()
			again := listen(lan)
			if way.write == 201 {
				kim(messages, `{"text": "Three"}`, 201)
			}
			mark(access.Viewer{User: person})
			if until(again) {
				t.Errorf("a person who %s hears about a message in a new stream", way.name)
			}
		}
	})
}
