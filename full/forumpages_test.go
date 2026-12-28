package full_test

import (
	"strings"
	"testing"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

// A group asks and talks in its channels with threads.
func TestForumPages(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim, lan, minh, visitor := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), enter(t, site, url, "minh", "Minh"), uitest.NewBrowser(t, url)
		kim.Open("/groups/new").Press("Make the group", "name", "Topology", "template", "community").Is(200)
		group, _, _ := strings.Cut(kim.URL, "?")
		lan.Open(group).Press("Join").Is(200)
		kim.Open(group+"/channels/new").Is(200).Press("Make the channel", "name", " ", "kind", "forum").Is(422).Sees("The name is empty.")
		kim.Press("Make the channel", "name", "Reading").Is(200).Sees("Reading", "There is no thread here yet.", "New thread")
		if !strings.Contains(kim.URL, "/forum/") {
			t.Fatalf("the new channel is at %s", kim.URL)
		}

		questions, _, _ := strings.Cut(kim.URL, "?")

		// A question has answers, and only the person who asked marks one.
		lan.Open(group).Sees("Reading", "Off topic").Click("Reading").Is(200).Sees("There is no thread here yet.", "Topology")
		lan.Click("New thread").Is(200).Press("Start", "title", "").Is(422)
		if lan.Value("channel") == "" {
			t.Error("the form lost the channel")
		}
		lan.Press("Start", "title", "Is a circle compact?", "text", "I think of a cover.", "tried", "I drew one.").Is(200).Sees("Is a circle compact?", "I drew one.", "Reading Topology")
		ask, _, _ := strings.Cut(lan.URL, "?")
		kim.Open(questions).Sees("Is a circle compact?", "0 answers").ClickOn("Is a circle").Press("Answer", "text", "It is closed and bounded.").Is(200).Sees("1 answer").Misses("This is the answer")
		hears(t, site)
		lan.Open("/notifications").Sees("Kim answered your question", "Is a circle compact?")
		lan.Open(ask).ClickIn("closed and bounded", "Reply").Press("Reply", "text", "That helps me.").Is(200)
		lan.PressIn("closed and bounded", "This is the answer").Is(200).Sees("the answer")
		kim.Open(questions + "/open").Misses("Is a circle compact?")
		kim.Open(questions + "/yours").Sees("You did not start a thread here.")

		// A discussion has comments and no mark.
		kim.Open(questions).Click("New thread").Press("Start", "kind", "discussion", "title", "Which book is next?", "text", "I know two of them.").Is(200).Sees("Which book is next?")
		talk, _, _ := strings.Cut(kim.URL, "?")
		lan.Open(talk).Press("Comment", "text", "The short one, please.").Is(200).Sees("1 comment")
		kim.Open(talk).Sees("The short one").Misses("This is the answer", "Tried so far")

		// A visitor and a person who is not in the open group read and cannot write.
		for _, b := range []*uitest.Browser{visitor, minh} {
			b.Open(questions).Is(200).Sees("Which book is next?", "Join Topology to write here").Misses("New thread")
			b.Open(ask).Is(200).Sees("closed and bounded", "Join Topology to write here")
		}
		minh.Open("/threads/new?channel=" + questions[strings.LastIndex(questions, "/")+1:]).Is(403)

		// The threads of a channel are only there.
		for _, page := range []string{"/questions", "/questions/open"} {
			lan.Open(page).Is(200).Misses("Is a circle compact?")
		}
		lan.Open("/questions/yours").Is(200).Misses("Is a circle compact?")

		// A moderator of the group closes a thread, opens it and deletes the text of another person.
		minh.Open(group).Press("Join").Is(200)
		minh.Open(talk).Misses("Close the thread")
		kim.Open(group+"/members/minh").PressIn("Moderator", "Give").Is(200)
		minh.Open(talk).Press("Close the thread").Is(200).Sees("The thread is closed.", "Nobody can write a new text here.")
		lan.Open(talk).Sees("This thread is closed.").Misses("Your comment")
		lan.Open(questions).Sees("closed · 1 comment")
		minh.Open(talk).Press("Open it again").Is(200).Sees("The thread is open again.")
		minh.ClickIn("The short one", "Delete").Is(200).Press("Delete").Is(200).Misses("The short one")
		minh.ClickIn("I know two of them", "Delete").Is(200).Press("Delete").Is(200).Misses("Which book is next?")
		if !strings.HasPrefix(minh.URL, questions) {
			t.Errorf("after the deletion the page is %s", minh.URL)
		}

		// A rule stops the writing.
		rights := "/channels" + strings.TrimPrefix(questions, url+"/forum") + "/rights"
		kim.Open(rights).Click("All members No own rule").Press("Save", "write", "deny").Is(200)
		lan.Open(questions).Is(200).Misses("New thread")
		lan.Open(ask).Is(200).Sees("You can read this channel, but you cannot write here.").Misses("Your answer")

		kim.Press("Use", "lang", "vi")
		kim.Open(questions).Is(200).Sees("Chủ đề mới")
	})
}

