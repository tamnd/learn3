package browser

import (
	"net/url"
	"path"
	"strings"
	"testing"
	"time"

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

// The keys of the keyboard open the main pages, but not while a person writes, and a person can switch them off.
func TestKeys(t *testing.T) {
	t.Parallel()
	p := newSite(t).enter(t, "kim", "Kim", account.Owner)
	path := func(want string) {
		t.Helper()
		if got := run[string](p, `new Promise(done => { let n = 0; const wait = setInterval(() => (location.pathname === "`+want+`" || ++n > 60) && (clearInterval(wait), done(location.pathname)), 50) })`); got != want {
			t.Errorf("the page is %s, not %s", got, want)
		}
	}
	p.open("/today")
	if _, err := chromedp.RunResponse(p.ctx, chromedp.KeyEvent("gn")); err != nil {
		t.Fatal(err)
	}
	path("/notes")
	p.fill("Write a note", "g t")
	path("/notes")
	run[int](p, `(document.activeElement.blur(), 1)`)
	p.do(chromedp.KeyEvent("?"))
	p.sees("Next post").check()
	run[int](p, `(document.querySelector(".key-list input").click(), document.querySelector(".key-list button").click(), 1)`)
	p.do(chromedp.KeyEvent("gt"))
	path("/notes")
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

// A person does the work of a day on a phone. They go from page to page with the links only, and type no address after the first one.
func TestDay(t *testing.T) {
	t.Parallel()
	p := newSite(t).enter(t, "kim", "Kim", account.Owner)
	p.do(chromedp.EmulateViewport(390, 844, chromedp.EmulateMobile))
	fits := func() {
		t.Helper()
		if over := run[int](p, `document.documentElement.scrollWidth - innerWidth`); over > 0 {
			t.Errorf("%s is %d pixels wider than the phone", p.address(), over)
		}
	}

	// The first day begins with a book, and its first section ends with a sentence and cards.
	p.open("/").sees("What do you want to learn?").follow("Lines in the plane").sees("Where do you begin?")
	fits()
	p.press("Start").follow("Continue").touch("Mark as read").sees("What did you understand?")
	p.fill("What did you understand?", "Two numbers and a constant give a line.").touch("Save").sees("Two numbers and a constant give a line.")
	fits()

	// The plan of a first day is one section. The next ones are one click away, and the last one has a statement for cards.
	p.follow("Today").sees("Done for today").follow("Read more").touch("Mark as read").sees("What did you understand?")
	p.follow("Today").sees("Your plan for today").follow("Continue").sees("Two lines meet in one point").touch("Mark as read").sees("What did you understand?")
	p.fill("What did you understand?", "The determinant says when two lines meet.").touch("Save").sees("The determinant says when two lines meet.").touch("Keep it with 2 cards").touch("Make these cards").sees("You have 2 cards from this section")

	// The cards and an exercise are in the plan of the day.
	p.follow("Today").sees("Your plan for today").follow("Review").touch("Show the answer").touch("Good").touch("Show the answer").press("Good").sees("2 cards done today")
	fits()
	p.follow("Today").follow("Solve")
	fits()
	p.fill("Your solution", "It is $(1, 1)$.").press("Compare with the solution").press("Right").sees("Another one")
	fits()

	// At the end of the day the person sees what they did and what they know now.
	p.follow("Today").sees("1 of 3 days", "New in your head")
	p.follow("Notes").sees("Two numbers and a constant give a line.", "The determinant says when two lines meet.")
	fits()
	p.follow("Progress").sees("2 of 2 sections", "1 exercise")
	fits()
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

	// Both see what is new on the page of the group, and the channels are tabs.
	lan.open("/posts/new?kind=understood&about=section:math/L1/01-lines/01-equations").fill("What did you understand", "A line is an equation.").press("Post")
	lan.open(group).follow("Talk").sees("Topology").fill("Write a message", "Who reads on Saturday?").press("Send")
	kim.open(group).sees("Last messages", "Who reads on Saturday?", "What people understood", "A line is an equation.").check()
	kim.follow("Talk").sees("Who reads on Saturday?").check().follow("Home").sees("Last messages")
}

// A group chooses a chapter, and one person shows their place in it.
func TestGoal(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	kim, lan := s.enter(t, "kim", "Kim", account.Owner), s.enter(t, "lan", "Lan", account.Member)
	kim.open("/groups/new").fill("Name", "Topology").press("Make the group")
	group := kim.address()
	kim.open(group + "/invites").press("Make an invite")
	lan.open("/join/" + path.Base(kim.link("/join/"))).press("Join")

	kim.open(group).follow("Choose a chapter").sees("What do you read together?").check()
	kim.open(group + "/goal?book=volume:math/L1").sees("Lines in the plane").check()
	kim.do(chromedp.Click(kim.find("field", "1 Lines")))
	kim.press("Save").sees("Chapter 1", "Only you see your place.").check()
	lan.open("/math/L1/01-lines/01-equations").touch("Mark as read").sees("Section 1.1 is read")
	lan.open(group).press("Show my place").sees("This week", "Hide my place").check()
	kim.open(group).sees("This week", "of 2 sections").check()
}

// The chapter of a group has a room. A message about a section that the reader did not reach is covered.
func TestRoom(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	kim, lan := s.enter(t, "kim", "Kim", account.Owner), s.enter(t, "lan", "Lan", account.Member)
	kim.open("/groups/new").fill("Name", "Topology").press("Make the group")
	group := kim.address()
	kim.open(group + "/invites").press("Make an invite")
	lan.open("/join/" + path.Base(kim.link("/join/"))).press("Join")
	kim.open(group + "/goal?book=volume:math/L1")
	kim.do(chromedp.Click(kim.find("field", "1 Lines")))
	kim.press("Save").follow("Talk about this chapter").sees("Nobody wrote about this chapter yet.").check()
	kim.fill("Write a message", "Who is free on Friday?").press("Send").sees("Chapter 1: Lines", "Who is free on Friday?")
	room, _, _ := strings.Cut(kim.address(), "#")

	// Both have the room open. The choice of the section stays for the next message.
	lan.open(room).sees("Who is free on Friday?").check()
	kim.do(chromedp.SetValue(kim.find("field", "What the message is about"), "section:math/L1/01-lines/02-two-lines"))
	kim.fill("Write a message", "They meet in one point.").touch("Send").sees("They meet in one point.")
	lan.sees("About 1.2 Two lines").check()
	if text := lan.text(); strings.Contains(text, "They meet in one point.") {
		t.Error("the message is not covered")
	}
	lan.do(chromedp.Click(chromedp.CSS(".veil > summary")))
	lan.sees("They meet in one point.").check()
	lan.follow("Talk").sees("Read now").check()
}

// A group of two does its week: an invite, a chapter, a place that both see, a covered message, and then half an hour together with one clock.
func TestWeek(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	kim, lan := s.enter(t, "kim", "Kim", account.Owner), s.enter(t, "lan", "Lan", account.Member)
	kim.open("/groups/new").fill("Name", "Topology").press("Make the group")
	group := kim.address()
	kim.open(group + "/invites").press("Make an invite")
	lan.open("/join/" + path.Base(kim.link("/join/"))).press("Join")
	kim.open(group + "/goal?book=volume:math/L1")
	kim.do(chromedp.Click(kim.find("field", "1 Lines")))
	kim.press("Save").press("Show my place")
	lan.open(group).press("Show my place").sees("This week", "Kim")

	// Kim opens the room, and the page of Kim changes when Lan comes, without loading again.
	kim.open(group).follow("Open a study room").sees("25 minutes of work", "Start").check().press("Start").sees("Work until", "Kim", "The talk opens in the break.").check()
	lan.open(group).sees("1 person learns now.").check().press("Join").sees("Kim", "Lan").check()
	kim.sees("Lan")

	// To read is one press, and the clock is there too. The others see what Lan does.
	lan.press("Notes")
	kim.sees("writes notes")
	lan.open(group+"/study").press("Read").sees("The equation", "Study room").check().touch("Mark as read").sees("Section 1.1 is read")
	if left := run[string](lan, `document.querySelector(".ups [data-left]").textContent`); left == "" || left == "0" {
		t.Errorf("the clock at the top shows %q", left)
	}
	lan.open(group + "/study").press("Read").sees("Two lines").touch("Mark as read").sees("Chapter 1 is finished")

	// Lan writes about the last section. Kim is not there yet, reads it, and the message is open.
	lan.open(group).follow("Talk about this chapter")
	lan.do(chromedp.SetValue(lan.find("field", "What the message is about"), "section:math/L1/01-lines/02-two-lines"))
	lan.fill("Write a message", "They meet in one point.").touch("Send").sees("They meet in one point.")
	room, _, _ := strings.Cut(lan.address(), "#")
	kim.open(room).sees("About 1.2 Two lines")
	if strings.Contains(kim.text(), "They meet in one point.") {
		t.Error("the message is not covered")
	}
	kim.open("/math/L1/01-lines/02-two-lines").touch("Mark as read").sees("Section 1.2 is read")
	kim.open(room).sees("They meet in one point.").check()

	// Lan leaves and sees what they did together. The page of Kim has one name less.
	lan.open(group+"/study").press("Leave").sees("You learned together", "2 people").check()
	kim.open(group + "/study").press("Leave").sees("2 people")
	kim.open(group).sees("Open a study room", "3 of 4 sections for 2 people").check()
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
	day := func() {
		t.Helper()
		if name := run[string](kim, `[...document.querySelectorAll(".messages .day")].map(x => x.textContent).join()`); name != "Today" {
			t.Errorf("the messages stand under the days %q", name)
		}
	}
	day()

	// In a channel the name of a topic has a button, and the field for it opens above the text.
	kim.open("/groups/new").fill("Name", "Topology").press("Make the group").follow("Talk").check()
	talk := kim.address()
	kim.touch("Topic").fill("Name of the topic", "Week 1").check()
	kim.fill("Write a message", "Who did number 3?").press("Send").sees("Week 1", "Who did number 3?").check()
	day()
	kim.open(talk).touch("Topic").fill("Name of the topic", "Week 2").touch("Without a topic")
	// The browser tells the script a moment later that the field is closed.
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		name := run[string](kim, `document.querySelector("form.chat").elements.name.value`)
		if name == "" {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("the closed field keeps the name %q", name)
		}
	}
}

// A person writes a post with the keyboard only.
func TestPost(t *testing.T) {
	t.Parallel()
	p := newSite(t).enter(t, "kim", "Kim", account.Owner)
	p.open("/feed").check()
	p.tab("field", "What did you understand today?").do(chromedp.KeyEvent("What is $x^2$ for a #line?"))
	p.tab("button", "Post")
	if _, err := chromedp.RunResponse(p.ctx, chromedp.KeyEvent(kb.Enter)); err != nil {
		t.Fatal(err)
	}
	p.sees("Your post is here.").check()
	p.open("/@kim").sees("What is").check()
	p.open("/tags/line").sees("What is").check()
}

// Three people talk. The field for an answer stays in the window, and an answer can go to one of them.
func TestTalk(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	kim, lan := s.enter(t, "kim", "Kim", account.Owner), s.enter(t, "lan", "Lan", account.Member)
	kim.open("/feed").fill("What did you understand today?", strings.Repeat("A line has many points.\n\n", 30)).press("Post").sees("Your post is here.")
	kim.follow("Show all of it").check()
	at := kim.address()
	inside := func(p *page) {
		t.Helper()
		if !run[bool](p, `(b => b.top >= 0 && b.bottom <= innerHeight)(document.querySelector(".dock").getBoundingClientRect())`) {
			t.Error("the field for an answer is not in the window")
		}
	}
	lan.open(at).sees("many points")
	inside(lan)
	lan.fill("Write a reply...", "How many?").press("Reply").sees("1 reply", "How many?").check()
	kim.open(at).follow("Reply, 0 replies").sees("Answer to @lan").check()
	if got := run[string](kim, `document.activeElement.id`); got != "text" {
		t.Errorf("the cursor is in %q", got)
	}
	inside(kim)
	kim.fill("Write a reply...", "More than you can count.").press("Reply").sees("2 replies", "@lan More than you can count.").check()
	s.visitor(t).open(at).sees("Sign in to reply").check()
}

// A person tells what they understood and what they finished, and a friend says well done.
func TestTell(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	kim, lan := s.enter(t, "kim", "Kim", account.Owner), s.enter(t, "lan", "Lan", account.Member)
	kim.open("/math/L1/01-lines/01-equations").touch("Mark as read").sees("What did you understand?")
	kim.open("/feed").sees("You read today:").check().follow("1.1").check().fill("What did you understand", "A line is an equation.").press("Post").sees("A line is an equation.")
	kim.open("/math/L1/01-lines/02-two-lines").touch("Mark as read").sees("Chapter 1 is finished")
	kim.do(chromedp.Click(kim.find("link", "Share it")))
	kim.sees("Nobody else sees this card").follow("New post").sees("Chapter 1, Lines").check().press("Post")
	lan.open("/feed/all").sees("A line is an equation.", "finished a chapter").check().touch("Well done")
	kim.open("/feed").check()

	// The page of a person has the books only after the person said so.
	lan.open("/math/L1/01-lines/01-equations").touch("Mark as read")
	lan.open("/@kim").sees("1 sentence").check()
	kim.open("/@kim?show=shelf").sees("Only you see", "2 of 2 sections").check().touch("Change").press("Everybody").sees("Everybody sees the books")
	lan.open("/@kim").sees("2 sections read", "You both learn").check().follow("Shelf").sees("Learns now").check()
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

// The sheet opens above the page, and the links follow the text while the person writes.
func TestShare(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	kim := s.enter(t, "kim", "Kim", account.Owner)
	const page = "/math/L1/01-lines/02-two-lines"
	kim.open(page)
	kim.do(chromedp.Click(kim.find("link", "Share this page")))
	kim.sees("Other networks", "Mastodon", "New post").check()
	if at := kim.address(); !strings.HasSuffix(at, page) {
		t.Errorf("the sheet left the page for %s", at)
	}
	kim.fill("Your text", "Read & see")
	if got := kim.link("bsky.app"); !strings.Contains(got, "text=Read%20%26%20see%0A") {
		t.Errorf("the link is %s", got)
	}
	kim.do(chromedp.Click(kim.find("link", "Story")))
	kim.do(chromedp.WaitVisible(chromedp.CSS(`.share-sheet .shot[src*="/tall/"]`)))
	if got := kim.link("bsky.app"); !strings.Contains(got, "text=Read%20%26%20see%0A") {
		t.Errorf("another picture changed the text: %s", got)
	}
	kim.touch("QR code").check()
	kim.touch("Close")
	if run[bool](kim, `!!document.querySelector("dialog[open]") || !document.activeElement.matches('a[href^="/share?"]')`) {
		t.Error("the sheet is not closed, or the focus is not on the link that opened it")
	}
	kim.do(chromedp.Click(kim.find("link", "Share this page")))
	kim.follow("New post").sees("Two lines").check()

	visitor := s.visitor(t)
	visitor.open("/share?of=section:math/L1/01-lines/02-two-lines").sees("Share", "QR code").check()
}

// A person invites somebody with one press, and the sheet opens above the page of the group.
func TestInvite(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	kim := s.enter(t, "kim", "Kim", account.Owner)
	kim.open("/groups/friend").sees("Read with a friend").check()
	kim.open("/groups/friend?chapter=section:math/L1/01-lines").sees("1 Lines").check().press("Make the link").sees("1 more person can join with this link").check()
	kim.follow("Open the group").check()
	group := kim.address()
	kim.touch("Invite people").sees("10 more people can join with this link", "Copy link").check()
	if at := kim.address(); at != group {
		t.Errorf("the sheet left the page for %s", at)
	}
	kim.do(chromedp.Click(kim.find("link", "Square")))
	kim.do(chromedp.WaitVisible(chromedp.CSS(`.share-sheet .shot[src$="/square.png"]`)))
	invite, err := url.Parse(kim.link("t.me/"))
	if err != nil {
		t.Fatal(err)
	}
	visitor := s.visitor(t)
	visitor.open(invite.Query().Get("url")).sees("Kim invites you to this group", "The group reads now", "1 Lines").check()
	kim.touch("Close").check()
	kim.open(group + "/invites").sees("For 10 more people.").check()
}

// A person makes a card above the page, without their name, and somebody without an account opens the link.
func TestCard(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	kim := s.enter(t, "kim", "Kim", account.Owner)
	kim.open("/math/L1/01-lines/01-equations").touch("Mark as read").fill("What did you understand?", "A line is an equation.").touch("Save").sees("A line is an equation.")
	kim.do(chromedp.Click(kim.find("link", "Share")))
	kim.sees("Nobody else sees this card").check()
	kim.do(chromedp.Click(kim.find("field", "My name")))
	kim.do(chromedp.WaitVisible(chromedp.CSS(`.share-sheet .shot:not([src*="name=1"])`)))
	if got := run[string](kim, `document.activeElement.name`); got != "name" {
		t.Errorf("after a choice the cursor is in %q", got)
	}
	kim.touch("Make the link").sees("Everybody with the link sees this card", "Other networks").check()
	link := run[string](kim, `new URL(document.querySelector(".share-sheet [data-url]").dataset.url).pathname`)

	visitor := s.visitor(t)
	visitor.open(link).sees("Somebody shared this", "A line is an equation.", "Read this section").check()
	visitor.open(link + "/share").sees("Other networks").check()
	kim.open("/share/links").sees("A line is an equation.").check().press("Turn off").sees("The link is off.", "You have no links.")
}
