package full_test

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/tamnd/learn3/account"
	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

const (
	equations = "/math/L1/01-lines/01-equations"
	twoLines  = "/math/L1/01-lines/02-two-lines"
)

// made makes a link from the form on the page, and returns its path.
func made(t *testing.T, b *uitest.Browser, fields ...string) string {
	t.Helper()
	b.Press("Make the link", fields...).Is(200).Sees("Everybody with the link sees this card, and nothing else about your learning.")
	u, err := url.Parse(b.Link("Telegram"))
	if err != nil {
		t.Fatal(err)
	}
	at, err := url.Parse(u.Query().Get("url"))
	if err != nil || !strings.HasPrefix(at.Path, "/s/") {
		t.Fatalf("the link of the card is %q, %v", u.Query().Get("url"), err)
	}
	return at.Path
}

// A person shares a sentence, a chapter, a book and a week. The link shows the card and nothing else about them.
func TestCards(t *testing.T) {
	with(t, full.Options{SignUp: account.Open}, func(t *testing.T, site *full.Site, address string) {
		install(t, site)
		kim, lan, visitor := enter(t, site, address, "kim", "Kim"), enter(t, site, address, "lan", "Lan"), uitest.NewBrowser(t, address)
		kim.Script("/look", "zone", "UTC")

		// Nobody can share what they did not do.
		kim.Open("/share/card?kind=sentence&about=section:math/L1/01-lines/01-equations").Is(422).Sees("Write what you understood first.")
		kim.Open("/share/card?kind=chapter&about=section:math/L1/01-lines").Is(422).Sees("You did not read all of this yet.")
		kim.Open("/share/card?kind=week").Is(422).Sees("You have no day with work in this week.")
		kim.Open("/share/card?kind=other").Is(404)
		visitor.Open("/share/card?kind=week").Sees("Sign in")

		// A sentence, without the name.
		kim.Open(equations).Press("Mark as read").Is(200)
		kim.Open(equations).Press("Save", "text", "Two numbers and $c$ give a line.").Is(200).Click("Share").Is(200).Sees("Share what you learned", "My name", "Numbers").Misses("Sentence on the card")
		if status, header, _ := fetch(t, address+"/share/card/wide.png?kind=sentence&about=section:math/L1/01-lines/01-equations"); header.Get("Content-Type") == "image/png" {
			t.Errorf("a visitor gets the draft with %d", status)
		}
		link := made(t, kim, "name", "")
		visitor.Open(link).Is(200).Sees("Two numbers and c give a line.", "Lines in the plane", "1.1 The equation", "Somebody shared this", "Read this section", "Make an account").Misses("Kim", "@kim", "Follow", "Report")
		lan.Open(link).Is(200).Sees("To learn").Misses("Kim", "Follow", "Make an account")
		kim.Open(link).Is(200).Sees("Your links").Misses("To learn")
		visitor.Click("Read this section").Is(200).Sees("The equation")
		status, header, page := fetch(t, address+link)
		if status != http.StatusOK || !strings.Contains(header.Get("X-Robots-Tag"), "noindex") || strings.Contains(strings.ToLower(page), "kim") {
			t.Errorf("the page has the status %d and the tag %q, or the name", status, header.Get("X-Robots-Tag"))
		}
		for _, picture := range []string{regexp.MustCompile(`property="og:image" content="([^"]*)"`).FindStringSubmatch(page)[1], address + link + "/tall.png"} {
			if status, header, _ := fetch(t, picture); status != http.StatusOK || header.Get("Content-Type") != "image/png" {
				t.Errorf("%s: %d, %s", picture, status, header.Get("Content-Type"))
			}
		}
		if status, _, _ := fetch(t, address+link+"/other.png"); status != http.StatusNotFound {
			t.Errorf("a shape that does not exist gives %d", status)
		}

		// A later change of the note does not change the card.
		kim.Open(equations).Press("Save", "text", "Something else").Is(200)
		visitor.Open(link).Sees("Two numbers and c give a line.").Misses("Something else")

		// A chapter with the name, and then the book.
		kim.Open(twoLines).Press("Mark as read").Is(200)
		kim.Open(twoLines).Click("Share it").Is(200)
		chapter := made(t, kim)
		if got := kim.Value("text"); got != "I finished chapter 1, Lines, of the book Lines in the plane." {
			t.Errorf("the text is %q", got)
		}
		lan.Open(chapter).Is(200).Sees("Kim", "Lines", "Chapter 1, finished on", "2 sections", "Read this chapter").Press("Follow Kim").Is(200).Sees("Chapter 1").Misses("Follow Kim")
		lan.Open(chapter).Press("To learn").Is(200).Sees("On your list")
		kim.Open("/math/L1").Click("Share that you read it").Is(200)
		book := made(t, kim, "numbers", "")
		visitor.Open(book).Is(200).Sees("A whole book", "Lines in the plane", "Read this book").Misses("2 sections")

		// A week, with one of the sentences.
		kim.Open("/progress").Click("Share this week").Is(200).Sees("Sentence on the card")
		week := made(t, kim, "with", "1")
		visitor.Open(week).Is(200).Sees("The week to", "Something else", "1 day of learning", "2 sections").Misses("concept", "Read this")

		// Each person with the link can send it on, and only the owner has the list.
		lan.Open(chapter+"/share").Is(200).Sees("Other networks", "Everybody with the link sees this card").Misses("Your links")
		kim.Open("/settings").Click("Your links").Is(200).Sees("Something else", "Two numbers and c give a line.")
		kim.PressIn("Two numbers and c give a line.", "Turn off").Is(200).Sees("The link is off.").Misses("Two numbers and c")
		visitor.Open(link).Is(404).Sees("This link does not work any more.")
		lan.Open("/share/links").Is(200).Sees("You have no links.")

		// A moderator closes a card after a report.
		minh := enter(t, site, address, "minh", "Minh")
		lan.Open(equations).Press("Mark as read").Is(200)
		lan.Open(equations).Press("Save", "text", "Buy my watches").Is(200).Click("Share").Is(200)
		bad := made(t, lan)
		minh.Open(bad).Click("Report").Is(200).Sees("Buy my watches").Press("Send", "reason", "spam").Is(200)
		kim.Open("/moderation/queue").Sees("Shared card").Click("Buy my watches").Is(200).Misses(strings.TrimPrefix(bad, "/s/")).Press("Save", "kind", "hide", "reason", "This is an advertisement.").Is(200)
		minh.Open(bad).Is(404)
		lan.Open(bad).Is(200).Sees("A moderator closed this link.")
	})
}
