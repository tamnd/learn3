package full_test

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"image"
	"image/png"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path"
	"strconv"
	"strings"
	"testing"

	"github.com/tamnd/learn3/account"
	"github.com/tamnd/learn3/account/keytest"
	"github.com/tamnd/learn3/blob"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/mail/mailtest"
	"github.com/tamnd/learn3/ui/uitest"
)

const secret = "a long secret of nobody"

// each runs the full site on each database.
func each(t *testing.T, fn func(t *testing.T, site *full.Site, url string)) {
	with(t, full.Options{NoLimits: true}, fn)
}

func with(t *testing.T, opt full.Options, fn func(t *testing.T, site *full.Site, url string)) {
	withDB(t, opt, func(t *testing.T, _ *db.DB, site *full.Site, url string) { fn(t, site, url) })
}

func withDB(t *testing.T, opt full.Options, fn func(t *testing.T, d *db.DB, site *full.Site, url string)) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		site, url := serve(t, d, opt)
		fn(t, d, site, url)
	})
}

// serve starts a site on a database, with the account of Kim.
func serve(t *testing.T, d *db.DB, opt full.Options) (site *full.Site, url string) {
	files, err := blob.NewFolder(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { files.Close() })
	opt.DB, opt.Files, opt.Log, opt.Name, opt.Insecure = d, files, slog.New(slog.DiscardHandler), "Test site", true
	site, err = full.New(opt)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := site.App.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := site.Accounts.Add(t.Context(), "kim", "Kim", secret, account.Owner); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(site.App.Handler())
	t.Cleanup(func() {
		srv.Close()
		srv = nil // The package testing keeps this function until all tests end, and a site has many templates in memory.
	})
	return site, srv.URL
}

func TestWords(t *testing.T) { uitest.Words(t, "pages") }

// Two people do here all that a person can do with an account, each in one browser and without JavaScript.
func TestTwoPeople(t *testing.T) {
	each(t, func(t *testing.T, _ *full.Site, url string) {
		kim, lan := uitest.NewBrowser(t, url), uitest.NewBrowser(t, url)

		// A page for members sends a visitor to the sign-in and back.
		kim.Open("/settings/invites").Is(200).Sees("Password")
		kim.Press("Sign in", "handle", "@kim", "password", "wrong wrong wrong").Is(401)
		if kim.Value("handle") != "@kim" {
			t.Error("the form lost the user name")
		}
		kim.Press("Sign in", "password", secret).Is(200).Sees("You have no open invites.")
		kim.Press("Make an invite", "uses", "0").Is(422)
		kim.Press("Make an invite", "uses", "1").Is(200).Sees("The invite is ready", "1 person can still use it.")
		invite := kim.Copy("copy")

		lan.Open(invite).Is(200)
		lan.Press("Make an account", "handle", "lan", "name", "Lan", "password", "short", "year", "1990").Is(422)
		if lan.Value("invite") == "" || lan.Value("name") != "Lan" {
			t.Error("the form lost its fields")
		}
		lan.Press("Make an account", "password", secret).Is(200).Sees("What do you want to learn?")
		uitest.NewBrowser(t, url).Open(invite).Press("Make an account", "handle", "bot", "name", "B", "password", secret, "year", "1990").Is(422)

		lan.Open("/settings").Press("Save", "bio", "I learn **groups**.\r\n\r\nNow $x^2$ and @kim.", "approves", "on").Is(200).Sees("Your profile is saved.")
		if got := lan.Value("bio"); got != "I learn **groups**.\n\nNow $x^2$ and @kim." {
			t.Errorf("the bio is %q", got)
		}

		kim.Open("/@Lan").Is(200).Sees("I learn groups.", "@lan")
		if !strings.HasSuffix(kim.URL, "/@lan") {
			t.Errorf("the page is at %s", kim.URL)
		}
		kim.Press("Ask to follow").Sees("Take the request back")
		lan.Open("/settings/people").Click("Waiting for you 1").Sees("Kim")
		lan.PressIn("Kim", "Accept").Sees("There is nobody in this list.")
		kim.Open("/@lan").Sees("Unfollow")
		lan.Open("/@kim").Sees("follows you", "staff").Press("Follow").Sees("Unfollow")
		kim.Open("/settings/people").Sees("You follow 1", "Followers 1").PressIn("Lan", "Unfollow").Sees("You follow 0")

		// The end of a mute is not the end of a block, and a block hides both.
		lan.Open("/@kim").Press("Mute").Press("End the mute").Press("Block").Sees("You do not see each other.")
		kim.Open("/@lan").Is(404)
		lan.Open("/settings/people?list=blocked").PressIn("Kim", "End the block").Sees("There is nobody in this list.")
		kim.Open("/@lan").Is(200)

		kim.Open("/settings/tokens").Press("Make a token", "name", "nightly").Is(422)
		kim.Press("Make a token", "scope", "people:read").Is(200).Sees("This is the new token")
		if n := len(kim.Copy("copy")); n < 20 {
			t.Errorf("the token has %d characters", n)
		}
		kim.Open("/settings/tokens").Misses("This is the new token").PressIn("nightly", "End").Sees("does not work any more").Misses("nightly")

		// The second browser of Lan ends when the password changes in the first.
		phone := uitest.NewBrowser(t, url)
		phone.Open("/signin").Press("Sign in", "handle", "lan", "password", secret).Is(200)
		lan.Open("/settings/security").Sees("Firefox", "this one")
		lan.Press("Change the password", "old", "no", "password", "another long secret").Is(422)
		lan.Press("Change the password", "old", secret, "password", "another long secret").Sees("The password is new")
		phone.Open("/settings").Sees("Password")

		lan.Open("/settings/leave").Press("Leave", "password", secret).Is(422)
		lan.Press("Leave", "password", "another long secret").Is(200).Sees("You left")
		lan.Open("/").Sees("Sign in")
		kim.Open("/@lan").Is(404)
		lan.Open("/signin").Press("Sign in", "handle", "lan", "password", "another long secret").Is(200)
		kim.Open("/@lan").Is(200)

		kim.Press("Sign out").Sees("Sign in")
		kim.Open("/settings").Sees("Password")
	})
}

