package browser

import (
	"path"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"github.com/tamnd/learn3/account"
)

// These are the ten main tasks of learn3. Each one is done here as a person does it, and each page on the way is checked.

func TestRead(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	p := s.visitor(t)
	p.open("/library").check()
	p.open("/math").check()
	p.open("/math/L1").check()
	p.open("/math/L1/01-lines/01-equations").sees("Line").check()
	p.open("/math/L1/01-lines/02-two-lines").sees("Two lines meet in one point").check()
	p.open("/math/concepts/line").check()
	p.open("/math/item/thm:one-point").check()
	p.open("/math/L1/01-lines/01-equations").choose("Language", "vi").sees("Đường thẳng").check()
	p.open("/search?q=line").sees("Đường thẳng").check()
}

// The first page of a day says what to do now, and a person with a phone sees the button without scrolling.
func TestToday(t *testing.T) {
	t.Parallel()
	p := newSite(t).enter(t, "kim", "Kim", account.Owner)
	p.open("/today").sees("What do you want to learn?").check()
	p.open("/start").sees("Books to start with").check().open("/start/math/L1").sees("Where do you begin?").check()
	p.do(chromedp.Click(`input[name=days][value="4"]`))
	p.press("Start").sees("On your list, and you are ready for it", "Read").check()
	p.open("/math/L1/01-lines/01-equations").check().touch("Mark as read").sees("Section 1.1 is read")
	p.open("/today").sees("Your plan for today").check()
	p.do(chromedp.EmulateViewport(390, 700, chromedp.EmulateMobile))
	const seen = `(() => { const a = document.querySelector('.go-on .main'), r = a.getBoundingClientRect(); return a.contains(document.elementFromPoint(r.left + r.width / 2, r.bottom - 2)) })()`
	if !run[bool](p, seen) {
		t.Error("the button Continue is not on the first screen of a phone")
	}
	p.do(chromedp.EmulateViewport(1280, 900))
	p.follow("Continue").sees("Two lines meet in one point")
}

func TestNote(t *testing.T) {
	t.Parallel()
	p := newSite(t).enter(t, "kim", "Kim", account.Owner)
	p.open("/notes").check()
	p.open("/notes/new").check().fill("Title", "My lines").fill("Write...", "A [[line]] with $x^2$").press("Done").sees("My lines").check()
	p.open("/notes").sees("My lines").check()

	// A quick note stays on the page, and the person can take it back.
	run[int](p, `window.same = 1`)
	p.fill("Write a note", "Two lines meet once.").touch("Save").sees("Saved.", "Two lines meet once.").check()
	p.touch("Undo")
	run[int](p, `new Promise(done => { const wait = setInterval(() => document.querySelector('.sheets').innerText.includes('meet once') || (clearInterval(wait), done(1)), 50) })`)
	if got := run[string](p, `document.querySelector('.quick textarea').value`); got != "Two lines meet once." {
		t.Errorf("after Undo the field has %q", got)
	}
	p.touch("Save").sees("Two lines meet once.").fill("Write a note", "A second one.").touch("Save").sees("A second one.", "All 3")
	if run[int](p, `window.same || 0`) != 1 {
		t.Error("the page is a new one")
	}

	// A click in the text begins to write at this place.
	p.follow("My lines").check()
	if _, err := chromedp.RunResponse(p.ctx, chromedp.Click(chromedp.CSS("article .text.paper"))); err != nil {
		t.Fatal(err)
	}
	p.sees("Done")
	if got := run[string](p, `document.activeElement.name`); got != "text" {
		t.Errorf("the field with the cursor is %q", got)
	}
}

func TestAsk(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	kim, lan := s.enter(t, "kim", "Kim", account.Owner), s.enter(t, "lan", "Lan", account.Member)
	kim.open("/questions").check()
	kim.open("/threads/new?about=stmt:math/thm:one-point").check().fill("The question in one line", "Why only one?").fill("What do you not understand?", "I see two lines.").press("Ask").sees("Why only one?")
	at := kim.address()
	lan.open(at).fill("Write an answer...", "Because they are not parallel.").press("Answer").sees("not parallel").check()
	kim.open(at).sees("not parallel").press("This is the answer").sees("not parallel").check()
	kim.open("/questions").sees("Why only one?").check()
	kim.open("/notifications").check()
}

func TestPractise(t *testing.T) {
	t.Parallel()
	p := newSite(t).enter(t, "kim", "Kim", account.Owner)
	p.open("/practice").check()
	p.open("/math/L1/01-lines/exercises").check().follow("Try it").sees("Find the point").check()
	p.fill("Your solution", "It is $(1, 1)$.").press("Compare with the solution").sees("How did it go?").check()
	p.press("Right").sees("Another one", "Try again").check()
	p.open("/practice").sees("Find the point", "Find the common point of").check()

	// The site chooses an exercise from what the person read.
	p.open("/math/L1/01-lines/02-two-lines").touch("Mark as read").sees("Section 1.2 is read")
	p.open("/practice").follow("Give me an exercise").sees("Your solution").check()
	p.press("I did it on paper").check().press("Not yet").sees("Look again at").check()
}

