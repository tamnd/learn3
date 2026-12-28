package full_test

import (
	"strings"
	"testing"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

// The owner makes a closed channel, changes the rules in it and deletes it. The others see the result.
func TestChannelPages(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim, lan, minh, visitor := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), enter(t, site, url, "minh", "Minh"), uitest.NewBrowser(t, url)
		kim.Open("/groups/new").Press("Make the group", "name", "Topology", "template", "community").Is(200)
		group := kim.URL
		for _, b := range []*uitest.Browser{lan, minh} {
			b.Open(group).Press("Join").Is(200).Misses("New channel")
		}
		kim.Open(group+"/members/minh").PressIn("Moderator", "Give").Is(200)

		// The form keeps the words after a mistake, and a closed channel is only for the roles that it names.
		kim.Open(group).Click("New channel").Is(200).Sees("Who can see it", "Moderator")
		kim.Press("Make the channel", "name", " ", "about", "Plans of the moderators", "sees", "some", "role", kim.Value("role")).Is(422).Sees("The name is empty.")
		if kim.Value("about") != "Plans of the moderators" {
			t.Errorf("the form has the words %q", kim.Value("about"))
		}
		kim.Press("Make the channel", "name", "Staff", "heading", "Behind the scenes").Is(200).Sees("Staff", "Plans of the moderators")
		if !strings.Contains(kim.URL, "/chat/") {
			t.Fatalf("the new channel is at %s", kim.URL)
		}
		staff := "/channels" + strings.TrimPrefix(kim.URL, url+"/chat")
		kim.Open(group).Sees("Behind the scenes Staff Closed")
		lan.Open(group).Misses("Staff", "Behind the scenes")
		for _, page := range []string{"", "/about", "/edit", "/rights", "/delete", "/rights/members"} {
			lan.Open(staff + page).Is(404)
		}
		visitor.Open(staff).Is(404)

		// A member reads why they can do something, and has no way to change it.
		minh.Open(staff).Is(200).Click("About this channel").Is(200).Sees("Only some members can see this channel.", "See a channel yes, by the rule for the role Moderator", "Write in topics and threads yes, as each member").Misses("Change", "Rights")
		minh.Open(staff + "/edit").Is(403)
		minh.Open(staff + "/rights").Is(403)
		minh.Open(staff + "/rights/members").Is(403)
		kim.Open(staff + "/about").Is(200).Sees("The owner can do everything in each channel.")

		// A rule for one person is stronger than the rule for all members.
		kim.Click("Rights").Is(200).Sees("All members Not allowed: See a channel", "Moderator Allowed: See a channel")
		kim.Press("Look", "person", "nobody").Is(422).Sees("This person is not in the group.")
		kim.Press("Look", "person", "@lan").Is(200).Sees("What this person can do here", "See a channel no, by the rule for all members", "Write in topics and threads no, because the channel is closed for this person")
		kim.Press("Save", "view", "allow", "write", "deny").Is(200).Sees("The change is saved.", "See a channel yes, by a rule for one person", "Write in topics and threads no, by a rule for one person")
		lan.Open(staff).Is(200).Sees("You can read this channel, but you cannot write in it.")
		lan.Open(group).Sees("Staff Closed")
		kim.Open(staff + "/rights/@kim").Is(200).Sees("The owner can do everything in each channel.").Misses("Save")

		// The rule stays when the person leaves, and the owner can remove it.
		lan.Open(group + "/leave").Press("Leave the group").Is(200)
		kim.Open(staff + "/rights").Is(200).Sees("Lan @lan Not allowed: Write in topics and threads This person is not in the group now.").Press("Remove the rule").Is(200).Misses("@lan")
		lan.Open(group).Press("Join").Is(200)
		lan.Open(staff).Is(404)

		// The channel opens for all members, and a rule for them stops the writing.
		kim.Open(staff+"/rights").Press("Save", "sees", "all").Is(200).Sees("The change is saved.", "All members No own rule")
		lan.Open(staff + "/about").Is(200).Sees("Everybody can read this channel.")
		visitor.Open(staff+"/about").Is(200).Sees("Staff", "Everybody can read this channel.").Misses("What I can do")
		kim.Click("All members No own rule").Is(200).Sees("As in the group: allowed").Press("Save", "write", "deny", "start-topic", "deny").Is(200).Sees("All members Not allowed: Write in topics and threads, Start topics and threads")
		kim.ClickOn("Moderator").Is(200).Press("Save", "write", "allow").Is(200).Sees("Moderator Allowed: See a channel, Write in topics and threads")
		lan.Open(staff).Is(200).Sees("You can read this channel, but you cannot write in it.")
		minh.Open(staff).Is(200).Sees("Send")

		// The words and the place.
		kim.Open(staff+"/about").Click("Change").Is(200).Press("Save", "name", "News", "heading", "").Is(200).Sees("News", "Topology")
		kim.Open(group).Sees("Talk", "Off topic", "News").Misses("Behind the scenes")
		kim.Open(staff + "/edit").Misses("Move down").Press("Move up").Is(200)
		if news, off := strings.Index(kim.Text, "News"), strings.Index(kim.Text, "Off topic"); news < 0 || off < news {
			t.Errorf("the channel did not move: %s", kim.Text)
		}
		kim.Press("Use", "lang", "vi")
		kim.Open(staff+"/rights").Is(200).Sees("Ai xem được", "Tất cả thành viên Không được: Viết trong một chủ đề, Mở chủ đề mới")

		kim.Press("Dùng", "lang", "en")
		kim.Open(staff + "/edit").Click("Delete the channel").Is(200).Sees("Delete this channel?").Press("Delete the channel").Is(200).Misses("News")
		lan.Open(staff).Is(404)
	})
}

// A person with a role changes only what is below them.
func TestChannelStaff(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim, lan := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan")
		kim.Open("/groups/new").Press("Make the group", "name", "Analysis", "template", "community").Is(200)
		group := kim.URL
		lan.Open(group).Press("Join").Is(200)
		lan.Open(group + "/channels/new").Is(403)
		kim.Open(group+"/roles/new").Press("Make the role", "name", "Host", "right", "manage-roles", "right", "manage-channels").Is(200)
		kim.ClickOn("Host").Press("Move up").Is(200)
		kim.Open(group+"/members/lan").PressIn("Host", "Give").Is(200)

		lan.Open(group).Click("New channel").Is(200)
		lan.Press("Make the channel", "name", "Hosts", "sees", "some", "role", "").Is(409).Sees("You could not see the channel yourself after this change.")
		lan.Press("Make the channel", "sees", "some", "role", lan.Value("role")).Is(200).Click("About this channel").Click("Rights").Is(200)
		lan.ClickOn("Host Allowed").Is(200).Press("Save", "write", "deny").Is(403).Sees("You can change only roles that are below your own.")
	})
}
