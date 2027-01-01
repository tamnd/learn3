package full

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/chat"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/direct"
	"github.com/tamnd/learn3/discuss"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/group"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/library"
	"github.com/tamnd/learn3/moderate"
	"github.com/tamnd/learn3/notify"
	"github.com/tamnd/learn3/post"
	"github.com/tamnd/learn3/react"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/tag"
)

// news says whom an event is for. The service of the notifications does not know the other features, and this is the place where they meet.
type news struct {
	questions *discuss.Service // nil when the site does not have it
	tags      *tag.Service     // the same
	content   *library.Service // the same
	groups    *group.Service   // the same
	talk      *chat.Service    // the same
	letters   *direct.Service  // the same
}

// told has the events that somebody can hear of, and gone the ones that take a line away.
var (
	told = []string{
		"post.created", "post.edited", "article.created",
		"thread.created", "thread.edited", "thread.sorted", "thread.revised",
		"comment.created", "comment.edited", "comment.marked", "check.confirmed", "proof.checked",
		"react.added",
		"account.followed", "account.follow_asked", "account.follow_accepted",
		"moderate.acted",
		"group.asked", "group.accepted", "group.role", "group.owner",
		"message.created", "message.edited", "message.deleted",
		"want.offered",
	}
	gone = []string{"post.deleted", "article.deleted", "thread.deleted", "comment.deleted", "note.deleted", "message.deleted", "group.deleted"}
)

// lines collects the news of one event. A person has one line for an event, the first one.
type lines struct {
	list []notify.News
	e    event.Event
}

func (l *lines) add(person id.ID, what notify.What, about ref.Ref, more, once string) {
	if person == 0 || person == l.e.Actor || slices.ContainsFunc(l.list, func(n notify.News) bool { return n.Person == person }) {
		return
	}
	l.list = append(l.list, notify.News{Person: person, What: what, About: about, Object: l.e.Object, Actor: l.e.Actor, More: more, Once: once})
}

// named tells the people whose names are in the text.
func (l *lines) named(people []id.ID) {
	for _, p := range people {
		l.add(p, notify.Named, ref.Ref{}, "", "")
	}
}

func (n news) of(ctx context.Context, e event.Event) ([]notify.News, error) {
	l := &lines{e: e}
	var err error
	switch e.Kind {
	case "post.created", "post.edited":
		var d post.Details
		if d, err = e.Decode[post.Details](); err != nil {
			return nil, err
		}
		if e.Kind == "post.created" {
			l.add(d.ReplyAuthor, notify.Replied, ref.Of(ref.Post, d.ReplyTo), "", "")
			l.add(d.QuoteAuthor, notify.Quoted, ref.Of(ref.Post, d.Quote), "", "")
		}
		l.named(d.Mentions)
	case "thread.created", "thread.edited", "thread.sorted", "thread.revised", "proof.checked":
		err = n.thread(ctx, l)
	case "comment.created", "comment.edited", "comment.marked", "check.confirmed":
		err = n.comment(l)
	case "react.added":
		var d react.Details
		if d, err = e.Decode[react.Details](); err == nil && d.What == react.Helped {
			l.add(e.Author, notify.Helped, ref.Ref{}, "", fmt.Sprintf("helped:%v:%v", e.Object, e.Actor))
		}
	case "account.followed", "account.follow_asked", "account.follow_accepted":
		person, _ := e.Object.ID()
		l.e.Object = ref.Of(ref.User, e.Actor)
		what, once := notify.Followed, "follow"
		switch e.Kind {
		case "account.follow_asked":
			what = notify.Asked
		case "account.follow_accepted":
			what, once = notify.Accepted, "accept"
		}
		l.add(person, what, ref.Ref{}, "", fmt.Sprintf("%s:%v", once, e.Actor))
	case "group.asked", "group.accepted", "group.role", "group.owner":
		err = n.group(ctx, l)
	case "message.created", "message.edited", "message.deleted":
		err = n.message(ctx, l)
	case "want.offered":
		l.add(e.Author, notify.Sent, ref.Ref{}, "", fmt.Sprintf("sent:%v:%v", e.Object, e.Actor))
	case "moderate.acted":
		var d moderate.Details
		if d, err = e.Decode[moderate.Details](); err == nil {
			l.e.Object = ref.Ref{}
			l.add(e.Author, notify.Acted, ref.Ref{}, string(d.Kind), fmt.Sprintf("acted:%v", d.Action))
		}
	}
	if err != nil {
		return nil, err
	}
	return l.list, n.tagged(ctx, l)
}

