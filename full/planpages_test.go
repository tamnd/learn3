package full_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

// A person makes a plan for their group with days, and each member has their own ticks.
func TestPlanPages(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		kim, lan, minh, visitor := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), enter(t, site, url, "minh", "Minh"), uitest.NewBrowser(t, url)
		kim.Open("/groups/new").Press("Make the group", "name", "Topology", "template", "community").Is(200)
		group, _, _ := strings.Cut(kim.URL, "?")
		lan.Open(group).Press("Join").Is(200)
		kim.Open(group+"/channels/new").Sees("One path for the whole group").Press("Make the channel", "name", "Our plan", "kind", "plan").Is(200)
		channel, _, _ := strings.Cut(kim.URL, "?")
		if !strings.Contains(channel, "/plan/") {
			t.Fatalf("the channel is at %s", channel)
		}
		kim.Sees("Our plan", "Topology", "This channel has no plan yet.").Misses("Use a path that you have")
		lan.Open(channel).Is(200).Sees("This channel has no plan yet.").Misses("Make the plan")
		number := channel[strings.LastIndex(channel, "/")+1:]
		lan.Open("/paths/new?channel=" + number).Is(404)

		// The steps are for all members, so the form does not look at what Kim knows.
		kim.Open("/math/L1/01-lines/02-two-lines").Press("Mark as read").Is(200)
		kim.Open(channel).Click("Make the plan").Is(200).Sees("New plan", "What does the group want to understand?")
		kim.Open("/paths/new?q=determ&channel="+number).Click("Determinant").Is(200).Sees("New plan", "Concepts on the way").Misses("Short check", "You know already")
		kim.Press("Make the plan", "title", " ", "why", "For the exam").Is(422).Sees("Give the path a title", "New plan")
		kim.Press("Make the plan", "title", "Determinants", "why", "For the exam").Is(200).Sees("Our plan", "Determinants", "For the exam", "1 of 2", "Next step", "only you can see your ticks")
		if !strings.HasPrefix(kim.URL, channel) {
			t.Errorf("after the form the page is %s", kim.URL)
		}

		// One step each week from today on. Lan finds the first one on their page for today.
		kim.Click("Change").Is(200).Sees("Change the plan").Misses("Everybody can see this path").Click("Give the steps days").Is(200)
		page := strings.TrimSuffix(kim.URL, "/days")
		kim.Press("Set the days", "first", "soon", "few", "1").Is(422).Sees("Write the day as 2027-03-01")
		kim.Press("Set the days", "first", time.Now().UTC().Format(time.DateOnly), "few", "1").Is(200).Sees("This week", "Until ")
		lan.Open(channel).Is(200).Sees("This week", "0 of 2").Misses("Next step", "Give the steps days")
		lan.Open("/").Sees("Next in your paths", "Determinants", "Topology", "0 of 2")
		lan.Open(channel).Press("Mark as done").Is(200).Sees("1 of 2")
		lan.Open(page).Is(200).Sees("Our plan", "1 of 2")
		for _, part := range []string{"/edit", "/add", "/days", "/delete"} {
			lan.Open(page + part).Is(404)
		}
		lan.Open(channel).Press("Make my own copy").Is(200).Sees("This is a copy of", "Determinants").Misses("Our plan")

		// The group is open, so other people can read the plan too. A visitor has no ticks.
		visitor.Open(channel).Is(200).Sees("Determinants", "Two lines").Misses("Mark as done", "only you can see", "Make my own copy")
		minh.Open(channel).Is(200).Sees("Determinants", "0 of 2")
		minh.Open("/paths").Misses("Determinants")

		kim.Open(page+"/days").Press("Take all days out").Is(200).Misses("This week", "Until ")
		kim.Open(page+"/add").Press("Add", "note", "Meet at the library").Is(200).Click("Done").Is(200).Sees("Our plan", "Meet at the library")
		lan.Open(channel).Press("Use", "lang", "vi")
		lan.Open(channel).Sees("chỉ bạn thấy các dấu của mình").Press("Dùng", "lang", "en")

		// After the deletion the channel can get another plan, and here it is a path that Kim has.
		kim.Open(channel).Click("Delete").Is(200).Sees("Delete the plan?").Press("Delete").Is(200).Sees("This channel has no plan yet.")
		kim.Open("/paths/new").Press("Make the path", "title", "The exam").Is(200).Press("Add", "note", "Ask Lan").Is(200)
		kim.Open(channel).Sees("Use a path that you have").Press("Use this path").Is(200).Sees("The exam", "Ask Lan", "0 of 1")
		lan.Open(channel).Sees("The exam", "Ask Lan")
		lan.Open("/paths").Sees("Determinants").Misses("The exam")
	})
}

// The plan of a hidden group is only for its members, also for a program, and it goes away with its channel.
func TestPlanClosed(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		scopes := []string{"groups:read", "groups:write", "study:read", "study:write"}
		enter(t, site, url, "kim", "Kim")
		lans, minhs := enter(t, site, url, "lan", "Lan"), enter(t, site, url, "minh", "Minh")
		kim, lan, minh := program(t, site, url, "kim", scopes...), program(t, site, url, "lan", scopes...), program(t, site, url, "minh", scopes...)
		group := "/groups/" + kim("POST /groups", `{"name":"Linear algebra"}`, http.StatusCreated).ID
		for _, join := range []func(string, string, int) thing{lan, minh} {
			join("POST "+group+"/join", `{"code":"`+kim("POST "+group+"/invites", `{"uses":1}`, http.StatusCreated).Code+`"}`, http.StatusOK)
		}
		channel := kim("GET "+group+"/channels", "", http.StatusOK).Items[0].ID
		kim("GET /plans/"+channel, "", http.StatusNotFound)
		body := `{"title":"Summer","channel":"` + channel + `","steps":[{"note":"Read the first chapter"}]}`
		plan := kim("POST /paths", body, http.StatusCreated)
		if plan.Channel != channel {
			t.Errorf("the plan is %+v", plan)
		}
		lan("POST /paths", body, http.StatusConflict)

		// In a study circle each member can change the plan.
		lan("PATCH /paths/"+plan.ID, `{"title":"Autumn"}`, http.StatusOK)
		if got := minh("GET /plans", "", http.StatusOK).Items; len(got) != 1 || got[0].Title != "Autumn" {
			t.Errorf("the plans of Minh are %+v", got)
		}
		minh("PUT /paths/"+plan.ID+"/steps/1/tick", "", http.StatusNoContent)

		// Who leaves the group loses the plan at once.
		minh("DELETE "+group+"/members/minh", "", http.StatusNoContent)
		minh("GET /plans/"+channel, "", http.StatusNotFound)
		minh("GET /paths/"+plan.ID, "", http.StatusNotFound)
		minhs.Open("/plan/" + channel).Is(404)
		minhs.Open("/paths/" + plan.ID).Is(404)
		uitest.NewBrowser(t, url).Open("/plan/" + channel).Is(404)
		lans.Open("/paths/"+plan.ID).Is(200).Sees("Plan", "Linear algebra", "Autumn", "Read the first chapter")

		kim("DELETE /channels/"+channel, "", http.StatusNoContent)
		lans.Open("/plan/" + channel).Is(404)
		lan("GET /paths/"+plan.ID, "", http.StatusNotFound)
		hears(t, site)
	})
}
