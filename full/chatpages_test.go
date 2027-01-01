package full_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

// Two people talk in the channel of an open group, and a visitor looks at the pages.
func TestChatPages(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		kim, lan, visitor := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), uitest.NewBrowser(t, url)
		kim.Open("/groups/new").Press("Make the group", "name", "Topology", "template", "community").Is(200).Sees("Home Announcements Questions Talk Off topic").Misses("Channels")
		group, _, _ := strings.Cut(kim.URL, "?")

		// The first message without a topic goes to the topic of the day.
		kim.Click("Talk").Is(200).Sees("Talk", "Topology", "There are no messages yet.").Misses("Mark all as read")
		talk := kim.URL
		kim.Press("Preview", "text", "The **first** one", "name", "Plans").Is(200).Sees("The first one")
		if kim.Value("name") != "Plans" || kim.Value("text") != "The **first** one" {
			t.Errorf("the form has the name %q and the text %q", kim.Value("name"), kim.Value("text"))
		}
		kim.Press("Send", "name", "").Is(200).Sees("The first one", "Talk", "Topology")
		if !strings.Contains(kim.URL, "/topics/") {
			t.Fatalf("the message leads to %s", kim.URL)
		}
		day, _, _ := strings.Cut(kim.URL, "#")

		// A visitor and a person who is not in the group read, and cannot write.
		visitor.Open(group).Click("Talk").Is(200).Sees("Kim: The first one", "Join Topology to write here").Misses("Send")
		visitor.Open(day).Is(200).Sees("The first one").Misses("Reply to Kim", "Send")
		lan.Open(day).Is(200).Sees("The first one", "Join Topology to write here")
		if status := lan.Script(day, "text", "Let me in"); status != http.StatusForbidden {
			t.Errorf("a message of a person who is not in the group has the status %d", status)
		}

		lan.Open(group).Press("Join").Is(200)
		kim.Open(talk).Press("Send", "name", "Exercises of week 1", "text", "Who did number 3?").Is(200).Sees("Exercises of week 1")
		week, _, _ := strings.Cut(kim.URL, "#")
		kim.Press("Send", "text", "").Is(422).Sees("The message is empty.")
		kim.Press("Send", "text", "I have $x = 1$.").Is(200)
		lan.Open(group).Sees("2 new things")
		lan.Open(talk).Sees("2 new things", "Mark all as read", "Exercises of week 1", "Kim: I have")

		// The page has a mark before the first new message, and reading it takes the number away.
		lan.ClickOn("Exercises of week 1").Is(200).Sees("New messages KKim @kim now Who did number 3?")
		lan.Open(week).Misses("New messages")
		lan.Open(group).Misses("new thing")

		// An answer has the text above it, and the form keeps it after a mistake.
		lan.Open(week).Click("Reply to Kim").Is(200).Sees("In reply to Kim Who did number 3?")
		lan.Press("Send", "text", " ").Is(422).Sees("In reply to Kim Who did number 3?")
		lan.Press("Send", "text", "I did.").Is(200).Sees("In reply to Kim Who did number 3? I did.")
		kim.Open(week).ClickOn("In reply to").Is(200).Sees("Who did number 3?", "I did.")

		// A message has its own address.
		_, at, _ := strings.Cut(kim.URL, "at=")
		at, _, _ = strings.Cut(at, "#")
		visitor.Open("/messages/" + at).Is(200).Sees("Who did number 3?")
		if !strings.HasPrefix(strings.TrimPrefix(visitor.URL, url), strings.TrimPrefix(week, url)+"?at="+at) {
			t.Errorf("the message is at %s", visitor.URL)
		}
		visitor.Open("/messages/0000000000001").Is(404)
		visitor.Open("/topics/what").Is(404)

		lan.Open(week).Press("Send", "text", "Now number 4.").Is(200)
		kim.Open(talk).Press("Mark all as read").Is(200).Misses("new thing")
		kim.Click("All messages").Is(200).Sees("The first one", "Exercises of week 1", "I did.")

		// The script asks for the messages after the last one that the page has, and it gets the ones of the last seconds again.
		status, _, body := fetch(t, week+"/since?after="+at)
		if status != 200 || strings.Contains(body, "<html") || !strings.Contains(body, "I did.") || strings.Contains(body, `class="reply"`) {
			t.Errorf("the new messages have the status %d and are %s", status, body)
		}
		if status, _, body := fetch(t, talk+"/topics"); status != 200 || strings.Contains(body, "<html") || !strings.Contains(body, "Exercises of week 1") {
			t.Errorf("the topics have the status %d and are %s", status, body)
		}

		// In a channel where only some people write, the others see why the form is not there.
		program(t, site, url, "kim", "groups:write")("PUT /channels"+strings.TrimPrefix(talk, url+"/chat")+"/rules", `{"rules":[{"deny":["write"]}]}`, 204)
		lan.Open(talk).Is(200).Sees("You can read this channel, but you cannot write in it.").Misses("Send")
		lan.Open(group + "/leave").Press("Leave the group").Is(200)
		lan.Open(talk).Is(200).Sees("Join Topology to write here")
		kim.Open(group + "/delete").Press("Delete the group").Is(200)
		kim.Open(week).Is(404)
	})
}

