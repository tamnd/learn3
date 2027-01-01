package full_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

// Friends study in a circle that nobody else can find. An invite brings a person in, and a person who leaves loses the space at once.
func TestCircle(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim, lan, minh := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), enter(t, site, url, "minh", "Minh")
		visitor := uitest.NewBrowser(t, url)
		visitor.Open("/groups").Is(200).Sees("A group is a place for people who study together").Misses("New group")
		visitor.Open("/groups/new").Sees("Password")

		kim.Open("/groups").Click("New group").Is(200).Sees("Study circle", "Class", "Community")
		kim.Press("Make the group", "name", " ").Is(422).Sees("The name is empty")
		kim.Press("Make the group", "name", "Linear algebra", "about", "One chapter each week").Is(200).Sees("Linear algebra", "1 member", "By invite", "One chapter each week", "Owner")
		page := kim.URL
		for _, b := range []*uitest.Browser{lan, visitor} {
			b.Open(page).Is(404)
			b.Open("/groups").Misses("Linear algebra")
		}
		kim.Open(page).Click("Change the group").Press("Save", "rules", "Be kind.\r\nNo solutions in the first week.").Is(200).Sees("Be kind.")

		kim.Click("Open invites").Is(200).Sees("There is no open invite")
		kim.Press("Make an invite", "uses", "0").Is(422).Sees("An invite is for 1 to 1000 people")
		kim.Press("Make an invite", "uses", "2").Is(200).Sees("The invite is ready", "For 2 more people.")
		_, code, _ := strings.Cut(kim.Text, "/join/")
		code, _, _ = strings.Cut(code, " ")

		visitor.Open("/join/"+code).Is(200).Sees("Kim invites you to this group", "Be kind.", "Sign in to join")
		lan.Open("/join/" + code).Is(200)
		lan.Press("Join").Is(422).Sees("Accept the rules of the group first")
		lan.Press("Join", "agree", "on").Is(200).Sees("Linear algebra", "2 members")
		lan.Open("/join/" + code).Sees("You are in this group already").Misses("I accept")
		minh.Open("/join/"+code).Press("Join", "agree", "on").Is(200).Sees("3 members")
		visitor.Open("/join/" + code).Is(404)
		lan.Open("/groups").ClickOn("Linear algebra").Is(200).Sees("Kim", "Lan", "Minh")

		// The rights of a person have the group from the first request to the last.
		ids := func(handle string) []string {
			t.Helper()
			person, err := site.Accounts.Find(t.Context(), handle)
			if err != nil {
				t.Fatal(err)
			}
			v, err := site.Accounts.ViewerOf(t.Context(), person)
			if err != nil {
				t.Fatal(err)
			}
			var out []string
			for _, s := range v.Spaces {
				out = append(out, "/groups/"+s.String())
			}
			return out
		}
		in := strings.TrimPrefix(page, url)
		if !slices.Contains(ids("lan"), in) {
			t.Errorf("lan has the spaces %v", ids("lan"))
		}
		lan.Open(page).Click("Leave the group").Is(200).Press("Leave the group").Is(200).Misses("Linear algebra")
		if slices.Contains(ids("lan"), in) {
			t.Error("lan left and still has the space")
		}
		lan.Open(page).Is(404)
		lan.Open(page + "/members").Is(404)

		// The owner takes a person out, and an old invite does not bring them back.
		kim.Open(page).Click("Open invites").Press("Make an invite", "uses", "5").Is(200)
		_, code, _ = strings.Cut(kim.Text, "/join/")
		code, _, _ = strings.Cut(code, " ")
		kim.Open(page + "/members/minh").Is(200).Press("Remove").Is(200).Misses("Minh")
		minh.Open(page).Is(404)
		minh.Open("/join/" + code)
		if minh.Status == http.StatusOK {
			minh.Press("Join", "agree", "on").Is(403)
		}
		kim.Open(page + "/members?list=removed").Sees("Minh").Press("Let them join again").Is(200).Sees("Nobody was removed")
		minh.Open("/join/"+code).Press("Join", "agree", "on").Is(200).Sees("2 members")

		// The group gets a new owner, and the old one can go.
		kim.Open(page + "/leave").Sees("You own this group").Misses("You lose access")
		kim.Open(page + "/members/minh").Click("Give them the group").Is(200).Sees("Minh will own Linear algebra").Press("Give them the group").Is(200)
		kim.Open(page).Click("Leave the group").Press("Leave the group").Is(200)
		minh.Open(page).Click("Delete the group").Is(200).Press("Delete the group").Is(200).Misses("Linear algebra")
		minh.Open(page).Is(404)
	})
}

