package full_test

import (
	"strings"
	"testing"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

// A person asks about an exercise, and another person answers. The page of the exercise and the page of its section show the question.
func TestQuestions(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		kim, lan, visitor := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), uitest.NewBrowser(t, url)

		visitor.Open("/questions").Is(200).Sees("There is no question here yet.").Misses("Ask a question")
		visitor.Open("/threads/new").Sees("Sign in")
		visitor.Open("/math/item/exr:meet").Is(200).Misses("Ask a question")

		// The form can take the work on the exercise.
		kim.Open("/math/item/exr:meet").Press("Save for later", "text", "I put $x = 1$ in the first one.").Is(200)
		kim.Open("/math/item/exr:meet").Sees("Nobody asked about this yet.").Click("Ask a question").Is(200).Sees("Find the point")
		kim.Press("Ask", "title", "").Is(422)
		kim.Press("Put in my work on the exercise", "title", "Why is there only one $x$?", "text", "I see two lines.").Is(200)
		if got := kim.Value("tried"); got != "I put $x = 1$ in the first one." {
			t.Errorf("the work is %q", got)
		}
		kim.Press("Put in my work on the exercise").Is(200)
		if got := kim.Value("tried"); strings.Count(got, "I put") != 1 {
			t.Errorf("the work is there twice: %q", got)
		}
		kim.Press("Ask").Is(200).Sees("Why is there only one", "I see two lines.", "Tried so far", "Find the point")
		question, _, _ := strings.Cut(kim.URL, "?")

		// It is on the pages of the exercise, of its section, and of nothing else.
		for _, page := range []string{"/questions", "/questions/open", "/math/item/exr:meet", "/math/L1/01-lines/exercises", "/questions?about=section:math/L1/01-lines/exercises"} {
			visitor.Open(page).Is(200).Sees("Why is there only one", "0 answers")
		}
		visitor.Open("/math/item/chk:parallel").Is(200).Misses("Why is there only one")
		visitor.Open("/questions?about=exercise:math/chk:parallel").Is(200).Sees("There is no question here yet.")
		visitor.Open("/questions?about=nothing").Is(404)
		lan.Open("/questions/yours").Sees("You have no question here.")
		lan.Open("/threads/new?about=exercise:math/exr:meet").Sees("Questions about the same thing", "Why is there only one")

		// A solution is closed for a person who did not finish the exercise.
		visitor.Open(question).Is(200).Sees("Sign in to answer")
		lan.Open(question).Press("Answer", "text", "").Is(422).Sees("The text is empty")
		lan.Open(question).Press("Answer", "text", "Look at the second equation.", "gives", "hint").Is(200).Sees("hint", "1 answer")
		lan.Open(question).Press("Answer", "text", "The point is $(1, 1)$.", "gives", "solution").Is(200).Sees("solution", "2 answers").Misses("Lan gives the solution")
		visitor.Open(question).Sees("Lan gives the solution", "Look at the second equation.")
		kim.Open(question).Sees("Lan gives the solution")

		// A reply below the closed answer opens it.
		kim.ClickIn("The point is", "Reply").Is(200).Sees("Lan", "The point is").Press("Reply", "text", "Thank you, I have it.").Is(200).Sees("Thank you, I have it.", "asked this")
		if !strings.Contains(kim.URL, "open=") || !strings.Contains(kim.URL, "#c") {
			t.Errorf("the reply is at %s", kim.URL)
		}

		// The answer that solved it is the first one, and the question is not open any more.
		lan.Open(question).Misses("This is the answer")
		kim.PressIn("The point is", "This is the answer").Is(200).Sees("the answer")
		if solved, hint := strings.Index(kim.Text, "The point is"), strings.Index(kim.Text, "Look at the second"); solved > hint {
			t.Error("the marked answer is not the first one")
		}
		visitor.Open("/questions/open").Misses("Why is there only one")
		visitor.Open("/questions").Sees("It has an answer that helped.")
		kim.PressIn("The point is", "This is the answer").Is(200)
		visitor.Open("/questions/open").Sees("Why is there only one")

		// A person who finished the exercise sees the solution at once.
		visitor.Open(question).Sees("Lan gives the solution")
		kim.Open("/math/item/exr:meet").Press("Compare with the solution", "text", "$(1, 1)$").Is(200).Press("Right").Is(200)
		kim.Open(question).Misses("Lan gives the solution").Sees("The point is")

		visitor.Press("Use", "lang", "vi").Open(question).Sees("2 câu trả lời", "Lan đưa ra lời giải", "Đăng nhập để trả lời")
	})
}

