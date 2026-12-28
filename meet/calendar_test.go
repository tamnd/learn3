package meet

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

func TestWrite(t *testing.T) {
	start := time.Date(2027, 3, 1, 19, 0, 0, 0, time.FixedZone("", 7*3600))
	list := []Meeting{
		{ID: 5, Title: `Rank, kernel; and \im`, Group: ref.Card{Title: "Topology"}, Starts: start, Ends: start.Add(time.Hour), Place: "Room 5", Note: "One\nEND:VEVENT\r", Version: 3, Changed: start.AddDate(0, 0, -1)},
		{ID: 6, Title: strings.Repeat("đường thẳng ", 12), Starts: start, Ends: start.Add(time.Hour), Version: 1, Changed: start},
	}
	text := string(Write("https://learn.example.org:8443", "Học", list))
	want := strings.Join([]string{
		"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//learn3//meetings//EN", "CALSCALE:GREGORIAN", "X-WR-CALNAME:Học", "REFRESH-INTERVAL;VALUE=DURATION:PT1H", "X-PUBLISHED-TTL:PT1H",
		"BEGIN:VEVENT", "UID:" + id.ID(5).String() + "@learn.example.org", "SEQUENCE:2", "DTSTAMP:20270228T120000Z", "LAST-MODIFIED:20270228T120000Z", "DTSTART:20270301T120000Z", "DTEND:20270301T130000Z",
		`SUMMARY:Rank\, kernel\; and \\im`, "LOCATION:Room 5", `DESCRIPTION:Topology\n\nOne\nEND:VEVENT`, "URL:https://learn.example.org:8443/meetings/" + id.ID(5).String(), "END:VEVENT",
		"BEGIN:VEVENT",
	}, "\r\n") + "\r\n"
	if !strings.HasPrefix(text, want) {
		t.Errorf("got\n%s\nwant\n%s", text, want)
	}
	for line := range strings.SplitSeq(strings.TrimSuffix(text, "\r\n"), "\r\n") {
		if len(line) > 75 || line == "" || !utf8.ValidString(line) || strings.ContainsAny(line, "\r\n") {
			t.Errorf("the line %q has %d bytes", line, len(line))
		}
	}
	if whole := strings.ReplaceAll(text, "\r\n ", ""); !strings.Contains(whole, "\r\nSUMMARY:"+strings.Repeat("đường thẳng ", 12)+"\r\n") {
		t.Error("the long title is not whole")
	}
	if !strings.HasSuffix(text, "END:VEVENT\r\nEND:VCALENDAR\r\n") {
		t.Error("the end is missing")
	}
}

func TestLink(t *testing.T) {
	for place, want := range map[string]string{
		"Room 5":                       "",
		"https://call.example.org/a b": "https://call.example.org/a%20b",
		"http://call.example.org":      "http://call.example.org",
		"javascript:alert(1)":          "",
		"https:":                       "",
		"Room: 5":                      "",
	} {
		if got := (Meeting{Place: place}).Link(); got != want {
			t.Errorf("got %q for %q", got, place)
		}
	}
}
