package notify

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
)

// at sets the clock of the site, as "01-02 19:00" in UTC, and does the work that is due.
func (w *world) at(clock string) {
	w.t.Helper()
	now, err := time.Parse("2006-01-02 15:04", "2027-"+clock)
	w.ok(err)
	w.now = now
	w.ok(w.habits(w.ctx))
}

// mails checks the letters that went out since the last call. Each one is "address: subject".
func (w *world) mails(want ...string) []string {
	w.t.Helper()
	got, texts := []string{}, []string{}
	for _, m := range w.box.Take() {
		got, texts = append(got, m.To+": "+m.Subject), append(texts, m.Text)
		if !strings.Contains(m.Text, m.Stop) && !strings.Contains(m.Text, "last reminder") && !strings.Contains(m.Text, "lời nhắc cuối cùng") || !strings.Contains(m.Stop, StopPath) {
			w.t.Errorf("the letter %q has no link to stop it: %s\n%s", m.Subject, m.Stop, m.Text)
		}
	}
	if !slices.Equal(got, want) {
		w.t.Fatalf("at %s the letters are\n%s\nwant\n%s", w.now, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	return texts
}

// wants changes the settings of a person.
func (w *world) wants(p id.ID, c Change) Settings {
	w.t.Helper()
	x, err := w.Set(w.ctx, as(p), c)
	w.ok(err)
	return x
}

// has checks the time of the reminder of a person.
func (w *world) has(p id.ID, reminder string) {
	w.t.Helper()
	if x, err := w.Settings(w.ctx, as(p)); err != nil || x.Reminder != reminder {
		w.t.Fatalf("the reminder is at %q, %v, want %q", x.Reminder, err, reminder)
	}
}

const numbered = "1.2 Two lines, 12 minutes"

var twoLines = Lesson{Number: "1.2", Title: "Two lines", URL: "/math/L1/01-lines/02-two-lines", Minutes: 12}

func TestReminder(t *testing.T) {
	each(t, func(w *world) {
		w.lesson = twoLines
		w.at("01-02 20:00")
		w.mails() // nobody asked for a reminder

		for _, bad := range []string{"7", "7:00", "24:00", "19:60", "19:00:00", "evening"} {
			_, err := w.Set(w.ctx, as(kim), Change{Reminder: new(bad)})
			w.kind(errs.Invalid, err)
		}
		// Switching it on after the time of today does not send the one of today.
		if x := w.wants(kim, Change{Reminder: new("19:00")}); x.Reminder != "19:00" {
			t.Fatal(x.Reminder)
		}
		w.at("01-02 20:01")
		w.at("01-03 18:59")
		w.mails()
		w.at("01-03 19:00")
		text := w.mails("kim@example.org: " + numbered)[0]
		for _, want := range []string{"Hello @kim", "https://learn.example" + twoLines.URL, "https://learn.example" + SettingsPath, "?of=reminder"} {
			if !strings.Contains(text, want) {
				t.Errorf("the reminder does not have %q:\n%s", want, text)
			}
		}
		w.at("01-03 19:05")
		w.mails() // one for each day

		// On a day when the person learned already, there is nothing to say. The same is true when nothing is next.
		w.lesson.Did = true
		w.at("01-04 19:00")
		w.lesson.Did = false
		w.at("01-04 19:05")
		w.lesson.URL = ""
		w.at("01-05 19:00")
		w.lesson = twoLines
		w.at("01-05 19:05")
		w.mails()

		// The site was off for a while. A reminder in the night is of no use.
		w.at("01-06 21:01")
		w.mails()
		w.at("01-07 20:59")
		w.mails("kim@example.org: " + numbered)

		w.wants(kim, Change{Reminder: new("")})
		w.at("01-08 19:00")
		w.mails()
		w.has(kim, "")
	})
}

func TestReminderZone(t *testing.T) {
	each(t, func(w *world) {
		w.lesson = twoLines
		w.lang[kim] = "vi"
		w.wants(kim, Change{Reminder: new("06:30"), Zone: new("Asia/Ho_Chi_Minh")})
		w.at("01-02 23:29")
		w.mails()
		w.at("01-02 23:30")
		if text := w.mails("kim@example.org: 1.2 Two lines, 12 phút")[0]; !strings.Contains(text, "Chào @kim") {
			t.Error(text)
		}
		// The quiet hours are for news from others. The person chose the time of the reminder.
		w.wants(kim, Change{Reminder: new("23:00"), QuietFrom: new(22), QuietTo: new(7)})
		w.at("01-03 16:00")
		w.mails("kim@example.org: 1.2 Two lines, 12 phút")
	})
}

func TestReminderEnds(t *testing.T) {
	each(t, func(w *world) {
		w.lesson = twoLines
		w.wants(kim, Change{Reminder: new("19:00")})
		for day := 3; day <= 4; day++ {
			w.at(fmt.Sprintf("01-%02d 19:00", day))
			w.mails("kim@example.org: " + numbered)
		}
		// A visit starts the count again.
		w.lesson.Seen = w.now.Add(time.Hour)
		for day := 5; day <= 6; day++ {
			w.at(fmt.Sprintf("01-%02d 19:00", day))
			if text := w.mails("kim@example.org: " + numbered)[0]; strings.Contains(text, "last reminder") {
				t.Errorf("the letter of day %d says that it is the last one", day)
			}
		}
		w.has(kim, "19:00")
		w.at("01-07 19:00")
		if text := w.mails("kim@example.org: " + numbered)[0]; !strings.Contains(text, "This is the last reminder for now.") {
			t.Errorf("the last reminder does not say so:\n%s", text)
		}
		w.has(kim, "")
		w.at("01-08 19:00")
		w.mails()

		// When it is on again, it counts from the start.
		w.wants(kim, Change{Reminder: new("19:00")})
		w.at("01-09 19:00")
		if text := w.mails("kim@example.org: " + numbered)[0]; strings.Contains(text, "last reminder") {
			t.Error("the first letter says that it is the last one")
		}
	})
}

func TestReminderPush(t *testing.T) {
	each(t, func(w *world) {
		w.lesson = twoLines
		v, _ := w.signs(kim, 7, "Firefox")
		w.phones.Take() // the first message, which says that it works
		w.wants(kim, Change{Reminder: new("19:00")})
		w.at("01-03 19:00")
		w.gets("7: " + numbered + " | Your reminder to learn | " + twoLines.URL)
		w.mails()
		w.at("01-04 19:00")
		w.at("01-05 19:00")
		w.gets("7: "+numbered+" | Your reminder to learn | "+twoLines.URL, "7: "+numbered+" | This is the last reminder for now. You can turn it on again in the settings. | "+twoLines.URL)
		w.has(kim, "")

		// A person with no device and no address gets nothing, and the count does not go up.
		delete(w.signed, v.Session)
		w.noMail = []id.ID{kim}
		w.wants(kim, Change{Reminder: new("19:00")})
		for day := 6; day <= 9; day++ {
			w.at(fmt.Sprintf("01-%02d 19:00", day))
		}
		w.gets()
		w.mails()
		w.has(kim, "19:00")
	})
}

func TestStopHabits(t *testing.T) {
	each(t, func(w *world) {
		w.lesson, w.work = twoLines, Work{Days: 1}
		w.wants(kim, Change{Reminder: new("18:00"), Week: new(true)})
		stops := map[string]string{}
		w.at("01-03 18:00")
		for _, m := range w.box.Take() {
			code, of, _ := strings.Cut(strings.TrimPrefix(m.Stop, "https://learn.example"+StopPath), "?of=")
			stops[of] = code
		}
		if len(stops) != 2 || stops[StopWeek] == "" || stops[StopWeek] != stops[StopReminder] {
			t.Fatalf("the links to stop are %q", stops)
		}
		w.kind(errs.NotFound, w.Stop(w.ctx, "other", StopWeek))
		w.kind(errs.NotFound, w.Stop(w.ctx, stops[StopWeek], "other"))

		// Each link stops its own letter.
		w.ok(w.Stop(w.ctx, stops[StopWeek], StopWeek))
		if x, err := w.Settings(w.ctx, as(kim)); err != nil || x.Week || x.Reminder != "18:00" || x.Letters == Never {
			t.Fatalf("%+v, %v", x, err)
		}
		w.ok(w.Stop(w.ctx, stops[StopReminder], StopReminder))
		if x, err := w.Settings(w.ctx, as(kim)); err != nil || x.Reminder != "" || x.Letters == Never {
			t.Fatalf("%+v, %v", x, err)
		}
		w.at("01-10 18:00")
		w.mails()
	})
}

func TestWeek(t *testing.T) {
	each(t, func(w *world) {
		w.work = Work{Days: 4, Sections: 3, Exercises: 1, Sentences: 2, Next: twoLines, Goals: []Goal{{Group: "Topology 101", Title: "Lines", People: 3, Read: 4, All: 6}}}
		w.at("01-03 17:00")
		w.mails() // nobody asked for it
		w.wants(kim, Change{Week: new(true)})
		w.at("01-03 17:05")
		w.mails() // the time of this week was before

		w.at("01-09 17:00")
		w.at("01-10 16:59")
		w.mails()
		w.at("01-10 17:00")
		text := w.mails("kim@example.org: Your week: you learned on 4 days")[0]
		for _, want := range []string{"- 4 days with something learned\n- 3 sections read\n- 1 exercise tried\n- 2 sentences about what you understood\n", "\"Lines\": 4 of 6 sections for 3 people", numbered, "https://learn.example" + twoLines.URL, "?of=week"} {
			if !strings.Contains(text, want) {
				t.Errorf("the letter does not have %q:\n%s", want, text)
			}
		}
		if strings.Contains(text, "\n\n\n") {
			t.Errorf("the letter has two empty lines:\n%s", text)
		}
		w.at("01-10 17:05")
		w.at("01-11 10:00")
		w.mails()

		// A week without work has no letter.
		w.work = Work{}
		w.at("01-17 17:00")
		w.work = Work{Days: 1}
		w.at("01-17 17:05")
		w.mails()

		// The letter waits for the end of the quiet hours, in the time of the person. After a day it is too old.
		w.lang[kim] = "vi"
		w.wants(kim, Change{QuietFrom: new(16), QuietTo: new(20), Zone: new("Asia/Ho_Chi_Minh")})
		w.at("01-24 12:59")
		w.mails()
		w.at("01-24 13:00")
		if text := w.mails("kim@example.org: Tuần của bạn: bạn đã học 1 ngày")[0]; strings.Contains(text, "Tiếp theo") || strings.Contains(text, "cùng nhau") || strings.Contains(text, "\n\n\n") {
			t.Errorf("the letter has empty parts:\n%s", text)
		}
		w.at("02-01 10:01")
		w.mails()
		w.noMail = []id.ID{kim}
		w.at("02-07 13:00")
		w.mails()
	})
}

func TestHabitProblems(t *testing.T) {
	each(t, func(w *world) {
		w.lesson, w.work = twoLines, Work{Days: 2}
		for _, p := range []id.ID{kim, lan} {
			w.wants(p, Change{Reminder: new("17:00"), Week: new(true)})
		}
		// A problem does not use up the letter: it goes out at the next try.
		w.broken = errors.New("the library is away")
		w.now = time.Date(2027, 1, 3, 17, 0, 0, 0, time.UTC)
		if err := w.habits(w.ctx); !errors.Is(err, w.broken) {
			t.Fatal(err)
		}
		w.mails()
		w.broken = nil

		// Lan left the site.
		w.left = []id.ID{lan}
		w.at("01-03 17:05")
		w.mails("kim@example.org: "+numbered, "kim@example.org: Your week: you learned on 2 days")
	})
}