// enter makes a browser of a person who has an account.
func enter(t *testing.T, site *full.Site, url, handle, name string) *uitest.Browser {
	t.Helper()
	if handle != "kim" {
		if _, err := site.Accounts.Add(t.Context(), handle, name, secret, account.Member); err != nil {
			t.Fatal(err)
		}
	}
	b := uitest.NewBrowser(t, url)
	return b.Open("/signin").Press("Sign in", "handle", handle, "password", secret).Is(200)
}

// Two people write, answer, quote, change and delete here, and a visitor reads.
func TestPosts(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim, lan := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan")
		visitor := uitest.NewBrowser(t, url)
		visitor.Open("/feed").Is(200).Sees("There is nothing here yet").Misses("Following")
		visitor.Open("/posts/new").Sees("Password")

		// The preview does not publish, and an empty post stays in the form.
		kim.Open("/feed").Press("Preview", "text", "A **short** proof of\r\n\r\n- one\r\n- two").Is(200).Sees("A short proof of")
		if got := kim.Value("text"); got != "A **short** proof of\n\n- one\n- two" {
			t.Errorf("the text is %q", got)
		}
		visitor.Open("/feed").Misses("short")
		kim.Press("Post", "text", " ").Is(422).Sees("The post is empty.")
		kim.Press("Post", "text", "What is $x^2$ for @lan?").Is(200).Sees("What is", "Your post is here.")
		kim.Press("Post", "text", "Only for some people", "audience", "followers").Is(200).Sees("Only for some people")
		visitor.Open("/feed").Is(200).Sees("What is", "@kim").Misses("Only for some people")
		lan.Open("/feed").Misses("What is").Click("Everybody").Sees("What is").Misses("Only for some")
		lan.Open("/@kim").Sees("What is").Misses("Only for some").Press("Follow")
		lan.Open("/@kim").Sees("Only for some people", "followers")
		lan.Open("/feed").Sees("What is", "Only for some people")

		// A talk has its answers in the order of time, and an answer to an answer names the person.
		lan.Open("/@kim").ClickIn("What is", "Reply, 0 replies").Is(200)
		talk, _, _ := strings.Cut(lan.URL, "#")
		lan.Press("Reply", "text", "It is a **square**.").Is(200).Sees("It is a square.")
		if !strings.Contains(lan.URL, "#p") {
			t.Errorf("the reply is at %s", lan.URL)
		}
		kim.Open(talk).Sees("It is a square.").ClickIn("It is a square", "Reply, 0 replies").Is(200).Sees("What is", "1 reply", "It is a square.", "Answer to @lan")
		kim.Click("Answer to all").Is(200).Misses("Answer to @lan").ClickIn("It is a square", "Reply, 0 replies")
		kim.Press("Reply", "text", "Thank you").Is(200).Sees("Thank you", "Answer to @lan")
		visitor.Open(talk).Sees("Thank you", "Sign in to reply")

		// The quote keeps the text that it quoted.
		lan.Open(talk).ClickIn("What is", "Quote").Is(200).Sees("What is")
		lan.Press("Post", "text", "Look at this").Is(200).Sees("Look at this", "What is")
		kim.Open(talk).ClickIn("What is", "Edit").Is(200).Press("Save", "text", "What is a square?").Is(200).Sees("What is a square?", "edited")
		visitor.Open("/feed").Sees("Look at this", "The author changed the text after this.")
		visitor.Open(talk).Click("edited").Is(200).Sees("What is a square?", "for @lan?")

		// Another window has the old version. The page shows the new text and keeps what the person wrote.
		kim.Open(talk).ClickIn("What is", "Edit").Press("Save", "text", "A third text", "version", "1").Is(409).Sees("The text now", "What is a square?")
		if got := kim.Value("text"); got != "A third text" {
			t.Errorf("the text is %q", got)
		}
		kim.Press("Save").Is(200).Sees("A third text")

		visitor.Open(talk).Misses("Edit", "Delete")
		lan.Open(talk + "/edit").Is(403)
		lan.Open(talk + "/delete").Is(403)
		kim.ClickIn("A third text", "Delete").Is(200).Sees("Delete this post?").Press("Delete").Is(200).Sees("The post is deleted.")
		visitor.Open(talk).Is(200).Sees("This post was deleted.", "It is a square.").Misses("A third text")
		visitor.Open("/feed").Sees("You cannot see this post, or it was deleted.")
		visitor.Open("/posts/123456789").Is(404)
		visitor.Open("/posts/new?reply=x").Sees("Password")
		kim.Open("/posts/new?reply=x").Is(404)
		kim.Open("/posts/new?about=user:@nobody").Is(422)
	})
}

