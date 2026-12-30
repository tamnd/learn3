// Package day has the days of a person. A day begins at 4 in the morning on the clock of the person, so a late evening belongs to the day before.
package day

import (
	"time"

	"github.com/tamnd/learn3/errs"
)

// Morning is the hour when a new day begins.
const Morning = 4

// Day is a day as the number of days after 1 January 1970. The next day is one more.
type Day int

// Of returns the day of a time on its own clock. Give it the zone of the person first, with time.Time.In.
func Of(t time.Time) Day {
	y, m, d := t.Date()
	if t.Hour() < Morning {
		d--
	}
	return Day(time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Unix() / (24 * 60 * 60))
}

// Parse reads a day as 2027-03-01.
func Parse(text string) (Day, error) {
	t, err := time.Parse(time.DateOnly, text)
	if err != nil || t.Year() < 1970 {
		return 0, errs.New(errs.Invalid, "write a day as 2027-03-01")
	}
	return Day(t.Unix() / (24 * 60 * 60)), nil
}

// Time returns the day as a date in UTC, for a text that shows it.
func (d Day) Time() time.Time { return time.Unix(int64(d)*24*60*60, 0).UTC() }

// Start returns the time when the day begins in a zone. The day ends when the next one begins.
func (d Day) Start(zone *time.Location) time.Time {
	y, m, n := d.Time().Date()
	return time.Date(y, m, n, Morning, 0, 0, 0, zone)
}

// Monday returns the first day of the week of the day.
func (d Day) Monday() Day { return d - (d+3)%7 } // 1 January 1970 was a Thursday

func (d Day) String() string { return d.Time().Format(time.DateOnly) }

// MarshalText writes the day as 2027-03-01.
func (d Day) MarshalText() ([]byte, error) { return []byte(d.String()), nil }

// UnmarshalText reads a day as 2027-03-01.
func (d *Day) UnmarshalText(b []byte) (err error) {
	*d, err = Parse(string(b))
	return err
}
