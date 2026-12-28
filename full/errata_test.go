package full_test

import (
	"net/url"
	"strings"
	"testing"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

const next = `"edition": "2026.12.28"`

// A reader reports an error in a section. An editor sorts it, and the reporter says if the next edition is right.
func TestErrata(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, address string) {
		install(t, site)
		kim, lan, visitor := enter(t, site, address, "kim", "Kim"), enter(t, site, address, "lan", "Lan"), uitest.NewBrowser(t, address)

		const page = "/math/L1/01-lines/02-two-lines"
		visitor.Open(page).Is(200).Misses("Report an error", "Reports that wait")
		visitor.Open("/questions/errors").Is(200).Sees("No report waits here.").Misses("Report an error")
		visitor.Open("/questions/errors/new?about=exercise:math/exr:meet").Sees("Sign in")
		lan.Open("/questions/errors/new").Is(404)
		lan.Open("/questions/errors/new?about=nothing").Is(404)
		lan.Open("/questions/errors/new?about=exercise:math/exr:none").Is(404)

		lan.Open(page).Click("Report an error").Is(200).Sees("Two lines", "What is wrong?")
		lan.Press("Send", "text", "").Is(422)
		lan.Press("Send", "text", "The program is wrong.\n\nIt can divide by zero, ask @kim.").Is(200).Sees("Thank you. Your report is here.", "The program is wrong.", "new", "In edition 2026.12.27").Misses("For the editors")
		whole, _, _ := strings.Cut(lan.URL, "?")

		// The script of the reader sends the words and the block.
		words := url.Values{"about": {"section:math/L1/01-lines/02-two-lines"}, "block": {"thm:one-point"}, "quote": {"exactly one common  point"}, "lang": {"en"}}
		lan.Open("/questions/errors/new?"+words.Encode()).Is(200).Sees("Two lines meet in one point", "exactly one common point").Misses("Reports about the same text")
		lan.Press("Send", "text", "Say what happens for equal lines.").Is(200).Sees("exactly one common point")
		report, _, _ := strings.Cut(lan.URL, "?")
		lan.Open("/questions/errors/new?"+words.Encode()).Sees("Reports about the same text", "Say what happens for equal lines.")

		visitor.Open(page).Misses("Report an error").Click("Reports that wait").Is(200).Sees("The program is wrong.")
		visitor.Open("/math/item/thm:one-point").Click("Reports that wait").Is(200).Sees("Say what happens for equal lines.", "new").Misses("The program is wrong.")
		visitor.Open("/questions").Misses("The program is wrong.")
		lan.Open("/questions/yours").Sees("The program is wrong.", "Say what happens for equal lines.")

		// Only an editor can sort the reports. The form for the issue has all that a person needs there.
		visitor.Open(report).Is(200).Misses("For the editors", "Write an issue on GitHub")
		lan.Open(report).Misses("For the editors")
		kim.Open(whole).Sees("For the editors")
		body := issue(t, kim)
		for _, want := range []string{"Where: `L1/01-lines/02-two-lines`", "Edition: 2026.12.27", "Language: en", "The program is wrong.", "@\u200bkim", "The report: " + whole} {
			if !strings.Contains(body, want) {
				t.Errorf("the issue does not have %q:\n%s", want, body)
			}
		}
		kim.Open(report)
		if body := issue(t, kim); !strings.Contains(body, "`thm:one-point` in `L1/01-lines/02-two-lines`") || !strings.Contains(body, "> exactly one common point") {
			t.Errorf("the issue is:\n%s", body)
		}
		kim.Press("Save", "state", "accepted", "issue", "github.com/12").Is(422).Sees("Write the address of the issue")
		kim.Press("Save", "state", "accepted", "issue", "https://github.com/tamnd/learn3/issues/12").Is(200).Sees("accepted", "Issue at the source").Misses("Write an issue on GitHub")
		lan.Open(report).Press("Comment", "text", "Thank you.").Is(200).Sees("Thank you.", "sent the report")

		// The next edition changes the theorem.
		install(t, site, `"edition": "2026.12.27"`, next, "have exactly one common point", "have one and only one common point")
		revise(t, site)
		visitor.Open(report).Sees("Edition 2026.12.28 changed this text.").Misses("Is it right now?")
		visitor.Open(whole).Sees("Edition 2026.12.28 changed this text.")
		lan.Open(report).Sees("Is it right now?").Press("No, it is still wrong").Is(200).Sees("accepted").Misses("Is it right now?")
		install(t, site, `"edition": "2026.12.27"`, `"edition": "2026.12.29"`, "have exactly one common point", "are different lines and have one common point")
		revise(t, site)
		lan.Open(report).Sees("Edition 2026.12.29 changed this text.").Press("Yes, it is right").Is(200).Sees("corrected").Misses("Is it right now?")
		visitor.Open("/questions/errors").Misses("Say what happens for equal lines.").Click("Show the finished reports too").Is(200).Sees("Say what happens for equal lines.", "corrected").Click("Only the reports that wait").Misses("Say what happens for equal lines.")

		visitor.Press("Use", "lang", "vi").Open(report).Is(200).Sees("đã sửa đúng", "Trong ấn bản 2026.12.28")
	})
}

