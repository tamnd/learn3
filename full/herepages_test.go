package full_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

// Two people have a chat open and see each other, until one of them does not want it any more or leaves the group.
func TestHerePages(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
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
		kim, lan, visitor := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), uitest.NewBrowser(t, url)
		kim.Open("/groups/new").Press("Make the group", "name", "Topology", "template", "community").Is(200)
		group, _, _ := strings.Cut(kim.URL, "?")
		kim.Click("Talk").Is(200)
		talk := kim.URL
		kim.Press("Send", "text", "Hello").Is(200)
		topic, _, _ := strings.Cut(kim.URL, "#")
		_, name, _ := strings.Cut(topic, "/topics/")

		// On Postgres the server hears it a moment later.
		sees := func(b *uitest.Browser, want string) {
			t.Helper()
			var status int
			var body string
			for range 200 {
				if status, body = b.Ask(talk + "/here"); status == http.StatusOK && (want == "" && body == "" || want != "" && strings.Contains(body, want)) {
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
			t.Errorf("the answer is %d %s, want %q in it", status, body, want)
		}
		sees(kim, "")
		if status := lan.Script(talk + "/here"); status != http.StatusNotFound {
			t.Errorf("a person who is not in the group gets %d", status)
		}
		if visitor.Open(talk).Has("span", "data-chat") || !kim.Open(talk).Has("span", "data-chat") {
			t.Error("the place for the names is on the wrong page")
		}
		if text := kim.Open(topic).Data("data-single"); text != "{0} is writing" {
			t.Errorf("the words for one person who writes are %s", text)
		}
		lan.Open(group).Press("Join").Is(200)
		sees(lan, "Here now: Kim")
		sees(kim, "Here now: Lan")

		next := lan.Listen("/api/v1/stream")
		next()
		if status := kim.Script(talk+"/here", "topic", name); status != http.StatusOK {
			t.Errorf("a person who writes gets %d", status)
		}
		if got := next(); !strings.Contains(got, `"kind":"chat.writes"`) || !strings.Contains(got, name) || strings.Contains(got, "Kim") {
			t.Errorf("the signal is %s", got)
		}
		if status := kim.Script(talk+"/here", "topic", "what"); status != http.StatusNotFound {
			t.Errorf("a broken topic gives %d", status)
		}

		lan.Open(talk).Click("About this channel").Is(200).Click("Your settings").Is(200).Sees("Show when I am here")
		lan.Press("Save", "shown", "").Is(200).Sees("Your choice is saved.")
		sees(kim, "")
		sees(lan, "Here now: Kim")
		lan.Open("/direct/settings").Click("Show when I am here and when I write").Press("Save", "shown", "on").Is(200)
		sees(lan, "Here now: Kim")
		sees(kim, "Here now: Lan")

		lan.Open(group).Click("Leave the group").Press("Leave the group").Is(200)
		sees(kim, "")
	})
}