// Two people react to the texts of each other without a script.
func TestReactions(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim, lan := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan")
		visitor := uitest.NewBrowser(t, url)
		kim.Open("/feed").Press("Post", "text", "What is a group?")
		lan.Open("/feed/all").PressIn("What is a group", "👍").Is(200).Sees("👍 1")
		if !strings.Contains(lan.URL, "/feed/all#p") {
			t.Errorf("after a reaction the page is %s", lan.URL)
		}
		lan.PressIn("What is a group", "🎉").Sees("👍 1", "🎉 1").PressIn("What is a group", "👍 1").Sees("🎉 1").Misses("👍 1")
		kim.Open("/feed/all").PressIn("What is a group", "🎉 1").Sees("🎉 2")
		visitor.Open("/feed/all").Sees("🎉 2").Misses("Who reacted", "👍")

		// Only an answer can help, and its author sees whom.
		lan.ClickIn("What is a group", "Reply, 0 replies").Misses("This helped me").Press("Reply", "text", "A set with an operation").Misses("This helped me")
		talk, _, _ := strings.Cut(lan.URL, "?")
		kim.Open(talk).PressIn("A set with", "This helped me").Is(200).Sees("Helped 1 person").Misses("This helped me")
		visitor.Open(talk).Sees("Helped 1 person")
		kim.ClickIn("A set with", "Who reacted").Is(200).Sees("There is no reaction that you can see.")
		lan.Open(talk).ClickIn("A set with", "Who reacted").Is(200).Sees("Kim", "It helped")
		kim.Open(talk).PressIn("A set with", "Helped 1 person").Sees("This helped me").Misses("Helped 1")
		lan.Open("/@kim").PressIn("What is a group", "💡").Sees("💡 1")
		if !strings.Contains(lan.URL, "/@kim") {
			t.Errorf("after a reaction the page is %s", lan.URL)
		}

		visitor.Open("/reactions?object=user:x").Is(404)
		visitor.Open("/reactions?object=%22").Is(404)
	})
}

// A poll works without a script: the form shows its fields after one more page.
func TestPolls(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim, lan := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan")
		visitor := uitest.NewBrowser(t, url)
		kim.Open("/feed").Press("Add a poll", "text", "Which proof do you like?").Is(200)
		if got := kim.Value("text"); got != "Which proof do you like?" {
			t.Errorf("the text is %q", got)
		}
		kim.Press("Post", "choice", "By **induction**", "choice", "").Is(422).Sees("A poll has 2 to 5 choices, and this one has 1.")
		kim.Press("Post", "choice", "By **induction**", "choice", "", "choice", "With $x^2$", "choice", "", "days", "1").Is(200)
		kim.Sees("Which proof do you like?", "By induction", "0%", "0 votes", "1 day left")

		visitor.Open("/feed").Sees("By induction", "Sign in to vote").Misses("%")
		lan.Open("/feed/all").Misses("%").PressIn("Which proof", "By induction").Is(200).Sees("100%", "Your vote", "1 vote")
		if !strings.Contains(lan.URL, "/feed/all#p") {
			t.Errorf("after a vote the page is %s", lan.URL)
		}
		kim.Open("/feed").Sees("100%").Misses("Your vote").ClickIn("Which proof", "Edit").Misses("Add a poll")
		lan.Open("/feed/all").ClickIn("Which proof", "Quote").Is(200).Sees("This post has a poll.").Misses("Add a poll")
		kim.Open("/feed").Press("Add a poll").Press("Take the poll out").Press("Post", "text", "No poll here").Is(200).Sees("No poll here")
	})
}

