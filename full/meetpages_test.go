package full_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

// A person puts meetings in the plan channel of their group, and the members find them on the pages that they use.
func TestMeetingPages(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		kim, lan, minh, visitor := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), enter(t, site, url, "minh", "Minh"), uitest.NewBrowser(t, url)
		kim.Open("/groups/new").Press("Make the group", "name", "Topology", "template", "community").Is(200)
		group, _, _ := strings.Cut(kim.URL, "?")
		lan.Open(group).Press("Join").Is(200)
		kim.Open(group+"/channels/new").Press("Make the channel", "name", "Our plan", "kind", "plan").Is(200)
		channel, _, _ := strings.Cut(kim.URL, "?")
		all := channel + "/meetings"
		kim.Open(channel).Sees("Topology Meetings").Misses("Next meetings")

		// The form says what is wrong, and keeps what Kim wrote.
		kim.Open(all).Is(200).Sees("Topology", "Our plan", "No meeting is planned.").Click("New meeting").Is(200).Sees("Each member sees it on their own clock.")
		kim.Press("Make the meeting", "title", "Reading circle", "starts", "tomorrow").Is(422).Sees("Write the day and the time as")
		start := time.Now().UTC().Add(3 * time.Hour).Truncate(time.Minute)
		clock := start.Format("2006-01-02T15:04")
		kim.Press("Make the meeting", "starts", clock, "zone", "Mars/Base").Is(422).Sees("There is no time zone with this name")
		if got := kim.Value("title"); got != "Reading circle" {
			t.Errorf("the title is now %q", got)
		}
		kim.Press("Make the meeting", "zone", "UTC", "place", "https://call.example.org/room?a=1", "note", "Read section 2.").Is(200)
		one, _, _ := strings.Cut(kim.URL, "?")
		kim.Sees("Reading circle", start.Weekday().String(), start.Format("15:04"), "(UTC)", "Read section 2.", "Add to calendar", "Change", "Delete")
		if got := kim.Link("Open the link"); got != "https://call.example.org/room?a=1" {
			t.Errorf("the link of the call is %s", got)
		}

		// Lan sees the meeting on the plan, on their first page and with their own meetings, but cannot change it.
		lan.Open(channel).Is(200).Sees("Next meetings", "Reading circle", "All meetings")
		lan.Open("/today").Is(200).Sees("Reading circle", "Open the link")
		lan.Open("/meetings").Is(200).Sees("Reading circle", "Topology", "In your calendar")
		lan.Open(one).Is(200).Sees("Add to calendar").Misses("Change the meeting", "Delete")
		lan.Open(one + "/edit").Is(200).Misses("Change the meeting")
		// The members say that they come, and a visitor does not see it.
		lan.Open(one).Misses("Who comes").Press("I will come").Is(200).Sees("Who comes LLan @lan")
		kim.Open(group).Sees("Next meeting", "Who comes").Press("I will come").Is(200).Sees("Topology", "Who comes KKim LLan")
		visitor.Open(one).Is(200).Misses("I will come", "Who comes", "Lan @lan")
		minh.Open(one).Is(200).Misses("I will come", "Who comes")
		if status := minh.Script(one+"/come", "come", "yes"); status != http.StatusForbidden {
			t.Errorf("Minh is not a member and comes: %d", status)
		}
		lan.Press("I will come").Is(200).Sees("Who comes KKim @kim").Misses("KKim @kim LLan")
		if status := lan.Script(one + "/delete"); status != http.StatusForbidden {
			t.Errorf("Lan can delete the meeting: %d", status)
		}
		lan.Open(all).Is(200).Misses("New meeting")
		minh.Open("/meetings").Is(200).Sees("No meeting is planned in your groups.").Misses("Reading circle")
		visitor.Open(all).Is(200).Sees("Reading circle").Misses("New meeting")
		if status, header, text := fetch(t, url+one[strings.Index(one, "/meetings"):]+"/meeting.ics"); status != http.StatusOK || !strings.HasPrefix(header.Get("Content-Type"), "text/calendar") || !strings.Contains(text, "SUMMARY:Reading circle\r\n") {
			t.Errorf("the calendar file: %d %v %s", status, header, text)
		}

		// A series is four meetings. Kim changes one, and deletes one and the later ones.
		kim.Open(one).Click("Change").Is(200).Press("Save", "title", "First evening").Is(200).Sees("First evening").Misses("Reading circle")
		kim.Open(all+"/new").Press("Make the meeting", "title", "Weekly", "starts", clock, "zone", "UTC", "weeks", "4").Is(200)
		if got := strings.Count(kim.Text, "Weekly"); got != 4 {
			t.Errorf("there are %d meetings: %s", got, kim.Text)
		}
		kim.Click("Weekly").Is(200)
		first, _, _ := strings.Cut(kim.URL, "?")
		kim.Click("Change").Is(200).Sees("This changes only this meeting.").Press("Save", "title", "The first one").Is(200)
		kim.Open(all).Click("Weekly").Click("Delete").Is(200).Sees("Which meetings?").Press("Delete", "which", "later").Is(200).Sees("The meeting is deleted.", "The first one", "First evening").Misses("Weekly")
		kim.Open(first).Is(200).Click("Delete").Press("Delete").Is(200).Misses("The first one")

		lan.Press("Use", "lang", "vi")
		lan.Open(one).Is(200).Sees("Thêm vào lịch").Misses("Add to calendar", start.Weekday().String())
		hears(t, site)
	})
}

