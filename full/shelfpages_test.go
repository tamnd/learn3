package full_test

import (
	"strings"
	"testing"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

// The people of a group share their notes and articles on a shelf.
func TestShelfPages(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim, lan, minh, visitor := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), enter(t, site, url, "minh", "Minh"), uitest.NewBrowser(t, url)
		kim.Open("/groups/new").Press("Make the group", "name", "Topology", "template", "community").Is(200)
		group, _, _ := strings.Cut(kim.URL, "?")
		lan.Open("/notes/new").Press("Done", "title", "Covers", "text", "A cover is a family of open sets.").Is(200)
		note, _, _ := strings.Cut(lan.URL, "?")

		// A person without a group has no shelf.
		lan.Open(note + "/share").Is(200).Misses("In your groups")
		lan.Open(group).Press("Join").Is(200)
		kim.Open(group+"/channels/new").Sees("Notes and articles").Press("Make the channel", "name", "Our notes", "kind", "shelf").Is(200).Sees("There is nothing on this shelf.")
		rack, _, _ := strings.Cut(kim.URL, "?")
		if !strings.Contains(rack, "/shelf/") {
			t.Fatalf("the new channel is at %s", rack)
		}

		// The author puts a note there from the page that shares it.
		lan.Open(note+"/share").Sees("In your groups").Click("Put it on a shelf").Is(200).Sees("Covers", "Our notes Topology", "They cannot edit it.")
		lan.Press("Put it there").Is(200).Sees("It is on the shelf.", "Covers", "Note by Lan")
		lan.Open(note+"/share").Sees("Our notes", "Topology,").Click("Put it on a shelf").Press("Put it there").Is(409).Sees("This is on the shelf already.")
		kim.Open(rack).ClickOn("Covers").Is(200).Sees("A cover is a family of open sets.", "Our notes · Topology").Misses("Edit")
		entry, _, _ := strings.Cut(kim.URL, "?")
		kim.Open(note).Is(404)

		// The others see the note as it changes.
		lan.Open(note+"/edit").Press("Done", "text", "A cover is a family of open sets with the whole space as its union.").Is(200)
		kim.Open(entry).Sees("with the whole space")

		// Members talk about it below, and all others only read.
		kim.Press("Comment", "text", "A finite one is enough for a compact space.").Is(200)
		hears(t, site)
		lan.Open("/notifications").Sees("Kim commented on your text", "Covers")
		lan.Open(entry).Sees("A finite one").Press("Comment", "text", "Yes, by definition.").Is(200)
		for _, b := range []*uitest.Browser{visitor, minh} {
			b.Open(rack).Is(200).Sees("Covers", "Join Topology").Misses("Add")
			b.Open(entry).Is(200).Sees("with the whole space", "A finite one").Misses("Your comment")
		}
		minh.Open(rack + "/add").Is(200).Misses("Add to the shelf")

		// The form of the shelf has the own things of a person.
		kim.Open(rack).Click("Add").Is(200).Sees("You have no notes and no public articles.")
		lan.Open(rack + "/add").Is(200).Sees("Covers").Press("Put it there").Is(409)

		// Another person cannot take it away, but a moderator of the group can.
		minh.Open(group).Press("Join").Is(200)
		minh.Open(entry).Is(200).Misses("Take it off").Sees("Report this note")
		kim.Open(group+"/members/minh").PressIn("Moderator", "Give").Is(200)
		minh.Open(entry).Press("Take it off").Is(200).Sees("It is not on the shelf any more.").Misses("Covers")
		lan.Open(entry).Is(404)
		lan.Open(note).Is(200)

		kim.Press("Use", "lang", "vi")
		kim.Open(rack).Is(200).Sees("Chưa có gì trên kệ này.")
	})
}