// Kim makes a list and Lan finds it, follows another one, and leaves.
func TestLists(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim, lan := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan")
		minh, visitor := enter(t, site, url, "minh", "Minh"), uitest.NewBrowser(t, url)
		lan.Open("/feed").Press("Post", "text", "A knot is a circle in space")
		minh.Open("/feed").Press("Post", "text", "Groups are symmetries")

		kim.Open("/lists").Is(200).Sees("A list has its own timeline").Click("New list").Press("Make the list", "name", "  ").Is(422).Sees("The name is empty")
		kim.Press("Make the list", "name", "Topology", "about", "Knots and surfaces").Is(200).Sees("Topology", "There is nobody on this list")
		people := kim.URL
		page := strings.TrimSuffix(people, "/people")
		kim.Press("Add", "handle", "nobody_here").Is(422).Sees("There is no person with this user name")
		if got := kim.Value("handle"); got != "nobody_here" {
			t.Errorf("the form has the user name %q", got)
		}
		kim.Press("Add", "handle", " @Lan ").Is(200).Sees("Lan")
		kim.Open(page).Sees("Knots and surfaces", "A knot is a circle", "1 person", "Private").Misses("Groups are symmetries", "Follow")
		lan.Open(page).Is(404)
		lan.Open("/lists").Misses("Topology")

		// From the page of a person, for a list that is there and for a new one.
		kim.Open("/@minh").Click("Add to a list").Is(200).PressIn("Topology", "Add").Is(200).Sees("Remove")
		if !strings.HasSuffix(kim.URL, "/people/minh/lists") {
			t.Errorf("after the button the page is %s", kim.URL)
		}
		kim.PressIn("Topology", "Remove").Misses("Remove").Click("New list").Sees("starts with @minh").Press("Make the list", "name", "Algebra", "who", "public").Is(200).Sees("Groups are symmetries", "1 person").Misses("Private")
		algebra := kim.URL
		kim.Open(page).Click("Change the list").Press("Save", "name", "Topology and knots", "who", "public").Is(200).Sees("Topology and knots").Misses("Private")

		visitor.Open("/@kim").Click("Lists").Is(200).Sees("Topology and knots", "Algebra").Misses("New list").Click("Topology and knots 1 person").Is(200).Sees("by Kim", "A knot is a circle").Misses("Follow", "Leave")
		visitor.Open(people).Is(200).Sees("Lan").Misses("Remove")
		lan.Open(algebra).Press("Follow").Is(200).Sees("Unfollow").Misses("Leave the list")
		lan.Open("/lists").Sees("Lists that you follow", "Algebra", "Lists that you are on", "Topology and knots")
		lan.Open(algebra).Press("Unfollow").Misses("Unfollow")

		lan.Open(page).Click("Leave the list").Sees("Kim cannot add you again").Press("Leave the list").Is(200).Sees("There is nobody on this list").Misses("A knot is a circle")
		kim.Open(people).Press("Add", "handle", "lan").Is(403).Sees("left the list")
		lan.Open(page + "/edit").Is(403)
		lan.Open(page + "/delete").Is(404)
		kim.Open(page + "/leave").Is(404)
		kim.Open(page).Click("Delete").Sees("goes away for everybody").Press("Delete").Is(200).Sees("Algebra").Misses("Topology")
		kim.Open(page).Is(404)

		// A block hides the lists of both.
		minh.Open("/@kim").Press("Block").Misses("Add to a list")
		minh.Open("/people/kim/lists").Is(404)
		minh.Open(algebra).Is(404)
		visitor.Open("/lists/zz!").Is(404)
	})
}

