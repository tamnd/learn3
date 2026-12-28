package full_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

// Kim writes to Lan, who does not follow Kim. Lan gets one request, accepts it, and they talk. Nobody else sees anything of it.
func TestDirectPages(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim, lan, minh, visitor := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), enter(t, site, url, "minh", "Minh"), uitest.NewBrowser(t, url)
		visitor.Open("/direct").Sees("Password")
		visitor.Open("/@lan").Is(200).Misses("Message")
		kim.Open("/@kim").Is(200).Sees("staff Change your profile Here")
		kim.Open("/direct").Is(200).Sees("There are no messages.", "not encrypted from end to end").Click("New message").Is(200)

		// The form keeps the text when something is wrong with it.
		kim.Press("Send", "to", "nobody", "text", "Hello").Is(422).Sees("There is no person with the user name nobody.")
		if kim.Value("text") != "Hello" {
			t.Errorf("the form has the text %q", kim.Value("text"))
		}
		kim.Press("Send", "to", "", "text", "Hello").Is(422).Sees("Choose a person to write to.")
		kim.Press("Send", "to", "@lan", "text", " ").Is(422).Sees("The message is empty.")
		lan.Open("/direct/requests").Sees("No request waits for you.")

		kim.Open("/@lan").Click("Message").Is(200)
		if to := kim.Value("to"); to != "lan" {
			t.Errorf("the form is for %q", to)
		}
		kim.Press("Send", "text", "Hello **Lan**, see https://example.com/x").Is(200).Sees("Hello Lan", "They get your message as a request.").Misses("Send")
		talk, _, _ := strings.Cut(kim.URL, "?")
		talk, _, _ = strings.Cut(talk, "#")
		if status := kim.Script(talk, "text", "One more"); status != http.StatusForbidden {
			t.Errorf("a second message has the status %d", status)
		}

		// A request is only words. Lan does not see the pages of the chat before the answer.
		lan.Open("/direct").Sees("1 new thing", "There are no messages.").ClickOn("Requests").Is(200).Sees("Kim @kim", "Hello Lan")
		lan.Open(talk).Is(404)
		minh.Open(talk).Is(404)
		visitor.Open(talk).Is(404)
		lan.Open("/direct/requests").Press("Accept").Is(200).Sees("Hello Lan", "Send")
		lan.Open(talk).Press("Send", "text", "Hello Kim").Is(200).Sees("Hello Kim")
		kim.Open("/direct").Sees("1 new thing", "Lan ", "Hello Kim").ClickOn("Hello Kim").Is(200).Sees("Hello Kim", "Send").Misses("new thing")
		kim.Press("Send", "text", "Do you have **notes** for week 3?").Is(200)

		// The button on the page of the person leads to the same conversation.
		lan.Open("/@kim").Click("Message").Is(200).Sees("for week 3?")
		minh.Open("/@kim").Click("Message").Is(200).Misses("for week 3?")

		// Lan deletes it, and Kim keeps the texts. A new message brings it back without the old ones.
		about := lan.Open(talk).Click("About this conversation").Is(200).Sees("People in this conversation", "Kim", "Lan").URL
		minh.Open(about).Is(404)
		lan.Click("Delete for me").Is(200).Press("Delete for me").Is(200).Sees("The conversation is deleted for you.", "There are no messages.")
		kim.Open(talk).Is(200).Sees("Hello Kim").Press("Send", "text", "Are you there?").Is(200)
		lan.Open("/direct").ClickOn("Are you there?").Is(200).Sees("Are you there?").Misses("Hello Kim", "for week 3?")

		// After a block nobody writes there.
		lan.Open("/@kim").Press("Block").Is(200)
		lan.Open("/direct").Misses("Are you there?")
		if status := kim.Script(talk, "text", "Still there?"); status < 400 {
			t.Errorf("a message to a person who blocked the author has the status %d", status)
		}
	})
}

// Three people have one conversation. Who follows somebody gets no request from them.
func TestDirectCircle(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim, lan, minh := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), enter(t, site, url, "minh", "Minh")
		lan.Open("/@kim").Press("Follow").Is(200)
		kim.Open("/direct/new").Press("Send", "to", "lan, @minh", "text", "Shall we read chapter 2?").Is(200).Sees("Lan, Minh", "Send")
		talk, _, _ := strings.Cut(kim.URL, "?")
		talk, _, _ = strings.Cut(talk, "#")
		lan.Open("/direct").Sees("Kim, Minh", "Kim: Shall we read chapter 2?")
		lan.Open(talk).Press("Send", "text", "Yes").Is(200)
		kim.Open(talk).Click("About this conversation").Sees("Did not accept yet")

		// Minh refuses, and the others do not hear of it.
		minh.Open("/direct/requests").Sees("With Kim", "Yes").Press("Refuse").Is(200).Sees("You refused the request.", "No request waits for you.")
		minh.Open(talk).Is(404)
		kim.Open(talk).Click("About this conversation").Sees("Minh", "Did not accept yet")

		// Now everybody can write to Minh.
		minh.Open("/direct/settings").Is(200).Press("Save", "who", "what").Is(422).Sees("Choose one of the answers.")
		minh.Open("/direct/settings").Press("Save", "who", "anybody").Is(200).Sees("The change is saved.")
		lan.Open("/@minh").Click("Message").Press("Send", "text", "Hello Minh").Is(200).Sees("Hello Minh", "Send")
		minh.Open("/direct").Sees("Hello Minh")

		lan.Open(talk).Click("About this conversation").Click("Leave").Press("Leave").Is(200).Sees("You left the conversation.")
		lan.Open(talk).Is(404)
		lan.Press("Use", "lang", "vi").Open("/direct").Is(200).Sees("Minh")
		lan.Open("/direct/new").Is(200)
		lan.Open("/direct/settings").Is(200)
	})
}

