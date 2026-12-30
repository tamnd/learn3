package full_test

import (
	"strings"
	"testing"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

// Three people run a study circle with a plan, a chat and a forum. Then one of them leaves, and each page that they know is closed for them at once.
func TestStudyCircle(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		kim, lan, minh := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), enter(t, site, url, "minh", "Minh")
		at := func(b *uitest.Browser) string {
			t.Helper()
			b.Is(200)
			address, _, _ := strings.Cut(b.URL, "?")
			return address
		}
		kim.Open("/groups/new").Press("Make the group", "name", "Topology", "template", "circle")
		group := at(kim)
		kim.Open(group+"/invites").Press("Make an invite", "uses", "2").Is(200)
		_, code, _ := strings.Cut(kim.Text, "/join/")
		code, _, _ = strings.Cut(code, " ")
		lan.Open("/join/" + code).Press("Join").Is(200)
		minh.Open("/join/" + code).Press("Join").Is(200).Sees("3 members")

		// The plan is a path for all three.
		kim.Open(group).Click("Plan")
		plan := at(kim)
		channel := plan[strings.LastIndex(plan, "/")+1:]
		kim.Open("/paths/new?q=determ&channel="+channel).Click("Determinant").Press("Make the plan", "title", "Determinants").Is(200)
		lan.Open(plan).Is(200).Press("Mark as done").Is(200).Sees("Determinants", "1 of 2")

		// They talk about the first step.
		lan.Open(group).Click("Talk")
		talk := at(lan)
		lan.Press("Send", "text", "Who reads chapter 1 this week?")
		topic := at(lan)
		minh.Open(topic).Press("Send", "text", "I do.").Is(200)
		kim.Open(topic).Is(200).Sees("Who reads chapter 1 this week?", "I do.")

		// A question goes to the forum, and Lan gets a good answer.
		kim.Open(group+"/channels/new").Press("Make the channel", "name", "Questions", "kind", "forum")
		forum := at(kim)
		lan.Open(forum).Click("New thread").Press("Start", "title", "When is a determinant zero?", "text", "I look for a picture.", "tried", "I drew two arrows.")
		thread := at(lan)
		minh.Open(thread).Press("Answer", "text", "When the arrows are on one line.").Is(200)
		lan.Open(thread).PressIn("on one line", "This is the answer").Is(200)
		hears(t, site)
		lan.Open("/notifications").Sees("Minh answered your question")

		write := program(t, site, url, "lan", "chat:read", "chat:write")
		messages := "POST /chat" + strings.TrimPrefix(talk, url+"/chat") + "/messages"
		write(messages, `{"name": "Books", "text": "I have the book."}`, 201)
		lan.Open("/search?q=determinant+zero").Sees("When is a determinant zero?")
		lan.Open("/").Sees("Next in the plan of Topology", "0 of 2")

		// Lan leaves. No event is handled between this and the next requests.
		lan.Open(group + "/leave").Press("Leave the group").Is(200)
		for _, page := range []string{group, group + "/members", plan, talk, talk + "/all", topic, forum, thread} {
			lan.Open(page).Is(404)
		}
		lan.Open("/groups").Misses("Topology")
		lan.Open("/").Misses("Determinants", "Topology")
		lan.Open("/search?q=determinant+zero").Is(200).Misses("When is a determinant zero?")
		write(messages, `{"name": "Books", "text": "Am I still here?"}`, 404)

		// The two others go on.
		minh.Open(topic).Is(200).Sees("Who reads chapter 1 this week?").Press("Send", "text", "We go on.").Is(200)
		kim.Open(topic).Is(200).Sees("We go on.")
		kim.Open(thread).Is(200).Sees("When the arrows are on one line.")
	})
}