func TestTags(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim, lan, visitor := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), uitest.NewBrowser(t, url)
		visitor.Open("/tags").Is(200).Sees("Nobody used a tag")
		kim.Open("/feed").Press("Post", "text", "A knot is a circle in space #Knots #Topology").Is(200)
		lan.Open("/feed/all").ClickIn("A knot", "Reply, 0 replies").Press("Reply", "text", "Is a line a knot? #knots").Is(200)
		lan.Open("/feed").Press("Post", "text", "For my followers #knots", "audience", "followers").Is(200)
		if err := site.App.Bus().Drain(t.Context()); err != nil {
			t.Fatal(err)
		}

		visitor.Open("/feed").Click("#Knots").Is(200).Sees("A knot is a circle", "Is a line a knot?", "Answer to @kim").Misses("For my followers", "Write a post")
		if !strings.HasSuffix(visitor.URL, "/tags/knots") {
			t.Errorf("the page of the tag is %s", visitor.URL)
		}
		visitor.Open("/tags/KNOTS")
		if !strings.HasSuffix(visitor.URL, "/tags/knots") {
			t.Errorf("another form of the tag is at %s", visitor.URL)
		}
		visitor.Open("/tags").Is(200).Sees("#knots 2 people", "#topology 1 person")
		visitor.Open("/tags/algebra").Is(200).Sees("There is nothing with this tag")
		visitor.Open("/tags/12").Is(404).Sees("A tag is one word")
		lan.Open("/tags/knots").Sees("For my followers").Click("Write a post").Is(200)
		if got := lan.Value("text"); got != "#knots " {
			t.Errorf("the form starts with %q", got)
		}

		lan.Open("/@kim").Press("Block")
		lan.Open("/tags/knots").Sees("Is a line a knot?").Misses("A knot is a circle")
		kim.Open("/tags").Sees("#knots 1 person")
	})
}

// A member reports a post, moderators decide, and the author asks for another look.
func TestModeration(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim, lan, minh := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), enter(t, site, url, "minh", "Minh")
		visitor := uitest.NewBrowser(t, url)
		visitor.Open("/feed").Click("Moderation").Is(200).Sees("There were no reports yet.")

		lan.Open("/feed").Press("Post", "text", "Kim is a fool #knots", "audience", "followers").Is(200)
		lan.Open("/feed").Press("Post", "text", "Buy my pills").Is(200)
		minh.Open("/@lan").Press("Follow")
		minh.Open("/feed").Misses("Reports to read").ClickIn("Kim is a fool", "Report").Is(200).Sees("What is wrong?", "Kim is a fool")
		minh.Press("Send", "reason", "other").Is(422)
		minh.Press("Send", "reason", "attack", "note", "This is not kind.").Is(200).Sees("The moderators have your report")
		minh.Click("Go back").Is(200)
		if !strings.Contains(minh.URL, "/feed#p") {
			t.Errorf("the way back goes to %s", minh.URL)
		}
		minh.Open("/moderation").Sees("Your reports", "Kim is a fool", "Nobody has read it yet")
		minh.Open("/moderation/queue").Is(403)
		lan.Open("/feed").Misses("Report")

		// Kim does not follow Lan, so only the report shows the post to Kim.
		kim.Open("/feed/all").Misses("Kim is a fool").Click("Reports to read").Is(200).Sees("Kim is a fool", "@lan", "1 report")
		kim.Click("Kim is a fool #knots").Is(200).Sees("An attack on a person", "This is not kind.", "@minh", "You are the first moderator who opens this.")
		page := kim.URL
		kim.Press("Save", "kind", "hide", "reason", "").Is(422)
		kim.Press("Save", "kind", "hide", "reason", "Do not call people names.").Is(200).Sees("The decision is in the record.", "There is nothing to read.")
		kim.Click("Decided").Sees("Kim is a fool")

		minh.Open("/feed").Misses("Kim is a fool")
		minh.Open("/moderation").Sees("A moderator did something about it")
		lan.Open("/feed").Sees("A moderator wrote to you.", "Kim is a fool", "so only you see it").Click("A moderator wrote to you. Read the message.")
		lan.Is(200).Sees("A moderator hid your text.", "Do not call people names.").Misses("@kim")
		lan.Open("/feed").Misses("A moderator wrote to you.")
		lan.Open("/moderation").Press("Send", "text", "It was a joke.").Is(200).Sees("The moderators will look at it again.")

		// Kim took the action. There is no other moderator, so Kim answers.
		kim.Open("/moderation/queue").Sees("Requests for another look").Click("Kim is a fool #knots").Sees("It was a joke.", "opened this", "hid the text")
		kim.Press("Take the action back", "why", "I see it now.").Is(200).Sees("The decision is in the record.")
		minh.Open("/feed").Sees("Kim is a fool")
		lan.Open("/moderation").Sees("Everybody can see your text again.", "I see it now.")

		// Lan cannot write for some days.
		kim.Open(strings.TrimPrefix(page, url)).Press("Save", "kind", "mute", "days", "3", "reason", "Wait a little.").Is(200)
		lan.Open("/feed").Press("Post", "text", "One more").Is(403).Sees("Wait a little.")
		if got := lan.Value("text"); got != "One more" {
			t.Errorf("the form lost the text and has %q", got)
		}

		// The account ends, and Lan asks for another look with the password.
		minh.Open("/@lan").Click("Report").Press("Send", "reason", "spam").Is(200)
		kim.Open("/moderation/queue").Click("@lan").Is(200).Sees("Other reports about this person")
		kim.Press("Save", "kind", "close", "reason", "This account sells pills.").Is(200)
		lan.Open("/settings").Sees("Password")
		minh.Open("/@lan").Is(404)
		lan.Open("/signin").Press("Sign in", "handle", "lan", "password", secret).Is(403).Sees("This account sells pills.")
		lan.Click("Ask the moderators to look again").Press("Send", "handle", "lan", "password", "no no no no no", "text", "I am a person").Is(401)
		lan.Press("Send", "password", secret).Is(200).Sees("The moderators will look at it again.")
		kim.Open("/moderation/queue").Click("@lan").Sees("I am a person").Press("Take the action back", "why", "Welcome back.").Is(200)
		lan.Open("/signin").Press("Sign in", "handle", "lan", "password", secret).Is(200)
		lan.Open("/moderation").Sees("Your account is open again.")
		visitor.Open("/moderation").Sees("Reports", "Accounts closed", "Decisions taken back").Misses("Welcome back.")
	})
}