func TestReview(t *testing.T) {
	t.Parallel()
	p := newSite(t).enter(t, "kim", "Kim", account.Owner)
	p.open("/review").check()
	p.open("/math/concepts/line").press("Make a card").sees("You have a card of this")
	p.open("/review").check().touch("Show the answer").sees("Good").check().press("Good").sees("1 card done today").check()
	p.open("/review/cards").sees("comes back").check()
}

func TestJoin(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	kim, lan := s.enter(t, "kim", "Kim", account.Owner), s.enter(t, "lan", "Lan", account.Member)
	kim.open("/groups").check()
	kim.open("/groups/new").check().fill("Name", "Topology").press("Make the group").sees("Topology").check()
	group := kim.address()
	kim.open(group + "/invites").check().press("Make an invite").check()
	code := path.Base(kim.link("/join/"))
	lan.open("/join/" + code).sees("Topology").check().press("Join").sees("2 members").check()
	lan.open(group+"/members").sees("Kim", "Lan").check()
}

func TestChat(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	kim, lan := s.enter(t, "kim", "Kim", account.Owner), s.enter(t, "lan", "Lan", account.Member)
	kim.open("/direct").check()
	kim.open("/direct/new?to=lan").check()
	kim.fill("Write a message", "Do you read chapter 1?").press("Send").sees("Do you read chapter 1?")
	at := kim.address()
	lan.open("/direct/requests").sees("Do you read chapter 1?").check().press("Accept").check()

	// Both have the page open, and a message comes with no new page.
	kim.open(at)
	lan.fill("Write a message", "Yes, since Monday.").touch("Send")
	kim.sees("Yes, since Monday.").fill("Write a message", "Then we talk tomorrow.").touch("Send")
	lan.sees("Then we talk tomorrow.").check()
	kim.check()
}

// A person writes a post with the keyboard only.
func TestPost(t *testing.T) {
	t.Parallel()
	p := newSite(t).enter(t, "kim", "Kim", account.Owner)
	p.open("/feed").check()
	p.tab("field", "Write a post...").do(chromedp.KeyEvent("What is $x^2$ for a #line?"))
	p.tab("button", "Post")
	if _, err := chromedp.RunResponse(p.ctx, chromedp.KeyEvent(kb.Enter)); err != nil {
		t.Fatal(err)
	}
	p.sees("Your post is here.").check()
	p.open("/@kim").sees("What is").check()
	p.open("/tags/line").sees("What is").check()
}

func TestPublish(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	p := s.enter(t, "kim", "Kim", account.Owner)
	p.open("/articles/mine").check()
	p.open("/articles/new").check().fill("Title", "What is a line?").fill("Write...", "A [[line]] is straight.").press("Done").sees("A draft").check()
	p.follow("Publish").check().press("Publish now").sees("What is a line?").check()
	at := p.address()
	s.visitor(t).open(at).sees("is straight").check().open("/articles").sees("What is a line?").check()
}

func TestErase(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.enter(t, "kim", "Kim", account.Owner)
	lan := s.enter(t, "lan", "Lan", account.Member)
	lan.open("/settings").check()
	lan.open("/settings/leave").check().fill("Password", secret).press("Leave").check()
	s.visitor(t).open("/signin").check()
}

// A person reads a section to its end. The end changes with no new page.
func TestSection(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	p := s.enter(t, "kim", "Kim", account.Owner)
	const section = "/math/L1/01-lines/02-two-lines"
	p.open(section).check()
	here := run[float64](p, `(document.querySelector('#read').scrollIntoView(), window.same = 1, scrollY)`)
	p.touch("Mark as read").sees("Section 1.2 is read", "What did you understand?", "Can you explain these?").check()
	p.fill("What did you understand?", "Two lines have one point, or none, or all.").touch("Save").sees("Two lines have one point, or none, or all.", "Share")
	p.touch("Keep it with 2 cards").touch("Make these cards").sees("You have 2 cards from this section").touch("Not yet")
	run[int](p, `new Promise(done => { const wait = setInterval(() => document.querySelector('#read [name=answer]') || (clearInterval(wait), done(1)), 50) })`)
	p.check()
	if now := run[float64](p, `window.same * scrollY`); now < here-50 {
		t.Errorf("the page was at %v and is at %v", here, now)
	}
	p.open(section).sees("you wrote:", "Two lines have one point, or none, or all.").check()

	// A person who only reads gets the tick too. The clock of the page is fast here.
	p.do(fast())
	p.open("/math/L1/01-lines/01-equations")
	run[int](p, `(document.querySelector('#read').scrollIntoView(), 0)`)
	p.sees("Chapter 1 is finished", "What you wrote in this chapter").check()
}
