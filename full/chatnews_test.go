package full_test

import (
	"strings"
	"testing"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

// The bell tells of an answer and a name in a chat, until the person reads the message there.
func TestChatNews(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim, lan, minh := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), enter(t, site, url, "minh", "Minh")
		kim.Open("/groups/new").Press("Make the group", "name", "Topology", "template", "community").Is(200)
		group, _, _ := strings.Cut(kim.URL, "?")
		lan.Open(group).Press("Join").Is(200)
		talk := lan.Click("Talk").URL
		send := func(b *uitest.Browser, name, text string) string {
			t.Helper()
			b.Open(talk).Press("Send", "name", name, "text", text).Is(200)
			topic, _, _ := strings.Cut(b.URL, "#")
			return topic
		}

		// Minh is not in the group, and everybody can read this channel.
		week := send(lan, "Week 1", "Who did number 3?")
		kim.Open(week).Click("Reply to Lan").Press("Send", "text", "I did, and @minh too, @lan.").Is(200)
		hears(t, site)
		lan.Open("/feed").Sees("1 new thing")
		lan.Open("/notifications").Sees("Kim replied to you", "I did, and").Misses("Kim mentioned you")
		lan.ClickOn("Kim replied to you").Is(200).Sees("Who did number 3?")
		minh.Open("/notifications").Sees("Kim mentioned you")

		// Lan reads the next message in the channel, and the list has it as an old thing.
		send(kim, "Week 1", "@lan, look at number 4.")
		hears(t, site)
		lan.Open("/feed").Sees("1 new thing")
		lan.Open(talk).Press("Mark all as read").Is(200).Misses("new thing")
		lan.Open("/feed").Misses("new thing")
		lan.Open("/notifications").Sees("Kim mentioned you", "look at number 4")

		// A message that Lan read before the news came is not new either.
		send(kim, "Week 1", "@lan, and number 5.")
		lan.Open(week).Is(200).Sees("and number 5")
		hears(t, site)
		lan.Open("/feed").Misses("new thing")
		lan.Open("/notifications").Sees("Kim mentioned you", "Week 1")

		// The topic goes to another one, and the news about it stays.
		kim.Open(week).Click("Rename").Press("Save", "name", "Exercises").Is(200)
		lan.Open("/notifications").Sees("Exercises").Misses("Week 1")

		// Kim deletes a message of Lan, and Lan hears of it without a name. What Lan deletes is no news.
		offers := send(lan, "Offers", "Buy my notes")
		send(lan, "Offers", "All of them")
		send(lan, "Offers", "Please")
		lan.Open(offers).ClickIn("Please", "Delete").Press("Delete").Is(200)
		kim.Open(offers).ClickIn("Buy my notes", "Delete").Press("Delete").Is(200)
		hears(t, site)
		lan.Open("/feed").Sees("1 new thing").Misses("2 new things")
		lan.Open("/notifications").Sees("Somebody who runs the group deleted a message of yours", "Offers").Misses("Buy my notes")

		// A deleted message is in no list. A person who cannot open the channel any more has no news from there.
		kim.Open(week).ClickIn("look at number 4", "Delete").Press("Delete").Is(200)
		hears(t, site)
		lan.Open("/notifications").Misses("look at number 4")
		program(t, site, url, "kim", "groups:write")("PUT /channels"+strings.TrimPrefix(talk, url+"/chat")+"/rules", `{"rules":[{"deny":["view"]}]}`, 204)
		lan.Open("/notifications").Misses("Kim", "Exercises", "Offers")
		minh.Open("/notifications").Misses("Kim")
	})
}

// The people who look after a group hear of a request, and a member hears of what changes for them.
func TestGroupNews(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim, lan, minh := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), enter(t, site, url, "minh", "Minh")
		kim.Open("/groups/new").Press("Make the group", "name", "Topology 101", "template", "class").Is(200)
		group, _, _ := strings.Cut(kim.URL, "?")
		lan.Open(group).Press("Ask to join").Is(200)
		hears(t, site)
		kim.Open("/feed").Sees("1 new thing")
		kim.Open("/notifications").Sees("Lan asked to join your group", "Topology 101").ClickOn("Lan asked to join your group").Click("1 person asks to join").Press("Accept").Is(200)
		hears(t, site)
		lan.Open("/notifications").Sees("Kim accepted you into the group", "Topology 101").ClickOn("Kim accepted you").Is(200).Sees("2 members")

		// A person with the right role hears of requests too.
		kim.Open(group+"/members/lan").PressIn("Assistant", "Give").Is(200)
		minh.Open(group).Press("Ask to join").Is(200)
		hears(t, site)
		lan.Open("/feed").Sees("2 new things")
		lan.Open("/notifications").Sees("Minh asked to join your group", "Kim changed your roles in the group")

		kim.Open(group + "/members/lan").Click("Give them the group").Press("Give them the group").Is(200)
		hears(t, site)
		lan.Open("/notifications").Sees("You are the owner of this group now").ClickOn("You are the owner").Is(200).Sees("Topology 101")
		lan.Press("Use", "lang", "vi").Open("/notifications").Sees("Giờ bạn là chủ của nhóm này", "Minh xin vào nhóm của bạn", "Kim đã nhận bạn vào nhóm")
		lan.Open("/notifications/settings").Sees("Nhóm của bạn")

		lan.Open(group + "/delete").Press("Xóa nhóm").Is(200)
		hears(t, site)
		lan.Open("/notifications").Misses("Topology 101")
		kim.Open("/notifications").Misses("Topology 101")
	})
}