// The filter brings a text to the moderators, and nobody has to report it.
func TestFilter(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim, lan := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan")
		lan.Open("/moderation/sites").Is(403)
		kim.Open("/moderation/queue").Click("Sites").Is(200).Sees("There is no site on the list.")
		kim.Press("Add", "host", "pills").Is(422).Sees("as example.com")
		kim.Press("Add", "host", "https://pills.example/buy").Is(200).Sees("pills.example", "@kim")

		lan.Open("/feed").Press("Post", "text", "I feel good, see https://shop.pills.example").Is(200)
		if err := site.App.Bus().Drain(t.Context()); err != nil {
			t.Fatal(err)
		}
		lan.Open("/feed").Sees("I feel good").Misses("A moderator wrote to you.")
		kim.Open("/moderation/queue").Click("I feel good, see https://shop.pills.example").Is(200).Sees("A link to pills.example", "Found by the filter")
		kim.Press("Save", "kind", "remove", "reason", "This is an advertisement.").Is(200)
		uitest.NewBrowser(t, url).Open("/moderation").Sees("Texts that the filter found1", "Texts deleted1")
		kim.Open("/moderation/sites").PressIn("pills.example", "Remove").Is(200).Sees("There is no site on the list.")
	})
}

func drawing(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// A browser without a script sends the files with the form. The form comes back, so that the person can describe them.
func TestPictures(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim, visitor := enter(t, site, url, "kim", "Kim"), uitest.NewBrowser(t, url)
		picture := func(b *uitest.Browser, alt string, want int) {
			t.Helper()
			if kind, status := b.Picture(alt); status != want || want == 200 && kind != "image/png" {
				t.Errorf("the picture %q has the status %d and the type %s", alt, status, kind)
			}
		}
		kim.Open("/feed").Attach("files", []byte("no picture")).Press("Post", "text", "Look").Is(422).Sees("is not a picture")
		kim.Attach("files", drawing(t, 300, 200)).Attach("files", drawing(t, 50, 90)).Press("Post").Is(200).Sees("The pictures are here.")
		if kim.Value("text") != "Look" {
			t.Errorf("the text is %q", kim.Value("text"))
		}
		picture(kim, "", 200)
		kim.Press("Preview", "alt", "a triangle", "alt", "").Is(200)
		if kim.Value("alt") != "a triangle" {
			t.Errorf("the description is %q", kim.Value("alt"))
		}
		kim.Press("Post").Is(200).Sees("Look", "a triangle", "Picture 2")
		visitor.Open(kim.URL).Sees("a triangle")
		picture(visitor, "a triangle", 200)
		picture(visitor, "Picture 2", 200)

		kim.ClickIn("Look", "Edit").Is(200).Press("Save", "text", "", "alt", "a square", "alt", "a line").Is(200).Sees("a square", "a line").Misses("Look", "a triangle")
		kim.ClickIn("a square", "Quote").Is(200).Press("Post", "text", "Again").Is(200).Sees("Again", "a square")

		// One picture is taken out of the form, and five are too many.
		kim.Open("/posts/new").Attach("files", drawing(t, 20, 20)).Press("Post", "text", "One").Is(200).Press("Remove").Is(200)
		for range 5 {
			kim.Attach("files", drawing(t, 20, 20))
		}
		kim.Press("Post").Is(422).Sees("at most 4 pictures")
		kim.Press("Post", "audience", "followers").Is(200).Sees("One").Misses("Picture 1")

		// A post for followers keeps its picture for them.
		kim.Open("/posts/new").Attach("files", drawing(t, 20, 20)).Press("Post", "audience", "followers").Is(200)
		kim.Press("Post", "alt", "a secret").Is(200)
		picture(kim, "a secret", 200)
		kim.ClickIn("a secret", "Reply, 0 replies")
		visitor.Open(strings.Split(kim.URL, "#")[0]).Is(404)
		visitor.Open("/feed").Sees("a square").Misses("a secret")

		visitor.Open(url + "/feed")
		kim.Open("/feed").ClickIn("Again", "Delete").Press("Delete")
		kim.Open("/feed").ClickIn("a square", "Delete").Sees("a square").Press("Delete")
		picture(visitor, "a square", 404)
	})
}