// People ask to join a class. The teacher answers and gives a role, and a moderator of the site can hide the class.
func TestClass(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim, lan, minh := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), enter(t, site, url, "minh", "Minh")
		visitor := uitest.NewBrowser(t, url)
		lan.Open("/groups/new").Press("Make the group", "name", "Topology 101", "template", "class").Is(200).Sees("On request")
		page := lan.URL
		visitor.Open("/groups").ClickOn("Topology 101").Is(200).Sees("1 member", "Lan", "Sign in to join").Misses("Members")
		visitor.Open(page + "/members").Sees("Password")

		minh.Open("/groups").Sees("Groups that you can join").ClickOn("Topology 101").Press("Ask to join", "words", "I know some analysis").Is(200).Sees("The group did not answer yet")
		minh.Open("/groups").Sees("Waiting for an answer")
		minh.Open(page).Press("Take it back").Is(200)
		minh.Open(page).Press("Ask to join", "words", "I know some analysis").Is(200)
		minh.Open(page + "/members").Is(403)
		lan.Open("/groups").Sees("1 person asks to join").ClickOn("Topology 101").Click("1 person asks to join").Is(200).Sees("Minh", "I know some analysis")
		lan.Press("Accept").Is(200).Sees("Nobody waits for an answer")
		lan.Open(page+"/members").Sees("Minh").Click("Change").Is(200).Sees("Teacher", "Assistant")
		lan.PressIn("Teacher", "Give").Is(200).Sees("Take away")
		minh.Open(page).Is(200).Sees("Invite people")
		lan.Open(page+"/members/minh").PressIn("Teacher", "Take away").Is(200)
		minh.Open(page).Misses("Invite people")

		// A role that a person makes in another language has its name in that language.
		minh.Press("Use", "lang", "vi")
		minh.Open("/groups/new").Is(200).Press("Tạo nhóm", "name", "Đại số", "template", "class").Is(200).Sees("Cần xin vào")
		minh.Click("Lời mời đang mở").Is(200).Sees("Giáo viên")

		minh.Press("Dùng", "lang", "en")
		minh.Open(page).Click("Report this group").Is(200).Sees("Topology 101").Press("Send", "reason", "spam").Is(200)
		kim.Open("/moderation/queue").Is(200).Sees("Group", "Topology 101")

		// A moderator hides the group. The members keep it, and nobody new finds it.
		kim.Click("Topology 101").Is(200).Press("Save", "kind", "hide", "reason", "This is not a class.").Is(200).Sees("The decision is in the record.")
		visitor.Open("/groups").Misses("Topology 101")
		visitor.Open(page).Is(404)
		minh.Open(page).Is(200).Sees("A moderator of this site hid this group")
	})
}

// The owner makes a role in the pages, and the group shows why a person can do something.
func TestGroupRoles(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim, lan, minh := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), enter(t, site, url, "minh", "Minh")
		kim.Open("/groups/new").Press("Make the group", "name", "Graph theory", "template", "community").Is(200)
		page := kim.URL
		for _, b := range []*uitest.Browser{lan, minh} {
			b.Open(page).Press("Join").Is(200).Misses("Roles", "What happened").Click("What I can do").Is(200).Sees("Invite people no", "Remove members no")
		}
		lan.Open(page + "/roles").Is(403)
		lan.Open(page + "/roles/new").Is(403)
		lan.Open(page + "/record").Is(403)

		kim.Open(page).Misses("What I can do").Click("Roles").Is(200).Sees("Moderator", "All members 3 members").Click("New role").Is(200).Sees("Remove members")
		kim.Press("Make the role", "name", " ").Is(422).Sees("The name is empty")
		kim.Press("Make the role", "name", "Host", "right", "manage-roles", "right", "invite").Is(200).Sees("The change is saved", "Host 0 members")
		kim.Click("All members 3 members").Is(200).Sees("Each member can").Misses("Give roles and change them").Press("Save", "right", "invite").Is(200)
		kim.ClickOn("Host").Press("Move up").Is(200)
		kim.Open(page+"/members/lan").PressIn("Host", "Give").Is(200).Sees("What this person can do", "Give roles and change them with the role Host", "Invite people as each member", "Remove members no")

		// Lan is above the moderators now, but can give only the rights that they have.
		lan.Open(page).Click("Roles").ClickOn("Host").Is(200).Sees("You can change only roles that are below your own").Misses("Save", "Delete the role")
		lan.Open(page+"/roles").ClickOn("Moderator").Is(200).Misses("Move up").Press("Save", "name", "Guide", "right", "").Is(200).Sees("Guide")
		minh.Open(page).Click("What I can do").Sees("Invite people as each member")
		kim.Open(page+"/members/minh").PressIn("Guide", "Give").Is(200).Sees("Remove members with the role Guide")

		kim.Open(page + "/roles").ClickOn("Guide").Click("Graph theory").Is(200).ClickOn("Guide").Press("Delete the role").Is(200).Misses("Guide")
		kim.Open(page).Click("What happened").Is(200).Sees("Kim deleted the role Guide", "Kim gave Minh the role Guide", "Lan changed the role Guide", "Kim changed what each member can do", "Kim made the role Host")
		kim.Press("Use", "lang", "vi")
		kim.Open(page + "/record").Is(200).Sees("Kim đã giao cho Minh vai trò Guide")
	})
}
