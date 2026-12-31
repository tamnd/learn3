package full_test

import (
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/day"
	"github.com/tamnd/learn3/full"
)

// The members of a group read a chapter together. Each one sees their own place, and the places of the others who show it.
func TestGroupGoal(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		kim, lan, minh := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), enter(t, site, url, "minh", "Minh")
		kim.Open("/groups/new").Press("Make the group", "name", "Topology", "template", "community").Is(200)
		group, _, _ := strings.Cut(kim.URL, "?")
		lan.Open(group).Misses("Read a chapter together").Press("Join").Is(200).Misses("Read a chapter together")

		// Only a person who can change the plan chooses the chapter.
		lan.Open(group + "/goal").Is(403)
		minh.Open(group + "/goal").Is(403)
		kim.Open(group).Sees("Read a chapter together").Click("Choose a chapter").Is(200).Sees("What do you read together?", "All books").Misses("Books that you read")
		choose := group + "/goal?book=volume:math/L1"
		now := day.Of(time.Now().UTC())
		kim.Open(choose).Is(200).Sees("Lines in the plane", "1 Lines 2 sections")
		kim.Press("Save", "thing", "section:math/L1/01-lines", "until", (now-1).String()).Is(422).Sees("Choose a day from today to one year ahead", "1 Lines 2 sections")
		kim.Press("Save", "thing", "section:math/L1/01-lines", "until", (now + 2).String()).Is(200)
		kim.Sees("Chapter 1 by "+(now+2).Time().Weekday().String(), "Lines in the plane", "Start KKim", "Only you see your place.").Misses("This week", "of 2 sections").Link("Continue 1.1")

		// Nobody sees the place of another person before that person shows it.
		if got := lan.Script("/look", "zone", "UTC"); got != 200 {
			t.Fatalf("the zone gave %d", got)
		}
		lan.Open("/math/L1/01-lines/01-equations").Press("Mark as read").Is(200)
		hears(t, site)
		lan.Open(group).Sees("Lan", "Only you see your place.").Link("Continue 1.2")
		kim.Open(group).Misses("1.1 The equation ax+by=c LLan", "of 2 sections")
		lan.Press("Show my place").Is(200).Sees("1 of 2 sections", "This week", "1 day")
		kim.Open(group).Sees("1 of 2 sections", "This week", "Start KKim", "Only you see your place.")
		minh.Open(group).Is(200).Misses("Chapter 1 by", "This week")

		// All who show their place read the chapter, so there is a next one to choose.
		lan.Open("/math/L1/01-lines/02-two-lines").Press("Mark as read").Is(200)
		lan.Open(group).Sees("2 of 2 sections", "Everybody who shows their place read the whole chapter.").Misses("Choose the next one", "Continue")
		kim.Open(group).Sees("Choose the next one")

		// A place goes away with the word of its person, and the goal with the one of the group.
		lan.Press("Hide my place").Is(200).Misses("of 2 sections", "This week")
		kim.Open(group).Misses("of 2 sections", "This week").Press("End the goal").Is(200).Sees("Read a chapter together").Misses("Chapter 1")
	})
}
