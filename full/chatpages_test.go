package full_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

// Two people talk in the channel of an open group, and a visitor looks at the pages.
func TestChatPages(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		kim, lan, visitor := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), uitest.NewBrowser(t, url)
		kim.Open("/groups/new").Press("Make the group", "name", "Topology", "template", "community").Is(200).Sees("Channels", "Talk", "Off topic")
		group, _, _ := strings.Cut(kim.URL, "?")

		// The first message without a topic goes to the topic of the day.
		kim.Click("Talk").Is(200).Sees("Talk", "Topology", "There are no messages yet.").Misses("Mark all as read")
		talk := kim.URL
		kim.Press("Preview", "text", "The **first** one", "name", "Plans").Is(200).Sees("The first one")
		if kim.Value("name") != "Plans" || kim.Value("text") != "The **first** one" {
			t.Errorf("the form has the name %q and the text %q", kim.Value("name"), kim.Value("text"))
		}
		kim.Press("Send", "name", "").Is(200).Sees("The first one", "Talk", "Topology")
		if !strings.Contains(kim.URL, "/topics/") {
			t.Fatalf("the message leads to %s", kim.URL)
		}
		day, _, _ := strings.Cut(kim.URL, "#")

		// A visitor and a person who is not in the group read, and cannot write.
		visitor.Open(group).Click("Talk").Is(200).Sees("Kim: The first one", "Join Topology to write here").Misses("Send")
		visitor.Open(day).Is(200).Sees("The first one").Misses("Reply to Kim", "Send")
		lan.Open(day).Is(200).Sees("The first one", "Join Topology to write here")
		if status := lan.Script(day, "text", "Let me in"); status != http.StatusForbidden {
			t.Errorf("a message of a person who is not in the group has the status %d", status)
		}

		lan.Open(group).Press("Join").Is(200)
		kim.Open(talk).Press("Send", "name", "Exercises of week 1", "text", "Who did number 3?").Is(200).Sees("Exercises of week 1")
		week, _, _ := strings.Cut(kim.URL, "#")
		kim.Press("Send", "text", "").Is(422).Sees("The message is empty.")
		kim.Press("Send", "text", "I have $x = 1$.").Is(200)
		lan.Open(group).Sees("2 new things")
		lan.Open(talk).Sees("2 new things", "Mark all as read", "Exercises of week 1", "Kim: I have")

		// The page has a mark before the first new message, and reading it takes the number away.
		lan.ClickOn("Exercises of week 1").Is(200).Sees("New messages KKim @kim now Who did number 3?")
		lan.Open(week).Misses("New messages")
		lan.Open(group).Misses("new thing")

		// An answer has the text above it, and the form keeps it after a mistake.
		lan.Open(week).Click("Reply to Kim").Is(200).Sees("In reply to Kim Who did number 3?")
		lan.Press("Send", "text", " ").Is(422).Sees("In reply to Kim Who did number 3?")
		lan.Press("Send", "text", "I did.").Is(200).Sees("In reply to Kim Who did number 3? I did.")
		kim.Open(week).ClickOn("In reply to").Is(200).Sees("Who did number 3?", "I did.")

		// A message has its own address.
		_, at, _ := strings.Cut(kim.URL, "at=")
		at, _, _ = strings.Cut(at, "#")
		visitor.Open("/messages/" + at).Is(200).Sees("Who did number 3?")
		if !strings.HasPrefix(strings.TrimPrefix(visitor.URL, url), strings.TrimPrefix(week, url)+"?at="+at) {
			t.Errorf("the message is at %s", visitor.URL)
		}
		visitor.Open("/messages/0000000000001").Is(404)
		visitor.Open("/topics/what").Is(404)

		lan.Open(week).Press("Send", "text", "Now number 4.").Is(200)
		kim.Open(talk).Press("Mark all as read").Is(200).Misses("new thing")
		kim.Click("All messages").Is(200).Sees("The first one", "Exercises of week 1", "I did.")

		// The script asks for the messages after the last one that the page has, and it gets the ones of the last seconds again.
		status, _, body := fetch(t, week+"/since?after="+at)
		if status != 200 || strings.Contains(body, "<html") || !strings.Contains(body, "I did.") || strings.Contains(body, `class="reply"`) {
			t.Errorf("the new messages have the status %d and are %s", status, body)
		}
		if status, _, body := fetch(t, talk+"/topics"); status != 200 || strings.Contains(body, "<html") || !strings.Contains(body, "Exercises of week 1") {
			t.Errorf("the topics have the status %d and are %s", status, body)
		}

		// In a channel where only some people write, the others see why the form is not there.
		program(t, site, url, "kim", "groups:write")("PUT /channels"+strings.TrimPrefix(talk, url+"/chat")+"/rules", `{"rules":[{"deny":["write"]}]}`, 204)
		lan.Open(talk).Is(200).Sees("You can read this channel, but you cannot write in it.").Misses("Send")
		lan.Open(group + "/leave").Press("Leave the group").Is(200)
		lan.Open(talk).Is(200).Sees("Join Topology to write here")
		kim.Open(group + "/delete").Press("Delete the group").Is(200)
		kim.Open(week).Is(404)
	})
}
