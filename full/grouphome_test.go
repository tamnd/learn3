package full_test

import (
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

// The page of a group shows its members what is new in all its channels and in the learning of its people, and the channels are tabs above it.
func TestGroupHome(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		kim, lan, minh, visitor := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), enter(t, site, url, "minh", "Minh"), uitest.NewBrowser(t, url)
		at := func(b *uitest.Browser) string {
			t.Helper()
			b.Is(200)
			address, _, _ := strings.Cut(b.URL, "?")
			return address
		}
		kim.Open("/groups/new").Press("Make the group", "name", "Topology", "template", "community")
		group := at(kim)
		kim.Sees("Home Announcements Questions Talk Off topic", "Nothing is new here.").Misses("Last messages", "Questions without an answer", "What people understood", "Next meeting")
		lan.Open(group).Press("Join").Is(200)

		// The tabs stand on the page of each channel, and not on the pages below it.
		lan.Click("Talk").Is(200).Sees("Home Announcements Questions Talk Off topic")
		talk := at(lan)
		lan.Press("Send", "text", "Who reads chapter 1?")
		topic := at(lan)
		lan.Misses("Home Announcements").Open(talk + "/all").Is(200).Sees("Home Announcements Questions Talk Off topic")
		kim.Open(group).Is(200).Sees("Talk 1 new thing Off topic", "Last messages", "Lan: Who reads chapter 1?").Misses("Nothing is new here.")
		kim.ClickOn("Who reads chapter 1?").Is(200)
		if a := at(kim); !strings.HasPrefix(a, topic) {
			t.Errorf("the message leads to %s, and not to %s", a, topic)
		}

		// A question stands there until it has an answer.
		lan.Open(group).Click("Questions").Is(200).Click("New thread").Press("Start", "title", "When is a determinant zero?", "text", "I look for a picture.", "tried", "I drew two arrows.")
		thread := at(lan)
		kim.Open(group).Sees("Questions without an answer", "When is a determinant zero?")
		kim.Open(thread).Press("Answer", "text", "When the arrows are on one line.").Is(200)
		lan.Open(thread).PressIn("on one line", "This is the answer").Is(200)
		kim.Open(group).Misses("Questions without an answer")

		// A sentence of a member stands there when the others can read it. A person who is not in the group is not in the list.
		first := "section:math/L1/01-lines/01-equations"
		lan.Open("/posts/new?kind=understood&about="+first).Press("Post", "text", "A line is an equation.").Is(200)
		minh.Open("/posts/new?kind=understood&about="+first).Press("Post", "text", "I am not in the group.").Is(200)
		kim.Open(group).Sees("What people understood", "A line is an equation.").Misses("I am not in the group.")

		// The next meeting of all channels is at the side.
		kim.Open(group+"/channels/new").Press("Make the channel", "name", "Our plan", "kind", "plan")
		plan := at(kim)
		start := time.Now().UTC().Add(3 * time.Hour)
		for i, title := range []string{"Second evening", "First evening"} {
			kim.Open(plan+"/meetings/new").Press("Make the meeting", "title", title, "starts", start.AddDate(0, 0, 1-i).Format("2006-01-02T15:04"), "zone", "UTC").Is(200)
		}
		lan.Open(group).Sees("Next meeting", "First evening").Misses("Second evening")

		// Everybody can look at this group, but what is new in it is for its members.
		for _, b := range []*uitest.Browser{minh, visitor} {
			b.Open(group).Is(200).Sees("Home Announcements Questions Talk Off topic Our plan").Misses("Last messages", "What people understood", "Next meeting", "Nothing is new here.", "1 new thing")
		}

		// With many channels the page has a list of all of them, with the headings.
		for _, name := range []string{"Books", "Exams", "Films"} {
			kim.Open(group+"/channels/new").Press("Make the channel", "name", name, "heading", "More").Is(200)
		}
		kim.Open(group).Sees("Home Announcements Questions Talk Off topic Our plan Books Exams", "Channels", "More").Link("Films")
	})
}