func TestLongTimeline(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim := enter(t, site, url, "kim", "Kim")
		long := strings.Repeat("A long line of a proof that goes on. ", 30)
		kim.Open("/feed").Press("Post", "text", long).Is(200).Sees("Show all of it")
		kim.Click("Show all of it").Is(200).Misses("Show all of it")
		for i := range 51 {
			kim.Open("/posts/new").Press("Post", "text", "Number "+strconv.Itoa(i)).Is(200)
		}
		kim.Open("/feed").Sees("Number 50").Misses("A long line", "There are no older posts.")
		kim.Click("Older").Is(200).Sees("A long line", "There are no older posts.").Misses("Number 50")
		kim.Open("/@kim").Sees("Number 50").Click("Older").Sees("A long line")
	})
}

func TestLimits(t *testing.T) {
	with(t, full.Options{}, func(t *testing.T, site *full.Site, url string) {
		lan := enter(t, site, url, "lan", "Lan")
		for i := range 5 {
			lan.Open("/posts/new").Press("Post", "text", "Number "+strconv.Itoa(i)).Is(200)
		}
		// The text is still in the form, so nothing is lost.
		lan.Open("/posts/new").Press("Post", "text", "One more").Is(429).Sees("You are new here, so you can write 5 posts in one day.", "One more")
	})
}

func TestVietnamese(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		b := uitest.NewBrowser(t, url)
		b.Open("/signup").Press("Use", "lang", "vi", "theme", "dark").Is(200).Misses("Make an account", "Password")
		b.Open("/signin").Press("Đăng nhập", "handle", "kim", "password", secret).Is(200)

		// The account keeps the language, so another browser has it after the sign-in.
		b.Press("Dùng", "lang", "vi")
		other := uitest.NewBrowser(t, url)
		other.Open("/signin").Press("Sign in", "handle", "kim", "password", secret).Is(200).Misses("Following")
		other.Open("/feed").Press("Đăng", "text", "$x$ và @kim").Is(200)
		other.ClickIn("và", "Trả lời, 0 câu trả lời").Is(200).Press("Trả lời", "text", "vâng").Is(200).Misses("the ", "Reply")
		for _, page := range []string{"/", "/feed/all", "/posts/new", "/@kim", "/lists", "/lists/new", "/people/kim/lists", "/tags", "/tags/topology", "/settings", "/settings/people", "/settings/security", "/settings/invites", "/settings/tokens", "/settings/leave", "/math/L9", "/nothing", "/no/thing"} {
			other.Open(page).Misses("the ", "Settings")
		}
	})
}

func TestExportOfTheSite(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, _ string) {
		if _, err := site.App.OpenAPI(); err != nil {
			t.Error(err)
		}
		if len(site.App.Scopes()) == 0 {
			t.Error("a token can do nothing")
		}
	})
}

// A person adds a passkey and signs in with it. The test does the part of the script.
func TestPasskeys(t *testing.T) {
	const address = "https://learn.example"
	with(t, full.Options{NoLimits: true, URL: address}, func(t *testing.T, site *full.Site, url string) {
		kim := enter(t, site, url, "kim", "Kim")
		kim.Open("/settings/invites").Press("Make an invite").Sees(address + "/invite/")
		kim.Open("/settings/security").Click("Add a passkey").Press("Continue", "old", "wrong").Is(422).Sees("This is not your password.")
		kim.Press("Continue", "old", secret).Is(200).Sees("This browser makes no passkeys")
		phone := keytest.New(t, address)
		made := string(phone.Make([]byte(kim.Data("data-make"))))
		kim.Press("Make the passkey", "credential", "{}").Is(422).Sees("The browser made no passkey").Sees("Password")
		kim.Press("Continue", "old", secret)
		kim.Press("Make the passkey", "credential", made).Is(200).Sees("The passkey is ready.", "Firefox, Linux", "Never used.")

		b := uitest.NewBrowser(t, url)
		b.Open("/signin?next=/settings/security")
		resp, err := http.Post(url+b.Data("data-ask"), "", nil)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var ask struct {
			Options jsontext.Value `json:"options"`
		}
		if err := json.UnmarshalRead(resp.Body, &ask); err != nil {
			t.Fatal(err)
		}
		b.Press("Sign in with a passkey", "credential", "x").Is(401).Sees("This passkey does not work here.")
		b.Open("/signin?next=/settings/security")
		b.Press("Sign in with a passkey", "credential", string(phone.SignIn(ask.Options))).Is(200).Sees("Passkeys", "Last used")
		b.PressIn("Firefox, Linux", "Remove").Is(200).Sees("The passkey does not work any more.").Misses("Added on")
	})
}