// Kim runs the group and Lan is a member. They change, move and delete messages.
func TestChatChanges(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim, lan, visitor := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), uitest.NewBrowser(t, url)
		kim.Open("/groups/new").Press("Make the group", "name", "Topology", "template", "community").Is(200)
		group, _, _ := strings.Cut(kim.URL, "?")
		lan.Open(group).Press("Join").Is(200)
		talk := lan.Click("Talk").URL
		send := func(b *uitest.Browser, name, text string) (topic, message string) {
			t.Helper()
			b.Open(talk).Press("Send", "name", name, "text", text).Is(200).Sees(text)
			topic, _, _ = strings.Cut(b.URL, "#")
			return topic, strings.TrimSuffix(b.Link("Edit"), "/edit")
		}
		week, one := send(lan, "Week 1", "Who did number 3?")
		kim.Open(week).Click("Reply to Lan").Press("Send", "text", "I did.").Is(200)

		// The history has the old text, and only the author edits.
		lan.Open(week).Click("Edit").Is(200).Sees("Edit the message", "Week 1", "Talk")
		lan.Press("Preview", "text", "Who did **number 4**?").Is(200).Sees("Who did number 4?")
		other := enterAgain(t, url, "lan").Open(one + "/edit")
		lan.Press("Save").Is(200).Sees("The new text is here.", "Who did number 4? Edited", "In reply to Lan Who did number 4?")
		if !strings.HasPrefix(lan.URL, week+"?at=") {
			t.Errorf("the edit leads to %s", lan.URL)
		}
		other.Press("Save", "text", "Who did number 5?").Is(409).Sees("The message changed after you opened it.", "The text now", "Who did number 4?")
		other.Press("Save").Is(200).Sees("Who did number 5? Edited")
		visitor.Open(week).ClickOn("Edited").Is(200).Sees("All texts of this message", "Who did number 5?", "Who did number 4?", "Who did number 3?").Misses("Delete")
		kim.Open(one + "/edit").Is(403)
		visitor.Open(one + "/edit").Is(200).Sees("Sign in")
		lan.Open(week).Click("Edit").Press("Save", "text", "").Is(422).Sees("The message is empty.")

		// The script asks for one message.
		id := strings.TrimPrefix(one, "/messages/")
		if status, _, body := fetch(t, week+"/since?only="+id); status != 200 || strings.Count(body, `class="msg"`) != 1 || !strings.Contains(body, "Who did number 5?") {
			t.Errorf("the message has the status %d and is %s", status, body)
		}

		// Lan can move only one message of their own, and Kim can move all of them.
		plans, _ := send(lan, "Plans", "Next Sunday?")
		lan.Open(one + "/move").Is(200).Sees("Move to another topic").Misses("This message and all after it")
		lan.Press("Move", "name", "").Is(422).Sees("Choose the topic for the messages.")
		lan.Press("Move", "topic", strings.TrimPrefix(plans, url+"/topics/"), "name", "Other").Is(422).Sees("Choose a topic or write a name, but not both.")
		lan.Press("Move", "name", "").Is(200).Sees("The message is in its new topic.", "Plans", "Who did number 5?", "Next Sunday?")
		kim.Open(week).Is(200).ClickOn("In reply to").Is(200).Sees("Plans", "Next Sunday?")
		kim.Open(one+"/move").Sees("This message and all after it").Press("Move", "what", "all", "name", "Exercises").Is(200).Sees("Exercises", "Next Sunday?")
		if !strings.HasPrefix(kim.URL, plans+"?at=") {
			t.Errorf("the topic with another name is at %s", kim.URL)
		}

		// A name that exists brings the topics together, and the old address still works.
		lan.Open(week).Misses("Rename")
		lan.Open(week + "/name").Is(403)
		kim.Open(week).Click("Rename").Is(200).Sees("Rename the topic").Press("Save", "name", "Exercises").Is(200).Sees("The topic has its new name.", "Next Sunday?", "I did.")
		visitor.Open(week).Is(200).Sees("Exercises", "I did.")
		if visitor.URL != plans {
			t.Errorf("the old topic leads to %s", visitor.URL)
		}

		// The person who started a topic marks it as done.
		lan.Open(plans).Press("Mark as done").Is(200).Sees("The topic is done.", "Topology Done")
		visitor.Open(talk).Sees("Exercises Done")
		lan.Open(plans).Press("Open again").Is(200).Sees("The topic is open again.")
		visitor.Open(talk).Misses("Exercises Done")

		// A message with an answer leaves its place. The topic goes away with its last message.
		lan.Open(plans).Click("Delete").Is(200).Sees("Delete this message?", "Who did number 5?").Press("Delete").Is(200).Sees("The message is deleted.", "This message was deleted.", "In reply to This message was deleted. I did.").Misses("Who did number 5?")
		visitor.Open(one + "/history").Is(404)
		_, last := send(lan, "Noise", "Buy my book")
		lan.Open(one + "/delete").Is(404)
		kim.Open(last+"/delete").Is(200).Press("Delete").Is(200).Sees("The message is deleted.", "Exercises").Misses("Noise")
		kim.Press("Use", "lang", "vi")
		kim.Open(plans+"/name").Is(200).Sees("Đổi tên chủ đề", "Exercises")
	})
}