// group is for the members of a group and the people who want to be in it.
func (n news) group(ctx context.Context, l *lines) error {
	if n.groups == nil {
		return nil
	}
	e := l.e
	once := fmt.Sprintf("%s:%d", e.Kind, e.Seq) // a person can ask and get a role more than one time
	switch e.Kind {
	case "group.asked":
		x, _ := e.Object.ID()
		people, err := n.groups.Able(ctx, x, group.Accept)
		if err != nil {
			return err
		}
		for _, p := range people {
			l.add(p, notify.Applied, ref.Ref{}, "", once)
		}
	case "group.accepted":
		l.add(e.Author, notify.Admitted, ref.Ref{}, "", once)
	case "group.role":
		l.add(e.Author, notify.Ranked, ref.Ref{}, "", once)
	case "group.owner":
		l.e.Actor = 0 // the account of the old owner is perhaps deleted
		l.add(e.Author, notify.Owns, ref.Ref{}, "", once)
	}
	return nil
}

// message is for a message in a chat. The person perhaps has the page open and reads it now.
func (n news) message(ctx context.Context, l *lines) error {
	if n.talk == nil {
		return nil
	}
	e := l.e
	d, err := e.Decode[chat.Details]()
	if err != nil {
		return err
	}
	x, _ := e.Object.ID()
	if n.letters != nil {
		people, err := n.letters.Members(ctx, d.Space)
		if err != nil {
			return err
		}
		if len(people) > 0 {
			return n.letter(ctx, l, d, x, people)
		}
	}
	in := ref.Of(ref.Topic, d.Topic)
	if e.Kind == "message.deleted" {
		if e.Actor != 0 && e.Actor != e.Author { // a moderator of the site gives a reason, and that is another line
			l.e.Object, l.e.Actor = ref.Ref{}, 0
			l.add(e.Author, notify.Removed, in, "", fmt.Sprintf("removed:%v", e.Object))
		}
		return nil
	}
	if e.Kind == "message.created" {
		l.add(d.ReplyAuthor, notify.Replied, in, "", "")
	}
	for _, p := range d.Mentions {
		l.add(p, notify.Named, in, "", "")
	}
	return n.reads(ctx, l, d.Topic, x)
}

// letter is for a message in a conversation. All people there hear of each one, so an answer and a name say nothing more. A person who did not accept the conversation hears one time that it is there.
func (n news) letter(ctx context.Context, l *lines, d chat.Details, x id.ID, people []direct.Member) error {
	if l.e.Kind != "message.created" {
		return nil
	}
	in := ref.Of(ref.Conversation, d.Space)
	for _, p := range people {
		if p.State == direct.In {
			l.add(p.Person, notify.Wrote, in, "", "")
		}
	}
	if err := n.reads(ctx, l, d.Topic, x); err != nil {
		return err
	}
	l.e.Object = ref.Ref{} // the person cannot open the message
	for _, p := range people {
		if p.State == direct.Asked {
			l.add(p.Person, notify.Requested, in, "", fmt.Sprintf("request:%v", d.Space))
		}
	}
	return nil
}

// reads says of each line about a message whether its person read the message already.
func (n news) reads(ctx context.Context, l *lines, topic, x id.ID) (err error) {
	for i := range l.list {
		m := &l.list[i]
		m.Wait = true
		if m.Seen, err = n.talk.HasRead(ctx, m.Person, topic, x); err != nil {
			return err
		}
	}
	return nil
}

// passed takes away the news about messages that a person read.
func passed(bell *notify.Service, tx *db.Tx, person id.ID, marks []chat.Mark) error {
	if bell == nil {
		return nil
	}
	upto := make(map[ref.Ref]id.ID, len(marks))
	for _, m := range marks {
		upto[ref.Of(ref.Topic, m.Topic)] = m.Message
		upto[ref.Of(ref.Conversation, m.Space)] = m.Message // a channel is no conversation, and has no lines with this name
	}
	return bell.Passed(tx, person, upto)
}

// thread is for a question, a report or a proof.
func (n news) thread(ctx context.Context, l *lines) error {
	d, err := l.e.Decode[discuss.Details]()
	if err != nil {
		return err
	}
	switch l.e.Kind {
	case "thread.created", "thread.edited":
		l.named(d.Mentions)
	case "thread.sorted":
		l.add(l.e.Author, notify.Sorted, ref.Ref{}, string(d.State), fmt.Sprintf("sorted:%v:%v", l.e.Object, l.e.Seq))
	case "thread.revised":
		l.add(l.e.Author, notify.Revised, ref.Ref{}, d.Edition, fmt.Sprintf("revised:%v:%s", l.e.Object, d.Edition))
	case "proof.checked":
		x, _ := l.e.Object.ID()
		return n.checked(ctx, l, x, d)
	}
	return nil
}