// The threads of a closed channel and of a hidden group are only for the people in it, also in the search.
func TestForumClosed(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim, lan, minh := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), enter(t, site, url, "minh", "Minh")
		kim.Open("/groups/new").Press("Make the group", "name", "Topology", "template", "community").Is(200)
		group, _, _ := strings.Cut(kim.URL, "?")
		lan.Open(group).Press("Join").Is(200)
		minh.Open(group).Press("Join").Is(200)
		kim.Open(group+"/members/lan").PressIn("Moderator", "Give").Is(200)
		kim.Open(group + "/channels/new").Is(200)
		kim.Press("Make the channel", "name", "Staff", "kind", "forum", "sees", "some", "role", kim.Value("role")).Is(200)
		staff, _, _ := strings.Cut(kim.URL, "?")
		kim.Click("New thread").Press("Start", "title", "Compactness for next week", "text", "Who prepares it?").Is(200)
		thread, _, _ := strings.Cut(kim.URL, "?")
		lan.Open(thread).Press("Answer", "text", "I prepare the covers.").Is(200)
		comment := strings.TrimSuffix(lan.ClickIn("I prepare the covers.", "Reply").Is(200).URL, "/reply")
		hears(t, site)

		sees := func(b *uitest.Browser, yes bool) {
			t.Helper()
			status := 404
			if yes {
				status = 200
				b.Open("/search?q=compactness").Is(200).Sees("Compactness for next week")
			} else {
				b.Open("/search?q=compactness").Is(200).Misses("Compactness for next week")
			}
			b.Open(staff).Is(status)
			b.Open(thread).Is(status)
			b.Open(comment).Is(status)
		}
		sees(lan, true)
		sees(minh, false)
		lan.Open(thread).ClickIn("Who prepares it?", "Report").Is(200)
		minh.Open("/report?object=thread:" + thread[strings.LastIndex(thread, "/")+1:]).Is(404)
		sees(uitest.NewBrowser(t, url), false)

		// The channel opens, and then all people of the group find the thread.
		rights := "/channels" + strings.TrimPrefix(staff, url+"/forum")
		kim.Open(rights+"/rights").Press("Save", "sees", "all").Is(200)
		hears(t, site)
		sees(minh, true)
		kim.Open(rights+"/rights").Press("Save", "sees", "some").Is(200)
		sees(minh, false)

		// Lan leaves, and at once the thread is away, also the text that Lan wrote.
		lan.Open(group + "/leave").Press("Leave the group").Is(200)
		sees(lan, false)
		lan.Open("/notifications").Is(200)

		// The channel goes, and so do its threads.
		kim.Open(rights + "/delete").Press("Delete the channel").Is(200)
		sees(kim, false)
		hears(t, site)
		sees(kim, false)
	})
}
