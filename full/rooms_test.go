package full_test

import (
	"strings"
	"testing"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

// The chapter that a group reads has a room in its chat. A message there about a later section is covered.
func TestRooms(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		kim, lan, visitor := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), uitest.NewBrowser(t, url)
		kim.Open("/groups/new").Press("Make the group", "name", "Topology", "template", "community").Is(200)
		group, _, _ := strings.Cut(kim.URL, "?")
		lan.Open(group).Press("Join").Is(200)

		// Without a goal there is no room.
		kim.Open(group).Misses("Talk about this chapter").Click("Talk").Is(200).Sees("There are no messages yet.")
		talk := kim.URL
		kim.Open(talk + "/room").Is(200).Sees("There are no messages yet.")
		kim.Open(group+"/goal?book=volume:math/L1").Press("Save", "thing", "section:math/L1/01-lines", "until", "").Is(200)

		// The room is there before the first message, and a mistake does not lose the text.
		visitor.Open(talk).Is(200).Sees("There are no messages yet.").Misses("Read now")
		lan.Open(talk).Sees("Chapter 1: Lines", "Write the first message about this chapter", "Read now").Misses("There are no messages yet.")
		lan.Open(group).Click("Talk about this chapter").Is(200).Sees("Chapter 1: Lines", "Nobody wrote about this chapter yet.", "About the whole chapter", "1.2 Two lines")
		lan.Press("Send", "text", " ", "section", "section:math/L1/01-lines/02-two-lines").Is(422).Sees("The message is empty.", "Nobody wrote about this chapter yet.")
		if got := lan.Value("section"); got != "section:math/L1/01-lines/02-two-lines" {
			t.Errorf("the form is about %q", got)
		}
		lan.Press("Send", "text", "Who is free on Friday?", "section", "").Is(200).Sees("Chapter 1: Lines", "Who is free on Friday?").Misses("Nobody wrote")
		room, _, _ := strings.Cut(lan.URL, "#")

		// The next person comes to the same room.
		kim.Open(group).Click("Talk about this chapter").Is(200).Sees("Who is free on Friday?")
		if at, _, _ := strings.Cut(kim.URL, "#"); at != room {
			t.Fatalf("the room is at %s and at %s", room, kim.URL)
		}
		kim.Press("Send", "text", "They meet in one point.", "section", "section:math/L1/01-lines/02-two-lines").Is(200).Sees("About 1.2 Two lines", "They meet in one point.")
		lan.Open(talk).Sees("Chapter 1: Lines", "Read now", "Kim: About 1.2 Two lines").Misses("They meet in one point.")
		lan.Open(room).Is(200).Sees("About 1.2 Two lines Show")
		lan.Click("Reply to Kim").Is(200).Sees("In reply to Kim About 1.2 Two lines")
		visitor.Open(room).Is(200).Sees("They meet in one point.").Misses("Show messages about later sections")

		// The switch is for this channel and this person.
		lan.Open(room).Press("Show messages about later sections").Is(200).Sees("They meet in one point.", "Cover messages about later sections").Misses("About 1.2 Two lines Show")
		lan.Open(talk).Sees("Kim: They meet in one point.")
		lan.Open(room).Press("Cover messages about later sections").Is(200).Sees("About 1.2 Two lines Show")
		lan.Open("/math/L1/01-lines/02-two-lines").Press("Mark as read").Is(200)
		lan.Open(room).Sees("They meet in one point.").Misses("About 1.2 Two lines Show")

		// After the goal, the room is a topic as the others.
		kim.Open(group).Press("End the goal").Is(200).Misses("Talk about this chapter")
		kim.Open(talk).Sees("Chapter 1: Lines").Misses("Read now")
	})
}
