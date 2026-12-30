package day_test

import (
	"encoding/json/v2"
	"testing"
	"time"

	"github.com/tamnd/learn3/day"
)

func TestOf(t *testing.T) {
	saigon, err := time.LoadLocation("Asia/Ho_Chi_Minh")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		at   time.Time
		want string
	}{
		{time.Date(1970, 1, 1, 12, 0, 0, 0, time.UTC), "1970-01-01"},
		{time.Date(2027, 3, 1, 3, 59, 59, 0, time.UTC), "2027-02-28"},
		{time.Date(2027, 3, 1, 4, 0, 0, 0, time.UTC), "2027-03-01"},
		{time.Date(2027, 3, 1, 20, 59, 0, 0, time.UTC).In(saigon), "2027-03-01"},
		{time.Date(2027, 3, 1, 21, 0, 0, 0, time.UTC).In(saigon), "2027-03-02"},
	} {
		d := day.Of(c.at)
		if d.String() != c.want {
			t.Errorf("the day of %s is %s and not %s", c.at, d, c.want)
		}
		if start, end := d.Start(c.at.Location()), (d + 1).Start(c.at.Location()); c.at.Before(start) || !c.at.Before(end) {
			t.Errorf("the day of %s goes from %s to %s", c.at, start, end)
		}
	}
}

// A day has 23 or 25 hours when the clocks change.
func TestStartWhenTheClocksChange(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	d, err := day.Parse("2027-03-27")
	if err != nil {
		t.Fatal(err)
	}
	if n := (d + 1).Start(berlin).Sub(d.Start(berlin)); n != 23*time.Hour {
		t.Errorf("the day has %s", n)
	}
}

func TestMonday(t *testing.T) {
	first, err := day.Parse("2026-12-28")
	if err != nil {
		t.Fatal(err)
	}
	for i := range day.Day(7) {
		if got := (first + i).Monday(); got != first {
			t.Errorf("the week of %s begins on %s", first+i, got)
		}
	}
	if first.Time().Weekday() != time.Monday {
		t.Errorf("%s is a %s", first, first.Time().Weekday())
	}
}

func TestText(t *testing.T) {
	d := day.Of(time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC))
	b, err := json.Marshal(d)
	if err != nil || string(b) != `"2027-03-01"` {
		t.Fatalf("%s, %v", b, err)
	}
	var back day.Day
	if err := json.Unmarshal(b, &back); err != nil || back != d {
		t.Errorf("%s, %v", back, err)
	}
	for _, wrong := range []string{"", "1.3.2027", "2027-13-01", "1969-12-31"} {
		if _, err := day.Parse(wrong); err == nil {
			t.Errorf("%q is a day", wrong)
		}
	}
}
