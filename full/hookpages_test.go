package full_test

import (
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

// The owner of a group makes a webhook for a channel, and a program without an account writes with it.
func TestHookPages(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim, lan := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan")
		kim.Open("/groups/new").Press("Make the group", "name", "Topology", "template", "community").Is(200)
		group, _, _ := strings.Cut(kim.URL, "?")
		lan.Open(group).Press("Join").Is(200)
		kim.Click("Talk").Is(200)
		talk := kim.URL

		kim.Click("About this channel").Click("Webhooks").Is(200).Sees("This channel has no webhooks.")
		hooks := kim.URL
		if hooks != talk+"/hooks" {
			t.Errorf("the page of the webhooks is %s", hooks)
		}
		kim.Press("Make the webhook", "name", " ").Is(422).Sees("The webhook needs a name.")
		kim.Press("Make the webhook", "name", "Exercise robot").Is(200).Sees("Copy this address now").Sees("Made by Kim").Sees("No messages yet")
		address := regexp.MustCompile(`https?://\S+/api/v1/hooks/\w+`).FindString(kim.Text)
		if !strings.HasPrefix(address, url) {
			t.Fatalf("the address is %q", address)
		}
		if kim.Open(hooks); strings.Contains(kim.Text, address) {
			t.Error("the page shows the secret address a second time")
		}

		post := func(body string, status int) string {
			t.Helper()
			r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, address, strings.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			r.Header.Set("Content-Type", "application/json")
			resp, err := http.DefaultClient.Do(r)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			b, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != status {
				t.Fatalf("the answer is %d %s, want %d", resp.StatusCode, b, status)
			}
			return string(b)
		}
		post(`{"text":"Three new exercises for @lan","topic":"Exercises"}`, 201)
		lan.Open(talk).Sees("Exercise robot: Three new exercises").ClickOn("Exercises").Is(200).Sees("Exercise robot").Sees("bot").Sees("Three new exercises")
		lan.Click("Reply to Exercise robot").Press("Send", "text", "I start with the first one").Is(200).Sees("I start with the first one")
		hears(t, site)
		lan.Open("/notifications").Is(200).Misses("Exercise robot")
		kim.Open(hooks).Sees("Last message").Misses("No messages yet")
		kim.Open(talk + "/all").Sees("Exercise robot")

		// Only the people who manage the channel see the webhooks.
		if lan.Open(talk).Click("About this channel").Is(200); strings.Contains(lan.Text, "Webhooks") {
			t.Error("a member sees the link to the webhooks")
		}
		lan.Open(hooks).Is(403)
		uitest.NewBrowser(t, url).Open(hooks).Sees("Sign in")
		_, id, _ := strings.Cut(talk, "/chat/")
		program(t, site, url, "kim", "chat:read")("POST /chat/"+id+"/hooks", `{"name":"Mine"}`, 403)

		kim.Press("Use", "lang", "vi").Is(200)
		kim.Open(hooks).Sees("Kim đã tạo").Sees("Tạo webhook")
		kim.Press("Dùng", "lang", "en").Is(200)
		kim.Open(hooks).Click("Delete Exercise robot").Is(200).Sees("The address of Exercise robot stops at once.").Press("Delete").Is(200).Sees("The webhook is deleted.").Sees("This channel has no webhooks.")
		post(`{"text":"Hello"}`, 404)
		lan.Open(talk).ClickOn("Exercises").Sees("Exercise robot")

		// A deleted channel takes its webhooks away.
		kim.Open(talk+"/hooks").Press("Make the webhook", "name", "Second").Is(200)
		address = regexp.MustCompile(`https?://\S+/api/v1/hooks/\w+`).FindString(kim.Text)
		post(`{"text":"Hello"}`, 201)
		kim.Open("/channels/" + id + "/delete").Press("Delete the channel").Is(200)
		post(`{"text":"Hello"}`, 404)
	})
}
