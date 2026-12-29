package full_test

import (
	"strings"
	"testing"

	"github.com/tamnd/learn3/full"
)

// A member reports a message of a channel, and a moderator of the site hides it.
func TestMessageReport(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim, lan, minh := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), enter(t, site, url, "minh", "Minh")
		minh.Open("/groups/new").Press("Make the group", "name", "Topology", "template", "community").Is(200)
		group, _, _ := strings.Cut(minh.URL, "?")
		lan.Open(group).Press("Join").Is(200)
		lan.Click("Talk").Press("Send", "name", "Lines", "text", "Buy my watches").Is(200)
		topic, _, _ := strings.Cut(lan.URL, "?")
		topic, _, _ = strings.Cut(topic, "#")
		if strings.Contains(lan.Open(topic).Text, "Report") {
			t.Error("a person can report their own message")
		}
		minh.Open(topic).ClickIn("Buy my", "Report").Is(200).Sees("Buy my watches").Press("Send", "reason", "spam").Is(200).Click("Go back").Is(200).Sees("Buy my watches")
		if !strings.HasPrefix(minh.URL, topic) {
			t.Errorf("the way back goes to %s", minh.URL)
		}

		// The moderator is not in the group, so only the report shows the text.
		kim.Open("/moderation/queue").Click("Buy my watches").Is(200).Sees("Message", "Lan").Press("Save", "kind", "hide", "reason", "This is an advertisement.").Is(200)
		minh.Open(topic).Is(200).Sees("A moderator hid this message.").Misses("Buy my watches", "Reply to Lan")
		lan.Open(topic).Is(200).Sees("so only you see it", "Buy my watches")
		lan.Open("/moderation").Sees("A moderator hid your text.")
		kim.Open("/moderation/queue").Misses("Buy my watches")
	})
}

// A person reports a message of a conversation. The moderator sees this one message and nothing else of it.
func TestDirectReport(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim, lan, minh := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), enter(t, site, url, "minh", "Minh")
		minh.Open("/@lan").Press("Follow").Is(200)
		lan.Open("/@minh").Press("Follow").Is(200)
		lan.Open("/direct/new").Press("Send", "to", "@minh", "text", "Our secret plan").Is(200)
		talk := lan.URL
		lan.Press("Send", "text", "Buy my watches").Is(200)
		minh.Open(talk).ClickIn("Buy my", "Report").Is(200).Press("Send", "reason", "spam").Is(200)
		kim.Open(talk).Is(404)
		kim.Open("/moderation/queue").Click("Buy my watches").Is(200).Misses("Our secret plan").Press("Save", "kind", "remove", "reason", "This is an advertisement.").Is(200)
		minh.Open(talk).Is(200).Sees("Our secret plan").Misses("Buy my watches")

		// The person hears of it one time, with the reason.
		hears(t, site)
		if lan.Open("/notifications"); strings.Contains(lan.Text, "deleted your message") {
			t.Error("the author has a second line about the message")
		}

		// A request is not open yet, and the person can report it.
		dung := enter(t, site, url, "dung", "Dung")
		dung.Open("/direct/new").Press("Send", "to", "@minh", "text", "Buy my clocks").Is(200)
		lan.Open("/direct/requests").Misses("Buy my clocks")
		minh.Open("/direct/requests").ClickIn("Buy my clocks", "Report").Is(200).Sees("Buy my clocks").Press("Send", "reason", "spam").Is(200).Click("Go back").Is(200).Sees("Buy my clocks")
		kim.Open("/moderation/queue").Click("Buy my clocks").Is(200).Press("Save", "kind", "hide", "reason", "This is an advertisement.").Is(200)
		minh.Open("/direct/requests").Is(200).Misses("Buy my clocks").Sees("You do not see this message.")
	})
}