// The author changes and deletes a text, and the talk of the other people stays.
func TestQuestionChanges(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim, lan, visitor := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), uitest.NewBrowser(t, url)
		kim.Open("/questions").Click("Ask a question").Press("Ask", "title", "Is zero even?", "text", "First text.").Is(200)
		question, _, _ := strings.Cut(kim.URL, "?")
		two := enterAgain(t, url, "kim")
		two.Open(question).Click("Edit")
		kim.Open(question).Click("Edit").Is(200).Press("Save", "text", "Second text.").Is(200).Sees("Second text.", "edited").Misses("First text.")
		two.Press("Save", "text", "Third text.").Is(409).Sees("The text changed after you opened it.", "The text now", "Second text.")
		if got := two.Value("text"); got != "Third text." {
			t.Errorf("the text is %q", got)
		}
		two.Press("Save").Is(200).Sees("Third text.")
		visitor.Open(question+"/history").Is(200).Sees("First text.", "Second text.", "Third text.", "current")
		lan.Open(question + "/edit").Is(403)
		lan.Open(question + "/delete").Is(403)

		lan.Open(question).Press("Answer", "text", "Yes, it is two times zero.").Is(200)
		answer := lan.URL
		lan.ClickIn("Yes, it is", "Edit").Is(200).Press("Save", "text", "Yes. It is two times zero.").Is(200).Sees("Yes. It is two times zero.")
		if err := site.App.Bus().Drain(t.Context()); err != nil {
			t.Fatal(err)
		}
		// Kim says that it helped. Lan cannot say it of their own answer.
		lan.Open(answer).Misses("This helped me")
		kim.Open(question).PressIn("Yes. It is", "This helped me").Is(200)

		kim.Open(question).Click("Delete").Is(200).Sees("Delete this question?", "Is zero even?").Press("Delete").Is(200).Sees("The question is deleted.")
		visitor.Open("/questions").Misses("Is zero even?")
		visitor.Open(question).Is(200).Sees("This question was deleted.", "Yes. It is two times zero.").Misses("Third text.", "Is zero even?")
		lan.Open(question).Misses("Your answer").ClickIn("Yes. It is", "Delete").Is(200).Press("Delete").Is(200).Sees("The text is deleted.")
		visitor.Open(question).Is(404)
	})
}

// A moderator reads a report about an answer and hides it. The page keeps a place without the text.
func TestQuestionReport(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim, lan, minh := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), enter(t, site, url, "minh", "Minh")
		minh.Open("/threads/new").Press("Ask", "title", "Is one prime?").Is(200)
		question, _, _ := strings.Cut(minh.URL, "?")
		lan.Open(question).Press("Answer", "text", "Buy my watches.").Is(200)
		minh.Open(question).ClickIn("Buy my", "Reply").Press("Reply", "text", "Please stop.").Is(200)
		minh.Open(question).ClickIn("Buy my", "Report").Is(200).Press("Send", "reason", "spam").Is(200).Click("Go back").Is(200)
		if !strings.Contains(minh.URL, question+"#c") {
			t.Errorf("the way back goes to %s", minh.URL)
		}
		kim.Open("/moderation/queue").Click("Is one prime?").Is(200).Sees("Buy my watches.").Press("Save", "kind", "hide", "reason", "This is an advertisement.").Is(200)
		minh.Open(question).Is(200).Sees("A moderator hid this answer.", "Please stop.").Misses("Buy my watches.")
		lan.Open(question).Sees("so only you see it", "Buy my watches.")
		lan.Open("/moderation").Sees("A moderator hid your text.")
	})
}
