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

// invitation returns the path of the invite that the sheet on the page has.
func invitation(t *testing.T, b *uitest.Browser) string {
	t.Helper()
	u, err := url.Parse(b.Link("Telegram"))
	if err != nil {
		t.Fatal(err)
	}
	at, err := url.Parse(u.Query().Get("url"))
	if err != nil || !strings.HasPrefix(at.Path, "/join/") {
		t.Fatalf("the link of the invite is %q, %v", u.Query().Get("url"), err)
	}
	return at.Path
}

var previewPicture = regexp.MustCompile(`property="og:image" content="([^"]*)"`)

// A person sends an invite with one press. The friend sees who invites and what the group reads, makes an account, and stands in the group.
func TestInvite(t *testing.T) {
	with(t, full.Options{SignUp: account.Open}, func(t *testing.T, site *full.Site, address string) {
		install(t, site)
		kim, visitor := enter(t, site, address, "kim", "Kim"), uitest.NewBrowser(t, address)
		kim.Open("/groups/new").Press("Make the group", "name", "Lines together", "template", "circle").Is(200)
		page := kim.URL
		kim.Open(page).Press("Invite people").Is(200).Sees("10 more people can join with this link", "Learn with us in the group Lines together.", "Save picture", "Other networks").Misses("New post")
		link := invitation(t, kim)
		if kim.Open(page).Press("Invite people"); invitation(t, kim) != link {
			t.Error("each press makes a new invite")
		}
		kim.Click("Open the group").Is(200).Sees("Lines together")
		visitor.Open(link).Is(200).Sees("Kim invites you to this group", "Lines together", "1 member").Misses("The group reads now")

		// With a goal, the invite says what the group reads.
		kim.Open(page+"/goal?book=volume:math/L1").Press("Save", "thing", "section:math/L1/01-lines", "until", "").Is(200)
		kim.Open(link + "/share").Is(200).Sees("Read chapter 1, Lines, of Lines in the plane with us.")
		kim.Open(link).Is(200).Sees("You are in this group already", "The group reads now")
		visitor.Open(link).Is(200).Sees("The group reads now", "1 Lines", "Lines in the plane", "2 sections", "Make an account and join", "I have an account")
		status, header, text := fetch(t, address+link)
		if status != http.StatusOK || !strings.Contains(header.Get("X-Robots-Tag"), "noindex") {
			t.Errorf("the page has the status %d and the tag %q", status, header.Get("X-Robots-Tag"))
		}
		if !strings.Contains(text, `content="Kim invites you to Lines together"`) {
			t.Error("the preview does not say who invites")
		}
		found := previewPicture.FindStringSubmatch(text)
		if found == nil {
			t.Fatal("the invite has no picture")
		}
		for _, picture := range []string{found[1], address + link + "/square.png", address + link + "/tall.png"} {
			if status, header, _ := fetch(t, picture); status != http.StatusOK || header.Get("Content-Type") != "image/png" {
				t.Errorf("%s: %d, %s", picture, status, header.Get("Content-Type"))
			}
		}
		if status, _, _ := fetch(t, address+link+"/other.png"); status != http.StatusNotFound {
			t.Errorf("a shape that does not exist gives %d", status)
		}

		// A new person comes in with the sign-up.
		visitor.Click("Make an account and join").Is(200).Press("Make an account", "handle", "lan", "name", "Lan", "password", "correct horse battery", "year", "1990").Is(200)
		if visitor.URL != page {
			t.Errorf("the sign-up leads to %s, want %s", visitor.URL, page)
		}
		visitor.Sees("Lines together", "2 members")

		// A person with an account signs in and then joins.
		enter(t, site, address, "minh", "Minh")
		other := uitest.NewBrowser(t, address)
		other.Open(link).Click("I have an account").Is(200)
		if !strings.Contains(other.URL, "next=") {
			t.Errorf("the sign-in forgets the invite: %s", other.URL)
		}

		// A group with rules shows them before somebody comes in.
		kim.Open(page).Click("Change the group").Press("Save", "rules", "Be kind.").Is(200)
		guest := uitest.NewBrowser(t, address)
		guest.Open(link).Sees("Be kind.").Click("Make an account and join").Press("Make an account", "handle", "thu", "name", "Thu", "password", "correct horse battery", "year", "1990").Is(200).Sees("Be kind.", "I accept the rules")
		guest.Press("Join", "agree", "on").Is(200).Sees("3 members")

		// An invite that ended says nothing.
		kim.Open(page).Click("Open invites").Press("End").Is(200)
		for _, path := range []string{link, link + "/share", link + "/wide.png"} {
			if status, _, _ := fetch(t, address+path); status != http.StatusNotFound {
				t.Errorf("%s gives %d after the end of the invite", path, status)
			}
		}
	})
}

// At the end of a chapter, a person who learns alone can read the next one with a friend.
func TestFriend(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, address string) {
		install(t, site, twoChapters...)
		kim, lan := enter(t, site, address, "kim", "Kim"), enter(t, site, address, "lan", "Lan")
		kim.Open(equations).Misses("Read the next chapter with a friend").Press("Mark as read").Is(200)
		kim.Open(equations).Click("Read the next chapter with a friend").Is(200).Sees("Read with a friend", "2 Points", "1 section")
		kim.Press("Make the link", "name", " ").Is(422).Sees("The name is empty", "2 Points")
		kim.Press("Make the link", "name", "Kim and Lan", "show", "on").Is(200).Sees("1 more person can join with this link", "Read chapter 2, Points, of Lines in the plane with us.")
		link := invitation(t, kim)
		lan.Open(link).Is(200).Sees("Kim and Lan", "2 Points").Press("Join").Is(200).Sees("Kim and Lan", "2 members", "Chapter 2")
		uitest.NewBrowser(t, address).Open(link).Is(404)

		// The offer goes away for a person in a group, and the last chapter has no next one.
		kim.Open(equations).Misses("Read the next chapter with a friend")
		minh := enter(t, site, address, "minh", "Minh")
		minh.Open(twoLines).Press("Mark as read").Is(200)
		minh.Open(twoLines).Misses("with a friend")

		// The page of the groups has the same form for each chapter.
		minh.Open("/groups").Sees("Read with a friend").Click("Choose a chapter").Is(200).ClickOn("Lines in the plane").Is(200).Sees("1 Lines", "2 Points")
		minh.Press("Make the link").Is(422).Sees("Choose a chapter")
		minh.Press("Make the link", "thing", "section:math/L1/01-lines").Is(200).Sees("Read chapter 1, Lines, of Lines in the plane with us.")
		minh.Open("/groups/friend?chapter=section:math/L9/x").Is(404)
		uitest.NewBrowser(t, address).Open("/groups/friend").Sees("Password")
	})
}
