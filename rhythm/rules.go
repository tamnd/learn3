package rhythm

import (
	"slices"

	"github.com/tamnd/learn3/day"
)

// State is the rhythm of a person as it is today.
type State struct {
	Today  day.Day   `json:"today"`
	Goal   int       `json:"goal"`   // the days that the person wants in this week
	Done   int       `json:"done"`   // the days with work in this week
	Row    int       `json:"row"`    // the weeks in a row that had enough days. A pause is not in it, and it does not break it
	Weeks  int       `json:"weeks"`  // all weeks with work
	All    int       `json:"all"`    // all days with work
	Since  day.Day   `json:"since"`  // the first of them, or today
	Days   []day.Day `json:"days"`   // the days with work in the last 26 weeks. This week is the last one of them
	Paused bool      `json:"paused"` // this week is in a pause
	Pauses []Pause   `json:"pauses"` // the ones that are not older than the days, the first one first
}

// Pause has the weeks in which a person does not want to work.
type Pause struct {
	From  day.Day `json:"from"` // a Monday
	Weeks int     `json:"weeks"`
}

// last returns the Monday of the last week.
func (p Pause) last() day.Day { return p.From + day.Day(7*(p.Weeks-1)) }

// Until returns the last day.
func (p Pause) Until() day.Day { return p.last() + 6 }

// goal is how many days a person wants in a week, from a week on.
type goal struct {
	Week day.Day `json:"week"`
	Days int     `json:"days"`
}

// join puts weeks that follow each other into one pause. The weeks are in order.
func join(weeks []day.Day) []Pause {
	list := []Pause{}
	for _, w := range weeks {
		if n := len(list); n > 0 && list[n-1].last()+7 == w {
			list[n-1].Weeks++
		} else {
			list = append(list, Pause{w, 1})
		}
	}
	return list
}

// judge makes the state from the days, the goals and the weeks of the pauses. All of them are in order.
func judge(today day.Day, days []day.Day, goals []goal, pauses []day.Day) State {
	week := today.Monday()
	s := State{Today: today, Since: today, Days: []day.Day{}, Pauses: []Pause{}}
	done := map[day.Day]int{} // the days with work of each week
	for _, x := range days {
		if x > today {
			break // the person moved to the west
		}
		if s.All == 0 {
			s.Since = x
		}
		s.All++
		done[x.Monday()]++
		if x > week-7*Weeks+6 {
			s.Days = append(s.Days, x)
		}
	}
	wants := func(w day.Day) int {
		n := usualGoal
		for _, g := range goals {
			if g.Week <= w {
				n = g.Days
			}
		}
		return n
	}
	s.Goal, s.Done, s.Weeks, s.Paused = wants(week), done[week], len(done), slices.Contains(pauses, week)
	if s.Done >= s.Goal {
		s.Row++
	}
	// This week is not over, so it never ends the row.
	for w := week - 7; w >= s.Since.Monday(); w -= 7 {
		if done[w] >= wants(w) {
			s.Row++
		} else if !slices.Contains(pauses, w) {
			break
		}
	}
	for _, p := range join(pauses) {
		if p.last() > week-7*Weeks {
			s.Pauses = append(s.Pauses, p)
		}
	}
	return s
}