func TestNoPasskeys(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim := enter(t, site, url, "kim", "Kim")
		kim.Open("/settings/security").Misses("passkey")
		uitest.NewBrowser(t, url).Open("/signin").Misses("passkey")
	})
}

func TestLinksByMail(t *testing.T) {
	const address = "https://learn.example"
	box := new(mailtest.Box) // for both databases, so each one has its own mail address
	with(t, full.Options{NoLimits: true, URL: address, Mail: box}, func(t *testing.T, site *full.Site, url string) {
		me := path.Base(t.Name()) + "@example.org"
		link := func() string {
			t.Helper()
			return strings.TrimPrefix(box.Link(t, me), address)
		}
		kim, visitor := enter(t, site, url, "kim", "Kim"), uitest.NewBrowser(t, url)
		kim.Open("/settings/security").Click("Add a mail address").Press("Send the link", "address", me, "old", "wrong").Is(422).Sees("This is not your password.")
		if kim.Value("address") != me {
			t.Errorf("the address in the form is %q", kim.Value("address"))
		}
		kim.Press("Send the link", "old", secret).Is(200).Sees("A letter is on the way.", "Add a mail address")
		visitor.Open(link()).Is(200).Sees("This adds "+me+" to the account @kim.").Press("Confirm your mail address").Is(200).Sees("The mail address is confirmed.", "Password")
		kim.Open("/settings/security").Sees(me, "Only you can see it.")

		b := uitest.NewBrowser(t, url)
		b.Open("/signin").Click("Sign in with a link by mail").Press("Send the link", "address", "nobody@example.org").Is(200).Sees("If an account has this address")
		b.Open("/signin/mail").Press("Send the link", "address", me).Is(200).Sees("If an account has this address")
		first := link()
		b.Open(first).Press("Sign in as @kim").Is(200)
		b.Open("/settings/security").Is(200).Sees(me)
		visitor.Open(first).Is(409).Sees("This link was used already", "Send the link")

		// With a new password, the other browsers are out.
		visitor.Press("Send the link", "address", me).Is(200)
		visitor.Open(link()).Press("Save and sign in", "password", "short").Is(422).Sees("at least 10 characters")
		visitor.Press("Save and sign in", "password", "another long secret").Is(200)
		b.Open("/settings/security").Sees("Password").Misses(me)

		visitor.Open("/settings/security").Click("Change").Press("Remove the address", "old", "another long secret").Is(200).Sees("The mail address is removed.", "Add a mail address")
	})
}

func TestNoMail(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		enter(t, site, url, "kim", "Kim").Open("/settings/security").Misses("mail")
		uitest.NewBrowser(t, url).Open("/signin").Misses("mail").Open("/signin/mail").Is(404)
	})
}

func TestPictureOfAPerson(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim, lan, visitor := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), uitest.NewBrowser(t, url)
		lan.Open("/feed").Press("Post", "text", "Good morning").Is(200)
		lan.Open("/settings").Misses("Take it away").Press("Use this picture").Is(422).Sees("Choose a picture first.")
		lan.Attach("picture", []byte("no picture")).Press("Use this picture").Is(422).Sees("is not a picture")
		if lan.Value("name") != "Lan" {
			t.Errorf("the name in the form is %q", lan.Value("name"))
		}
		lan.Attach("picture", drawing(t, 600, 400)).Press("Use this picture").Is(200).Sees("This is your new picture.")
		for _, page := range []string{"/@lan", "/feed/all"} {
			if kind, status := visitor.Open(page).Picture(""); status != 200 || kind != "image/png" {
				t.Errorf("the picture on %s has the status %d and the type %s", page, status, kind)
			}
		}

		// A moderator can take only the picture away.
		visitor.Open("/@lan")
		kim.Open("/@lan").Click("Report").Press("Send", "reason", "adult").Is(200)
		kim.Open("/moderation/queue").Click("@lan").Press("Save", "kind", "picture", "reason", "Not this picture.").Is(200)
		if _, status := visitor.Picture(""); status != 404 {
			t.Errorf("the picture has the status %d after a moderator took it away", status)
		}
		lan.Open("/moderation").Sees("A moderator took the picture of your profile away.", "Not this picture.")
		lan.Open("/settings").Misses("Take it away").Attach("picture", drawing(t, 40, 40)).Press("Use this picture").Is(200)
		lan.Press("Take it away").Is(200).Sees("Your picture is gone.")
	})
}