// The calendar of a person shows the meetings of the groups that they are in now, and nobody else can find them.
func TestMeetingCalendar(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		enter(t, site, url, "kim", "Kim")
		lans := enter(t, site, url, "lan", "Lan")
		scopes := []string{"groups:read", "groups:write", "meetings:read", "meetings:write"}
		kim, lan := program(t, site, url, "kim", scopes...), program(t, site, url, "lan", scopes...)
		group := "/groups/" + kim("POST /groups", `{"name":"Linear algebra"}`, http.StatusCreated).ID
		lan("POST "+group+"/join", `{"code":"`+kim("POST "+group+"/invites", `{"uses":1}`, http.StatusCreated).Code+`"}`, http.StatusOK)
		channels := kim("GET "+group+"/channels", "", http.StatusOK).Items
		body := `{"title":"Circle","starts":"` + time.Now().UTC().Add(time.Hour).Format(time.RFC3339) + `","zone":"Europe/Paris","minutes":90,"channel":"`
		kim("POST /meetings", body+channels[1].ID+`"}`, http.StatusNotFound) // a chat has no meetings
		one := lan("POST /meetings", body+channels[0].ID+`"}`, http.StatusCreated).Items[0]
		if got := kim("GET /meetings", "", http.StatusOK).Items; len(got) != 1 || got[0].Title != "Circle" {
			t.Errorf("the meetings of Kim are %+v", got)
		}

		calendar := func() (int, string) {
			t.Helper()
			status, _, text := fetch(t, lans.Copy("copy"))
			return status, text
		}
		lans.Open("/meetings").Press("Make the address").Is(200).Sees("Copy this address now")
		if status, text := calendar(); status != http.StatusOK || !strings.Contains(text, "SUMMARY:Circle\r\n") {
			t.Errorf("the calendar: %d %s", status, text)
		}
		visitor := uitest.NewBrowser(t, url)
		visitor.Open("/meetings/" + one.ID).Is(404)
		visitor.Open("/plan/" + channels[0].ID + "/meetings").Is(404)

		// Lan leaves the group. The address works, but the meetings of the group are gone from it, also the one that Lan made.
		lan("DELETE "+group+"/members/lan", "", http.StatusNoContent)
		if status, text := calendar(); status != http.StatusOK || strings.Contains(text, "Circle") {
			t.Errorf("the calendar of a person who left: %d %s", status, text)
		}
		lan("GET /meetings/"+one.ID, "", http.StatusNotFound)
		kim("GET /meetings/"+one.ID, "", http.StatusOK)

		old := lans.Copy("copy")
		lans.Open("/meetings").Sees("You made the address on").Misses("Copy this address now").Press("Make a new address").Is(200)
		if status, _, _ := fetch(t, old); status != http.StatusNotFound {
			t.Errorf("the old address: %d", status)
		}
		if status, _ := calendar(); status != http.StatusOK {
			t.Errorf("the new address: %d", status)
		}
		old = lans.Copy("copy")
		lans.Open("/meetings").Press("Stop the address").Is(200).Sees("The address does not work any more.")
		if status, _, _ := fetch(t, old); status != http.StatusNotFound {
			t.Errorf("the address after the stop: %d", status)
		}

		kim("DELETE /channels/"+channels[0].ID, "", http.StatusNoContent)
		kim("GET /meetings/"+one.ID, "", http.StatusNotFound)
		hears(t, site)
	})
}
