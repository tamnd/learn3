package full_test

import (
	"net/http"
	"path"
	"strings"
	"testing"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

// People tell what they understood and what they finished. Each kind has its own look, and what a person reads later stays closed.
func TestKindsOfPosts(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		const lines, meet = "/math/L1/01-lines/01-equations", "/math/L1/01-lines/02-two-lines"
		kim, lan, minh := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), enter(t, site, url, "minh", "Minh")

		// The form offers the sections of today, and the sentence from the book is in it.
		kim.Open("/feed").Is(200).Sees("Following").Misses("You read today")
		kim.Open(lines).Press("Mark as read").Is(200)
		kim.Open(lines).Press("Save", "text", "Two numbers and a constant give a line.").Is(200)
		kim.Open("/feed").Sees("You read today:").ClickOn("1.1 The equation").Is(200).Sees("What you understood", "Lines in the plane")
		if got := kim.Value("text"); got != "Two numbers and a constant give a line." {
			t.Errorf("the form begins with %q", got)
		}
		kim.Press("Post", "text", strings.Repeat("a", 501)).Is(422).Sees("Write at most 500 characters about what you understood, and this has 501.", "Lines in the plane")
		kim.Press("Post", "text", "A line is an equation.").Is(200)
		kim.Open("/feed").Sees("Kim", "understood", "A line is an equation.", "1.1 The equation", "Lines in the plane").Misses("This is about a section")

		// A person who does not read the book sees the sentence and can put the section on their list.
		lan.Open("/feed/all").Is(200).Sees("A line is an equation.", "To learn").Misses("This is about a section")
		lan.Press("To learn").Is(200).Sees("On your list").Misses("To learn")
		if !strings.Contains(lan.URL, "/feed/all#p") {
			t.Errorf("the button leads to %s", lan.URL)
		}
		// One who reads the book and is not there yet opens it when they want. On the page of the post it is open.
		minh.Open("/math/L1/01-lines").Press("Mark as read").Is(200)
		minh.Open("/feed/all").Sees("This is about a section that you read later. Show it")
		minh.Click("now").Is(200).Misses("This is about a section").Sees("A line is an equation.")
		uitest.NewBrowser(t, url).Open("/feed").Is(200).Sees("A line is an equation.").Misses("To learn", "This is about a section")

		// Nobody can say that they finished a chapter before they read all of it.
		kim.Open("/posts/new?kind=finished&about=section:math/L1/01-lines").Is(422).Sees("You did not read all of this yet.")
		kim.Open(meet).Press("Mark as read").Is(200)
		kim.Open(meet).Sees("Chapter 1 is finished").Click("Share it").Is(200).Click("New post").Is(200).Sees("Tell that you finished it", "Chapter 1, Lines", "2 sections", "2 concepts", "in 1 day")
		kim.Press("Post").Is(200)
		kim.Open("/posts/new?kind=finished&about=volume:math/L1").Is(200).Sees("Lines in the plane").Press("Post", "text", "It was worth it.").Is(200)
		// Only one of them is large on one day.
		lan.Open("/feed/all").Sees("finished a book", "It was worth it.", "finished a chapter", "Chapter 1, Lines")
		if n := strings.Count(lan.Text, "in 1 day"); n != 1 {
			t.Errorf("%d posts about a finished work are large", n)
		}

		// Well done is one click, and nobody says it about their own post.
		lan.PressIn("It was worth it.", "Well done").Is(200).Sees("It was worth it.")
		post := kim.Open("/feed").Click("now").Is(200).Sees("1 person says it").URL
		if got := kim.Script("/react", "object", "post:"+path.Base(post), "add", "well"); got != http.StatusForbidden {
			t.Errorf("a person praises their own post with the status %d", got)
		}
		lan.Open("/feed/all").Click("Following").Is(200).Sees("Groups").Click("Near your study").Is(200).Sees("Groups")
	})
}

// Questions and articles are in the feed between the posts, and an empty feed shows people to follow.
func TestFeedOfAll(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		const lines = "/math/L1/01-lines/01-equations"
		kim, lan, minh := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), enter(t, site, url, "minh", "Minh")

		kim.Open("/posts/new").Press("Post", "text", "The first post").Is(200)
		kim.Open("/threads/new?about=section:math/L1/01-lines/01-equations").Press("Ask", "title", "Why two numbers?", "tried", "I took one number, and it gives a point.").Is(200)
		question, _, _ := strings.Cut(kim.URL, "?")
		kim.Open("/articles/new").Press("Done", "title", "Lines and points", "text", "A line has many points.").Is(200).Click("Publish").Press("Publish now").Is(200)
		if err := site.App.Bus().Drain(t.Context()); err != nil {
			t.Fatal(err)
		}

		lan.Open("/feed/all").Is(200).Sees("Kim", "asks", "Why two numbers?", "Tried so far", "I took one number", "1.1 The equation", "To learn", "Answer", "Lines and points", "A line has many points.", "The first post")
		at := -1
		for _, s := range []string{"Lines and points", "Why two numbers?", "The first post"} {
			next := strings.Index(lan.Text, s)
			if next <= at {
				t.Errorf("%q is not in its place in the feed", s)
			}
			at = next
		}
		lan.Click("Why two numbers?").Is(200)
		if lan.URL != question {
			t.Errorf("the title leads to %s, not %s", lan.URL, question)
		}
		lan.Press("Answer", "text", "A point is not a line.").Is(200)
		lan.Open("/feed/all").Sees("1 answer")

		// Minh follows nobody and reads no book, so there is nobody to show. After the first section, Kim is there.
		minh.Open("/feed").Is(200).Sees("There is nothing here yet").Misses("People who write about your books")
		minh.Open(lines).Press("Mark as read").Is(200)
		minh.Open("/feed").Sees("People who write about your books", "Kim", "Writes about Lines in the plane").Misses("There is nothing here yet")
		minh.Press("Post", "text", "I start today.").Is(200)
		minh.Open("/feed").Sees("I start today.", "People who write about your books")
		minh.Press("Follow").Is(200).Sees("Why two numbers?", "Lines and points", "The first post").Misses("People who write about your books")
		// Near the study of Minh is the next section.
		lan.Open("/threads/new?about=section:math/L1/01-lines/02-two-lines").Press("Ask", "title", "Where do they meet?", "tried", "I drew both lines.").Is(200)
		if err := site.App.Bus().Drain(t.Context()); err != nil {
			t.Fatal(err)
		}
		minh.Open("/feed/near").Is(200).Sees("Where do they meet?").Misses("Why two numbers?")
		uitest.NewBrowser(t, url).Open("/feed").Is(200).Sees("Why two numbers?", "Lines and points").Misses("To learn")
	})
}