// The bell has one line for a conversation, until the person reads it there. A request is one line, without the words of it.
func TestDirectNews(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim, lan, minh := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), enter(t, site, url, "minh", "Minh")
		kim.Open("/direct/new").Press("Send", "to", "lan", "text", "A secret of @lan").Is(200)
		talk, _, _ := strings.Cut(kim.URL, "?")
		talk, _, _ = strings.Cut(talk, "#")
		hears(t, site)
		lan.Open("/feed").Sees("1 new thing")
		lan.Open("/notifications").Sees("Kim wants to write to you").Misses("secret", "mentioned you")
		lan.ClickOn("Kim wants to write to you").Is(200).Sees("A secret of @lan").Press("Accept").Is(200)
		lan.Open("/feed").Misses("new thing")

		kim.Open(talk).Press("Send", "text", "The first thing").Is(200)
		kim.Open(talk).Press("Send", "text", "The second thing").Is(200)
		hears(t, site)
		lan.Open("/notifications").Sees("Kim wrote to you").Misses("Kim wrote to you Kim wrote to you")
		kim.Open(talk).Press("Send", "text", "The third thing").Is(200)
		hears(t, site)
		lan.Open(talk).Is(200).Sees("The third thing")
		lan.Open("/feed").Misses("new thing")
		lan.Open("/notifications/settings").Is(200).Sees("Messages")

		// A refusal takes the line away too.
		minh.Open("/direct/new").Press("Send", "to", "lan", "text", "Buy my notes").Is(200)
		hears(t, site)
		lan.Open("/feed").Sees("1 new thing")
		lan.Open("/direct/requests").Press("Refuse").Is(200)
		lan.Open("/feed").Misses("new thing")
		lan.Open("/notifications").Misses("Minh")
		lan.Press("Use", "lang", "vi").Open("/notifications").Sees("Kim đã viết cho bạn", "Kim muốn viết cho bạn")
	})
}

// A program needs the scopes of the conversations, and the ones of the chat are not enough.
func TestDirectScopes(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim, lan := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan")
		lan.Open("/@kim").Press("Follow").Is(200)
		kim.Open("/direct/new").Press("Send", "to", "lan", "text", "Hello").Is(200)
		list := program(t, site, url, "lan", "direct:read")("GET /direct", "", 200)
		if len(list.Items) != 1 {
			t.Fatalf("the conversations are %+v", list)
		}
		at := list.Items[0].ID
		chat := program(t, site, url, "lan", "chat:read", "chat:write")
		chat("GET /direct", "", 403)
		chat("GET /chat/"+at+"/messages", "", 404)
		chat("POST /chat/"+at+"/messages", `{"text":"Hello"}`, 404)
		reader := program(t, site, url, "lan", "chat:read", "chat:write", "direct:read")
		if texts := reader("GET /chat/"+at+"/messages", "", 200); len(texts.Items) != 1 {
			t.Errorf("the messages are %+v", texts)
		}
		reader("POST /chat/"+at+"/messages", `{"text":"Hello"}`, 403)
		program(t, site, url, "lan", "chat:write", "direct:read", "direct:write")("POST /chat/"+at+"/messages", `{"text":"Hello"}`, 201)
	})
}

// A site can have conversations without groups, and groups without conversations.
func TestDirectAlone(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		site, url, tables := some(t, d, "account", "direct", "chat", "notify")
		if slices.Contains(tables, "group") {
			t.Errorf("the tables are of %v", tables)
		}
		kim, lan := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan")
		kim.Open("/@lan").Click("Message").Press("Send", "text", "Hello").Is(200)
		lan.Open("/direct/requests").Press("Accept").Is(200).Sees("Hello")
		lan.Open("/direct/settings").Is(200).Misses("in your groups")
		lan.Open("/notifications/settings").Is(200).Sees("Messages").Misses("Your groups")
	})
	t.Run("without", func(t *testing.T) {
		site, url, _ := some(t, dbtest.SQLite(t), "account", "group", "chat", "notify")
		kim := enter(t, site, url, "kim", "Kim")
		enter(t, site, url, "lan", "Lan")
		kim.Open("/@lan").Is(200).Misses("Message")
		kim.Open("/direct").Is(404)
		kim.Open("/notifications/settings").Is(200).Misses("Messages")
	})
}