// An article stands on a shelf with its own page.
func TestShelfArticle(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim, lan := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan")
		kim.Open("/groups/new").Press("Make the group", "name", "Topology", "template", "community").Is(200)
		group, _, _ := strings.Cut(kim.URL, "?")
		kim.Open(group+"/channels/new").Press("Make the channel", "name", "Our notes", "kind", "shelf").Is(200)
		rack, _, _ := strings.Cut(kim.URL, "?")
		lan.Open("/articles/new").Press("Done", "title", "What is a line?", "text", "A line has no width.").Is(200)
		draft, _, _ := strings.Cut(lan.URL, "?")
		id := draft[strings.LastIndex(draft, "/")+1:]
		kim.Open("/shelf/put?thing=article:" + id).Is(404) // it is a draft
		lan.Open(draft).Click("Publish").Press("Publish now").Is(200)
		article, _, _ := strings.Cut(lan.URL, "?")

		kim.Open(article).Click("Put it on the shelf of a group").Is(200).Sees("What is a line?").Press("Put it there").Is(200).Sees("What is a line?", "Article, put here by Kim")
		kim.ClickOn("What is a line?").Is(200).Sees("A line has no width.")
		if !strings.Contains(kim.URL, "/@lan/") {
			t.Errorf("the entry leads to %s", kim.URL)
		}
		lan.Open(rack).Is(200).Sees("What is a line?").Misses("Take it off")
		kim.Open(rack).Press("Take it off").Is(200).Misses("What is a line?")
	})
}

// A closed shelf is only for the people in it, and a person who leaves takes their notes along.
func TestShelfClosed(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim, lan, minh := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), enter(t, site, url, "minh", "Minh")
		kim.Open("/groups/new").Press("Make the group", "name", "Topology", "template", "community").Is(200)
		group, _, _ := strings.Cut(kim.URL, "?")
		lan.Open(group).Press("Join").Is(200)
		minh.Open(group).Press("Join").Is(200)
		kim.Open(group+"/members/lan").PressIn("Moderator", "Give").Is(200)
		kim.Open(group + "/channels/new").Is(200)
		kim.Press("Make the channel", "name", "Staff notes", "kind", "shelf", "sees", "some", "role", kim.Value("role")).Is(200)
		rack, _, _ := strings.Cut(kim.URL, "?")
		lan.Open("/notes/new").Press("Done", "title", "Next week", "text", "We read about covers.").Is(200)
		note, _, _ := strings.Cut(lan.URL, "?")
		lan.Open(rack + "/add").Press("Put it there").Is(200).ClickOn("Next week").Is(200)
		entry, _, _ := strings.Cut(lan.URL, "?")
		kim.Open(entry).Is(200).Press("Comment", "text", "Good, thank you.").Is(200)

		report := "/report?object=entry:" + entry[strings.LastIndex(entry, "/")+1:]
		minh.Open(rack).Is(404)
		minh.Open(entry).Is(404)
		minh.Open(report).Is(404)
		minh.Open("/talk?about=entry:" + entry[strings.LastIndex(entry, "/")+1:]).Is(404)

		// The role goes, and the note stays with the people there. Its author can still take it back.
		kim.Open(group+"/members/lan").PressIn("Moderator", "Take away").Is(200)
		lan.Open(rack).Is(404)
		lan.Open(entry).Is(404)
		lan.Open(note + "/share").Sees("A channel that you cannot see now")
		kim.Open(entry).Is(200)

		// The person leaves the group.
		lan.Open(group + "/leave").Press("Leave the group").Is(200)
		hears(t, site)
		kim.Open(entry).Is(404)
		kim.Open(rack).Is(200).Misses("Next week")
	})
}

// A report about a note on a shelf goes to the moderators of the site.
func TestShelfReport(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim, lan := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan")
		lan.Open("/groups/new").Press("Make the group", "name", "Topology", "template", "community").Is(200)
		group, _, _ := strings.Cut(lan.URL, "?")
		lan.Open(group+"/channels/new").Press("Make the channel", "name", "Our notes", "kind", "shelf").Is(200)
		rack, _, _ := strings.Cut(lan.URL, "?")
		lan.Open("/notes/new").Press("Done", "title", "Buy this", "text", "It is cheap today.").Is(200)
		lan.Open(rack + "/add").Press("Put it there").Is(200)
		kim.Open(group).Press("Join").Is(200)
		kim.Open(rack).ClickOn("Buy this").Is(200)
		entry, _, _ := strings.Cut(kim.URL, "?")
		kim.Click("Report this note").Is(200).Press("Send", "reason", "spam").Is(200)
		kim.Open("/moderation/queue").Is(200).ClickOn("Buy this").Is(200).Sees("It is cheap today.").Press("Save", "kind", "hide", "reason", "Advertising").Is(200)
		kim.Open(entry).Is(404)
		kim.Open(rack).Is(200).Misses("Buy this")
		lan.Open(entry).Is(404)
	})
}