// checked tells the author of a proof what the readers think together, and a reader that the others have another opinion. The first check alone is no news: the author has a line about the check itself.
func (n news) checked(ctx context.Context, l *lines, x id.ID, d discuss.Details) error {
	if n.questions == nil || d.Stage != discuss.Checked && d.Stage != discuss.Disputed {
		return nil
	}
	t, err := n.questions.Tally(ctx, x)
	if err != nil || t.Version != d.Version || t.Stage != d.Stage || t.Verdict != d.Verdict {
		return err // the checks changed again, and the event about it comes later
	}
	proof := l.e.Object
	if d.Stage == discuss.Disputed {
		l.add(l.e.Author, notify.Decided, ref.Ref{}, "disputed", fmt.Sprintf("verdict:%v:%d:disputed", proof, d.Version))
		return nil
	}
	with, against := t.Sides()
	if !t.Agreed && len(with)+len(against) > 1 {
		l.add(l.e.Author, notify.Decided, ref.Ref{}, string(d.Verdict), fmt.Sprintf("verdict:%v:%d:%s", proof, d.Version, d.Verdict))
	}
	for _, v := range against {
		l.e.Object = ref.Of(ref.Comment, v.Comment)
		l.add(v.Person, notify.Differs, proof, "", fmt.Sprintf("differs:%v:%d", v.Comment, d.Version))
	}
	return nil
}

// comment is for an answer, a reply, a comment under a text, or the check of a proof.
func (n news) comment(l *lines) error {
	e := l.e
	d, err := e.Decode[discuss.Details]()
	if err != nil {
		return err
	}
	in := ref.Of(ref.Thread, d.Thread)
	switch e.Kind {
	case "comment.marked":
		if d.Kind == discuss.Proof {
			l.add(e.Author, notify.Agreed, in, "", fmt.Sprintf("agreed:%v", e.Object))
		} else {
			l.add(e.Author, notify.Solved, in, "", fmt.Sprintf("solved:%v", e.Object))
		}
		return nil
	case "check.confirmed":
		if d.Confirmed {
			l.add(e.Author, notify.Confirmed, in, "", fmt.Sprintf("agreed:%v", e.Object))
		}
		return nil
	}
	if d.Verdict != "" {
		// A new wording of the check is no news, and a new verdict is.
		l.add(d.Asker, notify.Reviewed, in, string(d.Verdict), fmt.Sprintf("check:%v:%d:%s", e.Object, d.Version, d.Verdict))
		l.named(slices.DeleteFunc(d.Mentions, func(p id.ID) bool { return p == d.Asker }))
		return nil
	}
	if e.Kind == "comment.created" {
		switch {
		case d.Answer != 0:
			l.add(d.AnswerAuthor, notify.Replied, ref.Of(ref.Comment, d.Answer), "", "")
		case d.Kind == discuss.Question:
			l.add(d.Asker, notify.Answered, in, "", "")
		case d.Kind == discuss.Under:
			l.add(d.Asker, notify.Commented, d.Under, "", "")
		default:
			l.add(d.Asker, notify.Commented, in, "", "")
		}
	}
	l.named(d.Mentions)
	return nil
}

// tagged tells the followers of a tag or a concept about a new text for everybody. A follower has one line for a tag and a day.
func (n news) tagged(ctx context.Context, l *lines) error {
	e := l.e
	if n.tags == nil || e.Level != access.Public || !slices.Contains([]string{"post.created", "thread.created", "article.created"}, e.Kind) {
		return nil
	}
	if e.Kind == "thread.created" {
		// A report of an error has a tag only by accident, and a proof can wait for its readers in the list of the proofs.
		if d, err := e.Decode[discuss.Details](); err != nil || d.Kind != discuss.Question {
			return err
		}
	}
	day := e.At.UTC().Format(time.DateOnly)
	for _, x := range e.About {
		names := []ref.Ref{x}
		if x.Kind != ref.Tag {
			// An article has the concepts that it only names as links, so its author chose tags for it.
			if x.Kind != ref.Concept || n.content == nil || e.Kind == "article.created" {
				continue
			}
			now, err := concepts(n.content)(ctx, x)
			if err != nil {
				return err
			}
			var ok bool
			if x, ok = now[x]; !ok {
				continue
			}
			if names, err = n.content.Names(ctx, x); err != nil {
				return err
			}
		}
		people, err := n.tags.Followers(ctx, names...)
		if err != nil {
			return err
		}
		for _, p := range people {
			l.add(p, notify.Tagged, x, "", fmt.Sprintf("tag:%v:%s", x, day))
		}
	}
	return nil
}
