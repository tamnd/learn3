package full_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

// The people who run a group write the news, and the members read them on the page of the channel and in the feed.
func TestNewsPages(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim, lan, minh, visitor := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), enter(t, site, url, "minh", "Minh"), uitest.NewBrowser(t, url)
		kim.Open("/groups/new").Press("Make the group", "name", "Topology", "template", "community").Is(200)
		group, _, _ := strings.Cut(kim.URL, "?")
		lan.Open(group).Press("Join").Is(200)

		// The template made the channel, and only the owner and the moderators write there.
		kim.Open(group).Click("Announcements").Is(200).Sees("Topology", "There is nothing here yet.", "The readers of Announcements can read it")
		channel, _, _ := strings.Cut(kim.URL, "?")
		if !strings.Contains(channel, "/news/") {
			t.Fatalf("the channel is at %s", channel)
		}
		number := channel[strings.LastIndex(channel, "/")+1:]
		kim.Press("Post", "text", " ").Is(422).Sees("The post is empty.")
		if kim.Value("channel") != number {
			t.Error("the form lost the channel")
		}
		kim.Press("Post", "text", "We meet on *Monday*.").Is(200).Sees("We meet on Monday.")
		if !strings.HasPrefix(kim.URL, channel) {
			t.Errorf("after the post the page is %s", kim.URL)
		}
		lan.Open(channel).Is(200).Sees("We meet on Monday.").Misses("The readers of Announcements can read it", "Delete")
		lan.Open("/posts/new?channel=" + number).Is(403).Sees("You cannot post in this channel.")

		// A member finds it in the feed with the name of the channel. For other people it is only in the channel.
		lan.Open("/feed").Sees("We meet on Monday.", "Announcements Topology")
		for _, page := range []string{"/feed/all", "/@kim"} {
			lan.Open(page).Is(200).Misses("We meet on Monday.")
		}
		minh.Open("/feed").Misses("We meet on Monday.")

		// In a quiet channel the members do not reply, and they can react.
		lan.Open("/feed").Click("Reply, 0 replies").Is(200).Sees("You can read this channel, but you cannot reply here.").Misses("Write a reply...")
		post, _, _ := strings.Cut(lan.URL, "#")
		lan.PressIn("We meet on Monday.", "🎉").Is(200)
		kim.Open(channel).Sees("🎉 1")

		// A person who only looks at the open group reads, and has no form.
		for _, b := range []*uitest.Browser{visitor, minh} {
			b.Open(channel).Is(200).Sees("We meet on Monday.", "Join Topology to write here").Misses("Report")
			b.Open(post).Is(200).Sees("We meet on Monday.", "Join Topology to write here").Misses("Sign in to reply", "Report")
		}

		// When the group lets them, the members reply. The author hears about it.
		rights := "/channels/" + number + "/rights"
		kim.Open(rights).ClickOn("All members Not allowed").Press("Save", "write", "").Is(200)
		lan.Open(post).Press("Reply", "text", "I bring the book.").Is(200).Sees("I bring the book.")
		hears(t, site)
		kim.Open("/notifications").Sees("Lan replied to you")
		kim.Open(channel).Misses("I bring the book.").Sees("We meet on Monday.")

		// A moderator of the group posts, and deletes the texts of other people.
		minh.Open(group).Press("Join").Is(200)
		minh.Open(post).Misses("Delete")
		kim.Open(group+"/members/minh").PressIn("Moderator", "Give").Is(200)
		minh.Open(channel).Press("Post", "text", "Bring a pen.").Is(200).Sees("Bring a pen.")
		kim.Open(channel).ClickIn("Bring a pen.", "Delete").Is(200).Press("Delete").Is(200).Misses("Bring a pen.")
		if !strings.HasPrefix(kim.URL, channel) {
			t.Errorf("after the deletion the page is %s", kim.URL)
		}
		minh.Open(post).ClickIn("I bring the book.", "Delete").Is(200).Press("Delete").Is(200).Misses("I bring the book.")
		minh.Open(post + "/edit").Is(403)
		kim.Open(channel).ClickIn("We meet on Monday.", "Edit").Is(200).Press("Save", "text", "We meet on Tuesday.").Is(200).Sees("We meet on Tuesday.")

		// The language of the page, and the end of a membership.
		lan.Open(channel).Press("Use", "lang", "vi")
		lan.Open(post).Sees("We meet on Tuesday.").Press("Dùng", "lang", "en")
		lan.Open(group + "/leave").Is(200).Press("Leave the group").Is(200)
		lan.Open("/feed").Misses("We meet on Tuesday.")
	})
}

// The news of a closed channel and of a hidden group are only for the people in it, also in the search and for a program.
func TestNewsClosed(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim, lan, minh := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), enter(t, site, url, "minh", "Minh")
		kim.Open("/groups/new").Press("Make the group", "name", "Topology", "template", "community").Is(200)
		group, _, _ := strings.Cut(kim.URL, "?")
		lan.Open(group).Press("Join").Is(200)
		minh.Open(group).Press("Join").Is(200)
		kim.Open(group+"/members/minh").PressIn("Moderator", "Give").Is(200)
		kim.Open(group + "/channels/new").Is(200)
		kim.Press("Make the channel", "name", "Staff", "kind", "news", "sees", "some", "role", kim.Value("role")).Is(200)
		channel, _, _ := strings.Cut(kim.URL, "?")
		number := channel[strings.LastIndex(channel, "/")+1:]
		kim.Press("Post", "text", "The zebra comes on Friday.").Is(200)
		hears(t, site)

		minh.Open(channel).Is(200).Sees("The zebra comes")
		minh.Open("/feed").Sees("The zebra comes")
		minh.Open("/search?q=zebra").Sees("The zebra comes")
		post, _, _ := strings.Cut(minh.Open(channel).Click("Reply, 0 replies").URL, "#")
		lan.Open(channel).Is(404)
		lan.Open(post).Is(404)
		lan.Open("/feed").Misses("The zebra comes")
		lan.Open("/search?q=zebra").Misses("The zebra comes")

		// A program has the rights of its person.
		mine, theirs := program(t, site, url, "minh", "posts:read", "posts:write"), program(t, site, url, "lan", "posts:read", "posts:write")
		mine("GET /posts?channel="+number, "", http.StatusOK)
		made := mine("POST /posts", `{"text":"The lion too.","channel":"`+number+`"}`, http.StatusCreated)
		if made.Audience != "group" || made.Channel != number {
			t.Errorf("the post of the program is %+v", made)
		}
		mine("GET /posts?channel="+number+"&about=concept:math/line", "", http.StatusUnprocessableEntity)
		theirs("GET /posts?channel="+number, "", http.StatusNotFound)
		theirs("POST /posts", `{"text":"Me too.","channel":"`+number+`"}`, http.StatusNotFound)

		// Nobody reads the news of a deleted channel, and they go away.
		kim.Open("/channels/" + number + "/delete").Is(200).Press("Delete the channel").Is(200)
		minh.Open(post).Is(404)
		minh.Open("/feed").Misses("The zebra comes")
		hears(t, site)
		minh.Open("/search?q=zebra").Misses("The zebra comes")
	})
}
