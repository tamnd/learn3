package rhythm

import (
	"testing"

	"github.com/tamnd/learn3/day"
)

// The weeks of the tests count from this Monday.
var monday = must("2027-03-01")

func must(text string) day.Day {
	x, err := day.Parse(text)
	if err != nil {
		panic(err)
	}
	return x
}

// weeks returns days with work, with so many days in each week. The last number is the week of 1 March 2027.
func weeks(numbers ...int) (list []day.Day) {
	for i, n := range numbers {
		for j := range n {
			list = append(list, monday-day.Day(7*(len(numbers)-1-i))+day.Day(j))
		}
	}
	return list
}

// ago returns the first days of some weeks before this week.
func ago(numbers ...day.Day) (list []day.Day) {
	for _, n := range numbers {
		list = append(list, monday-7*n)
	}
	return list
}

func TestRow(t *testing.T) {
	for name, c := range map[string]struct {
		days   []day.Day
		goals  []goal
		pauses []day.Day
		today  day.Day // after the Monday
		row    int
		weeks  int
		paused bool
	}{
		"nobody worked":                   {},
		"a first day":                     {days: weeks(1), weeks: 1},
		"a full first week":               {days: weeks(3), today: 2, row: 1, weeks: 1},
		"this week is not over":           {days: weeks(3, 4, 1), row: 2, weeks: 3},
		"this week has enough":            {days: weeks(3, 4, 3), today: 2, row: 3, weeks: 3},
		"a week without work":             {days: weeks(3, 3, 0, 3, 0), row: 1, weeks: 3},
		"a week with too few days":        {days: weeks(3, 3, 2, 3, 3), today: 2, row: 2, weeks: 5},
		"a long time without work":        {days: weeks(3, 3, 0, 0, 0), weeks: 2},
		"a pause does not break it":       {days: weeks(3, 3, 0, 0, 3, 0), pauses: ago(3, 2), row: 3, weeks: 3},
		"a pause with little work":        {days: weeks(3, 1, 3, 0), pauses: ago(2), row: 2, weeks: 3},
		"a pause with enough work":        {days: weeks(3, 3, 3, 0), pauses: ago(2), row: 3, weeks: 3},
		"a pause of one week of two":      {days: weeks(3, 0, 0, 3, 0), pauses: ago(2), row: 1, weeks: 2},
		"a pause now":                     {days: weeks(3, 3, 0), pauses: ago(0), row: 2, weeks: 2, paused: true},
		"a pause before the first week":   {days: weeks(3, 0), pauses: ago(3, 2), row: 1, weeks: 1},
		"a higher goal is not for before": {days: weeks(3, 3, 3), goals: []goal{{0, 3}, {monday, 5}}, today: 2, row: 2, weeks: 3},
		"a lower goal is not for before":  {days: weeks(2, 2, 2), goals: []goal{{0, 3}, {monday - 7, 2}}, today: 1, row: 2, weeks: 3},
		"a goal without the first row":    {days: weeks(3, 5), goals: []goal{{monday, 5}}, today: 4, row: 2, weeks: 2},
	} {
		s := judge(monday+c.today, c.days, c.goals, c.pauses)
		if s.Row != c.row || s.Weeks != c.weeks || s.Paused != c.paused || s.All != len(c.days) {
			t.Errorf("%s: %+v", name, s)
		}
	}
}

func TestSquares(t *testing.T) {
	old := make([]int, 27)
	old[0], old[1], old[26] = 7, 1, 2
	s := judge(monday, weeks(old...), nil, append(ago(30, 26, 25, 24, 2), monday+7))
	// The person was in the east yesterday, where Tuesday began already.
	if len(s.Days) != 2 || s.Days[0] != monday-7*25 || s.Days[1] != monday || s.All != 9 || s.Since != monday-7*26 || s.Done != 1 {
		t.Errorf("%+v", s)
	}
	want := []Pause{{monday - 7*26, 3}, {monday - 14, 1}, {monday + 7, 1}}
	if len(s.Pauses) != 3 || s.Pauses[0] != want[0] || s.Pauses[1] != want[1] || s.Pauses[2] != want[2] || want[0].Until() != monday-7*24+6 {
		t.Errorf("the pauses are %v", s.Pauses)
	}
}