// A report about an exercise can give its solution away, so it is closed until the reader opens it.
func TestErratumOfExercise(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, address string) {
		install(t, site)
		kim, lan, visitor := enter(t, site, address, "kim", "Kim"), enter(t, site, address, "lan", "Lan"), uitest.NewBrowser(t, address)
		lan.Open("/math/item/exr:meet").Click("Report an error").Is(200).Press("Send", "text", "The answer must be 7.").Is(200).Sees("Error in Find the point").Misses("This text can give the solution away")
		report, _, _ := strings.Cut(lan.URL, "?")
		visitor.Open(report).Is(200).Sees("Error in Find the point", "This text can give the solution away")
		visitor.Open("/questions/errors").Sees("Error in Find the point").Misses("The answer must be 7.")

		two := enterAgain(t, address, "lan")
		two.Open(report).Click("Edit").Is(200).Sees("Edit the report")
		lan.Open(report).Click("Edit").Press("Save", "text", "The answer must be 8.").Is(200).Sees("The answer must be 8.", "edited")
		two.Press("Save", "text", "The answer must be 9.").Is(409).Sees("The text now", "The answer must be 8.")
		kim.Open(report + "/edit").Is(403)

		// A comment below it has pages of its own to change and delete it.
		kim.Open(report).Press("Comment", "text", "I look at it.").Is(200).ClickIn("I look at it.", "Edit").Is(200).Sees("Error in Find the point").Press("Save", "text", "I looked at it.").Is(200).Sees("I looked at it.")
		lan.Open(report).ClickIn("I looked at it.", "Reply").Is(200).Press("Reply", "text", "Good.").Is(200).Sees("Good.")
		lan.Open(report).Click("Delete").Is(200).Press("Delete").Is(200).Sees("The text is deleted.")
		visitor.Open(report).Is(200).Sees("I looked at it.").Misses("The answer must be 8.")
		visitor.Open("/questions/errors").Sees("No report waits here.")
	})
}

// issue returns the text of the prepared issue on the page.
func issue(t *testing.T, b *uitest.Browser) string {
	t.Helper()
	u, err := url.Parse(b.Link("Write an issue on GitHub"))
	if err != nil {
		t.Fatal(err)
	}
	if u.Host != "github.com" || u.Path != "/tamnd/learn3/issues/new" {
		t.Errorf("the form is at %s%s", u.Host, u.Path)
	}
	return u.Query().Get("body")
}

// revise does the work of the hourly job.
func revise(t *testing.T, site *full.Site) {
	t.Helper()
	if err := site.Questions.Revise(t.Context()); err != nil {
		t.Fatal(err)
	}
}
