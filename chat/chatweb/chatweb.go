// Package chatweb has the pages of the chat: a channel with its topics, all messages of a channel, and a topic with its messages.
//
// Each page works without a script. With one, new messages come to an open page, and a message goes out without a new load.
package chatweb

import (
	"context"
	"crypto/rand"
	"embed"
	"html/template"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/chat"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/ui"
)

//go:embed pages words assets
var files embed.FS

// Options connects the pages with other features.
type Options struct {
	// Above returns the name and the address of the thing that a channel belongs to, as a group. For a conversation it is the page with all of them, and the name can be empty. It is necessary.
	Above func(ctx context.Context, v access.Viewer, p chat.Place) (ref.Card, error)

	// About returns the address of the page about a channel or a conversation, which tells a member what they can do there. Without it there is no link.
	About func(p chat.Place) string

	// URL is the address of the site, as "https://learn.example.org". It is in the address of a new webhook. When it is empty, that one has the address that the browser used.
	URL string

	// Opened says which exercises the viewer finished. A solution of another exercise is closed, and a click opens it.
	Opened func(ctx context.Context, exercises []ref.Ref) (map[ref.Ref]bool, error)

	// Chapter returns the chapter of a section, and false when no book has it now. A topic about the first section of a chapter is the room of the chapter. Without it there are no rooms.
	Chapter func(r *http.Request, section ref.Ref) (Chapter, bool, error)

	// Room returns the first section of the chapter that the group of a channel reads now. The room of this chapter stands first in the channel. It returns nothing for a channel without one.
	Room func(r *http.Request, p chat.Place) (ref.Ref, error)

	// Report says that the site has the page /report, as moderateweb does.
	Report bool
}

// Web is the feature with the pages.
type Web struct {
	s   *chat.Service
	u   *ui.UI
	web *ui.Web
	opt Options
}

// New reads the files of the pages.
func New(s *chat.Service, u *ui.UI, opt Options) (*Web, error) {
	if opt.Above == nil {
		return nil, errs.New(errs.Internal, "chatweb: the options need Above")
	}
	web, err := u.Web("chat", files)
	if err != nil {
		return nil, err
	}
	return &Web{s, u, web, opt}, nil
}

// Name returns "chat.web".
func (a *Web) Name() string { return "chat.web" }

// Routes adds the pages.
func (a *Web) Routes(m *httpx.Mux) {
	m.Page("GET /chat/{id}", a.channel)
	m.Page("POST /chat/{id}", a.start)
	m.Page("GET /chat/{id}/topics", a.topics)
	m.Page("GET /chat/{id}/all", a.all)
	m.Page("POST /chat/{id}/read", a.readAll)
	m.Page("GET /chat/{id}/room", a.enter)
	m.Page("GET /topics/{id}", a.topic)
	m.Page("POST /topics/{id}", a.send)
	m.Page("GET /topics/{id}/since", a.since)
	m.Page("GET /messages/{id}", a.message)
	m.Page("GET /messages/{id}/history", a.history)
	member := httpx.Member()
	m.Page("POST /chat/{id}/here", a.here, member)
	m.Page("POST /chat/{id}/cover", a.cover, member)
	m.Page("GET /chat/settings", a.settings, member)
	m.Page("POST /chat/settings", a.set, member)
	m.Page("GET /chat/{id}/hooks", a.hooks, member)
	m.Page("POST /chat/{id}/hooks", a.newHook, member)
	m.Page("GET /chat/{id}/hooks/{hook}/delete", a.unhookPage, member)
	m.Page("POST /chat/{id}/hooks/{hook}/delete", a.unhook, member)
	m.Page("GET /messages/{id}/edit", a.editPage, member)
	m.Page("POST /messages/{id}/edit", a.edit, member)
	m.Page("GET /messages/{id}/delete", a.deletePage, member)
	m.Page("POST /messages/{id}/delete", a.delete, member)
	m.Page("GET /messages/{id}/move", a.movePage, member)
	m.Page("POST /messages/{id}/move", a.move, member)
	m.Page("GET /topics/{id}/name", a.namePage, member)
	m.Page("POST /topics/{id}/name", a.name, member)
	m.Page("POST /topics/{id}/done", a.settle, member)
}

// URL is the address of the page of a channel.
func URL(channel id.ID) string { return "/chat/" + channel.String() }

func viewer(r *http.Request) access.Viewer { return access.From(r.Context()) }

// number reads the id in the address. A broken one is a page that does not exist.
func number(r *http.Request) (id.ID, error) {
	x, err := id.Parse(r.PathValue("id"))
	if err != nil {
		return 0, errs.New(errs.NotFound, "this page does not exist")
	}
	return x, nil
}

// asked reads an id from the query. A broken one is as none.
func asked(r *http.Request, name string) id.ID {
	x, _ := id.Parse(r.URL.Query().Get(name))
	return x
}

func to(w http.ResponseWriter, r *http.Request, address string) error {
	http.Redirect(w, r, address, http.StatusSeeOther)
	return nil
}

// topic is a topic with its day as a time, for the name of a topic without a name.
type topic struct {
	chat.Topic
	In      string   // the name of the channel, in a list with the topics of more than one
	Chapter *Chapter // the topic is the room of this chapter
	Now     bool     // the group reads it now
}

// called returns a topic with its name on a page. The one of a conversation has the names of the people.
func called(p chat.Place, t chat.Topic) topic {
	if p.Direct() {
		t.Name = p.Name
	}
	return topic{Topic: t}
}

// URL returns the address of the topic, or of the page where its first message is written.
func (t topic) URL() string {
	if t.ID == 0 {
		return RoomURL(t.Channel)
	}
	return chat.TopicURL(t.ID)
}

// Date returns the day of the messages without a topic.
func (t topic) Date() (time.Time, error) { return time.Parse(time.DateOnly, t.Day) }

// form is the form for a message.
type form struct {
	To     string // the address
	Start  bool   // the form has a field for the name of a new topic
	Name   string
	Reply  *chat.Message
	Nonce  string
	Editor ui.Editor
	Topic  id.ID   // zero in the form of a channel
	About  ref.Ref // the first section of the chapter, for the first message in a room
	Steps  []Step  // what a message in a room can be about
	Step   ref.Ref // the section that the person chose, or nothing for the whole chapter
}

// in puts the sections of a room into the form.
func (f *form) in(t topic) {
	if t.Chapter == nil {
		return
	}
	f.Steps = t.Chapter.Steps
	if t.ID == 0 {
		f.About = t.About
	}
}

func blank(address string) *form {
	return &form{To: address, Nonce: rand.Text(), Editor: ui.Editor{Name: "text", Profile: "message", Max: chat.MaxText}}
}

// head is what all pages of a channel have.
type head struct {
	Place chat.Place
	Above ref.Card
	About string // the address of the page about the channel, for a member
	Form  *form  // nil when the viewer cannot write
	Near  id.ID  // the viewer, when the page asks who else is there
}

// Joined reports whether the viewer belongs to the channel and does not only look.
func (h head) Joined() bool { return h.Place.Since != 0 }

func (h head) URL() string { return URL(h.Place.ID) }

// PartOf returns the page of the group, or the one with all conversations.
func (h head) PartOf() string { return h.Above.URL }

func (a *Web) head(r *http.Request, channel id.ID) (h head, err error) {
	if h.Place, err = a.s.Place(r.Context(), viewer(r), channel); err != nil {
		return h, err
	}
	if a.opt.About != nil && h.Joined() {
		h.About = a.opt.About(h.Place)
	}
	if a.s.ShowsHere() && h.Joined() {
		h.Near = viewer(r).User
	}
	h.Above, err = a.opt.Above(r.Context(), viewer(r), h.Place)
	if h.Place.Direct() && h.Above.Title == "" {
		h.Above.Title = a.web.Word(r, "messages")
	}
	return h, err
}

type channelData struct {
	head
	All    bool   // the page with the messages of all topics
	Room   *topic // the chapter that the group reads now. It is not in Topics
	Topics []topic
	Before bool // this is not the first page
	Next   id.ID
	Items  []item
	Older  id.ID
	Newer  id.ID
}

// News reports whether a topic on the page has a message that the viewer did not read.
func (d channelData) News() bool {
	if d.Room != nil && d.Room.Unread > 0 {
		return true
	}
	for _, t := range d.Topics {
		if t.Unread > 0 {
			return true
		}
	}
	return false
}

func (a *Web) list(r *http.Request, d *channelData) error {
	before := asked(r, "before")
	p, err := a.s.Topics(r.Context(), viewer(r), d.Place.ID, before)
	if err != nil {
		return err
	}
	books := a.shelf(r)
	if before == 0 {
		if d.Room, err = a.room(r, books, d.Place); err != nil {
			return err
		}
	}
	for _, t := range p.Topics {
		if d.Room != nil && t.ID == d.Room.ID {
			continue
		}
		x := topic{Topic: t}
		if err := books.topic(&x); err != nil {
			return err
		}
		d.Topics = append(d.Topics, x)
	}
	d.Before, d.Next = before != 0, p.Next
	return nil
}

func (a *Web) channelData(r *http.Request) (d channelData, err error) {
	x, err := number(r)
	if err != nil {
		return d, err
	}
	if d.head, err = a.head(r, x); err != nil {
		return d, err
	}
	if d.Place.Rights.Write {
		d.Form = blank(d.URL())
		d.Form.Editor.Text = r.URL.Query().Get("text")
		d.Form.Start = d.Place.Rights.Start && !d.Place.Direct()
	}
	return d, a.list(r, &d)
}

// page returns the name of the page. A conversation shows its messages at once, so its own page is only for one without messages.
func (d channelData) page() string {
	if d.Place.Direct() {
		return "begin"
	}
	return "channel"
}

func (a *Web) channel(w http.ResponseWriter, r *http.Request) error {
	d, err := a.channelData(r)
	if err != nil {
		return err
	}
	if d.Place.Direct() && len(d.Topics) > 0 {
		address := d.Topics[0].URL()
		if text := r.URL.Query().Get("text"); text != "" {
			return to(w, r, address+"?"+url.Values{"text": {text}}.Encode()+"#text")
		}
		return to(w, r, address+"#new")
	}
	return a.web.Show(w, r, d.page(), d)
}

// topics writes the list of a channel without the page around it, for the script.
func (a *Web) topics(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	var d channelData
	if d.Place, err = a.s.Place(r.Context(), viewer(r), x); err != nil {
		return err
	}
	if err := a.list(r, &d); err != nil {
		return err
	}
	return a.part(w, r, "topics", d)
}

func (a *Web) part(w http.ResponseWriter, r *http.Request, name string, data any) error {
	html, err := a.web.Part(r, name, data)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, err = w.Write([]byte(html))
	return err
}

// all shows the messages of all topics in one list.
func (a *Web) all(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	d := channelData{All: true}
	if d.head, err = a.head(r, x); err != nil {
		return err
	}
	if d.Place.Direct() {
		return to(w, r, d.URL())
	}
	talk, err := a.s.All(r.Context(), viewer(r), x, where(r))
	if err != nil {
		return err
	}
	names, err := a.s.Of(r.Context(), viewer(r), x, talk.Messages)
	if err != nil {
		return err
	}
	if d.Items, err = a.items(r, d.Place, talk.Messages, 0, false); err != nil {
		return err
	}
	days(r, d.Items)
	var last id.ID
	books := a.shelf(r)
	for i := range d.Items {
		m := &d.Items[i]
		if t, ok := names[m.Topic]; ok && m.Topic != last {
			m.Under, m.Joined = &topic{Topic: t}, false
			if err := books.topic(m.Under); err != nil {
				return err
			}
		}
		last = m.Topic
	}
	d.Older, d.Newer = talk.Older, talk.Newer
	return a.web.Show(w, r, "channel", d)
}

func where(r *http.Request) chat.Range {
	return chat.Range{Before: asked(r, "before"), After: asked(r, "after"), At: asked(r, "at")}
}

func (a *Web) readAll(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	if err := a.s.ReadAll(r.Context(), viewer(r), x); err != nil {
		return err
	}
	return to(w, r, URL(x))
}

// item is a message in a list.
type item struct {
	chat.Message
	Joined bool      // it stands under the message before it without the name of the author
	Day    time.Time // when it came, for the first message of a day in a list that says the days
	New    bool      // the first one that the viewer did not read
	Under  *topic    // the topic, in the list of all messages, when it is another one than before
	Answer bool      // the viewer can answer it
	May    acts
}

// Back is the address of the message in its topic.
func (m item) Back() string { return place(m.Message, "") }

// Named reports whether a script can put the next message of the same author under this one.
func (m item) Named() bool { return m.There() && m.Author.ID != 0 }

// Messages of one author stand together when there is not more than this time between them. The script has the same number.
const together = 5 * time.Minute

func (a *Web) items(r *http.Request, p chat.Place, list []chat.Message, first id.ID, answer bool) ([]item, error) {
	texts := make([]*chat.Message, len(list))
	for i := range list {
		texts[i] = &list[i]
	}
	if err := a.s.Finish(r.Context(), a.view(r), texts...); err != nil {
		return nil, err
	}
	out, v, books := make([]item, len(list)), viewer(r), a.shelf(r)
	for i, m := range list {
		if err := books.name(m.Card); err != nil {
			return nil, err
		}
		if m.Reply != nil {
			if err := books.name(m.Reply.Card); err != nil {
				return nil, err
			}
		}
		out[i] = item{Message: m, New: m.ID == first}
		out[i].Answer = answer && m.There() && !m.Held
		out[i].May = a.may(v, p, m)
		if i > 0 && out[i].Named() && m.Reply == nil && !out[i].New {
			before := out[i-1]
			out[i].Joined = before.Named() && before.Author.ID == m.Author.ID && before.Section == m.Section && m.At.Sub(before.At) < together
		}
	}
	return out, nil
}

// days puts the day above the first message of each day, on the clock of the viewer. The script does it again on the clock of the browser.
func days(r *http.Request, list []item) {
	zone, last := viewer(r).Location(), ""
	for i := range list {
		m := &list[i]
		at := m.At.In(zone)
		if day := at.Format(time.DateOnly); day != last {
			m.Day, m.Joined, last = at, false, day
		}
	}
}

func (a *Web) view(r *http.Request) doc.View {
	return doc.View{Word: a.u.Word(r), Opened: a.opt.Opened}
}

type topicData struct {
	head
	Topic  topic
	Items  []item
	New    bool // one of the messages is new
	May    turns
	Covers bool  // messages about sections that the viewer did not read are covered
	Move   *move // the form with the name
	Older  id.ID
	Newer  id.ID
}

func (a *Web) topicData(r *http.Request) (d topicData, err error) {
	x, err := number(r)
	if err != nil {
		return d, err
	}
	t, err := a.s.Topic(r.Context(), viewer(r), x)
	if err != nil {
		return d, err
	}
	if d.head, err = a.head(r, t.Channel); err != nil {
		return d, err
	}
	d.Topic = called(d.Place, t)
	if err := a.shelf(r).topic(&d.Topic); err != nil {
		return d, err
	}
	if d.Place.Rights.Write {
		d.Form = blank(d.Topic.URL())
		d.Form.Editor.Text = r.URL.Query().Get("text")
		d.Form.Topic = d.Topic.ID
		d.Form.in(d.Topic)
		if err := a.answer(r, d.Form, asked(r, "reply")); err != nil {
			return d, err
		}
	}
	d.May = turn(d.Place, d.Topic.Topic)
	if d.Topic.Chapter != nil && viewer(r).SignedIn() && a.s.CanCover() {
		if d.Covers, err = a.s.Covers(r.Context(), viewer(r), d.Place.ID); err != nil {
			return d, err
		}
		d.May.Cover = true
	}
	first, err := a.s.FirstUnread(r.Context(), viewer(r), x)
	if err != nil {
		return d, err
	}
	part := where(r)
	talk, err := a.s.Messages(r.Context(), viewer(r), x, part)
	if err != nil {
		return d, err
	}
	if part == (chat.Range{}) && first != 0 && len(talk.Messages) > 0 && first < talk.Messages[0].ID {
		// More than one page is new, so the page starts where the person stopped.
		if talk, err = a.s.Messages(r.Context(), viewer(r), x, chat.Range{At: first}); err != nil {
			return d, err
		}
	}
	d.Older, d.Newer = talk.Older, talk.Newer
	d.Items, err = a.items(r, d.Place, talk.Messages, first, d.Form != nil)
	days(r, d.Items)
	for _, m := range d.Items {
		d.New = d.New || m.New
	}
	return d, err
}

// answer puts the message that the viewer answers into the form. One that is not there any more, or in another topic, changes nothing.
func (a *Web) answer(r *http.Request, f *form, x id.ID) error {
	if x == 0 {
		return nil
	}
	m, err := a.s.Get(r.Context(), viewer(r), x)
	if errs.KindOf(err) == errs.NotFound || err == nil && (m.Topic != f.Topic || !m.There() || m.Held) {
		return nil
	}
	if err != nil {
		return err
	}
	f.Reply = &m
	return a.shelf(r).name(m.Card)
}

func (a *Web) topic(w http.ResponseWriter, r *http.Request) error {
	d, err := a.topicData(r)
	if err != nil {
		return err
	}
	if d.Topic.ID.String() != r.PathValue("id") {
		// All messages went to another topic, and the old address still leads to them.
		address := d.Topic.URL()
		if r.URL.RawQuery != "" {
			address += "?" + r.URL.RawQuery
		}
		return to(w, r, address)
	}
	// The script loads the page again when the topic changed. It says itself when the person saw the messages.
	if n := len(d.Items); n > 0 && d.Joined() && r.Header.Get("X-Part") == "" {
		if err := a.s.Read(r.Context(), viewer(r), d.Topic.ID, d.Items[n-1].ID); err != nil {
			return err
		}
	}
	return a.web.Show(w, r, "topic", d)
}

// late is how far the script looks back. Two messages that come at the same moment can be visible in another order than the one of their ids.
const late = 10 * time.Second

// since writes the messages after the last one that a page has, for the script. Some of them can be there already. With "seen", the person saw them. With "only", it writes one message that changed, or nothing when it is not in the topic any more.
func (a *Web) since(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	after := asked(r, "after")
	if after != 0 {
		after = max(1, id.At(after.Time().Add(-late)))
	} else {
		after = 1
	}
	part := chat.Range{After: after}
	if only := asked(r, "only"); only != 0 {
		part = chat.Range{Only: only}
	}
	part.Seen = r.URL.Query().Has("seen")
	talk, err := a.s.Messages(r.Context(), viewer(r), x, part)
	if err != nil {
		return err
	}
	list, err := a.items(r, talk.Place, talk.Messages, 0, r.URL.Query().Has("answer"))
	if err != nil {
		return err
	}
	if talk.Newer != 0 {
		w.Header().Set("X-More", "1")
	}
	return a.part(w, r, "messages", list)
}

func (a *Web) message(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	m, err := a.s.Get(r.Context(), viewer(r), x)
	if err != nil {
		return err
	}
	return to(w, r, place(m, ""))
}

// write sends the message of a form.
func (a *Web) write(r *http.Request, channel id.ID, d chat.Draft) (chat.Message, error) {
	m, err := a.s.Send(r.Context(), viewer(r), channel, d)
	if errs.KindOf(err) == errs.Conflict {
		// The browser went back to a form that was already sent, or the channel changed at this moment. Both are over with a new word.
		d.Nonce = ""
		m, err = a.s.Send(r.Context(), viewer(r), channel, d)
	}
	return m, err
}

// thing reads a reference from a form. A page has no broken one, so it is as none.
func thing(sent url.Values, field string) ref.Ref {
	r, _ := ref.Parse(sent.Get(field))
	return r
}

// again fills a form with what the person sent.
func (a *Web) again(r *http.Request, f *form, sent url.Values) (err error) {
	f.Name, f.Editor.Text, f.Step = sent.Get("name"), sent.Get("text"), thing(sent, "section")
	if nonce := sent.Get("nonce"); nonce != "" && len(nonce) <= chat.MaxNonce {
		f.Nonce = nonce
	}
	if sent.Get("do") == "preview" {
		f.Editor.Preview, err = a.s.Preview(r.Context(), a.view(r), f.Editor.Text)
	}
	return err
}

func (a *Web) start(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	var m chat.Message
	if f.Get("do") != "preview" {
		if m, err = a.write(r, x, chat.Draft{Name: f.Get("name"), About: thing(f, "about"), Section: thing(f, "section"), Text: f.Get("text"), Nonce: f.Get("nonce")}); err == nil {
			return to(w, r, ui.Local(f.Get("back"), chat.TopicURL(m.Topic)+"#new"))
		}
	}
	if f.Get("about") != "" {
		d, broken := a.empty(r)
		if broken != nil {
			return broken
		}
		if d.Room != nil { // without one, the group has another chapter now, and the text goes into the form of the channel
			return a.show(w, r, "room", d, d.Form, f, err)
		}
	}
	d, broken := a.channelData(r)
	if broken != nil {
		return broken
	}
	return a.show(w, r, d.page(), d, d.Form, f, err)
}

// show writes the page of a form again, with a preview or with what is wrong.
func (a *Web) show(w http.ResponseWriter, r *http.Request, page string, data any, into *form, sent url.Values, err error) error {
	if into != nil {
		if broken := a.again(r, into, sent); err == nil {
			err = broken
		}
	}
	if err != nil {
		return a.web.Fail(w, r, page, data, err)
	}
	return a.web.Show(w, r, page, data)
}

func (a *Web) send(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	reply, _ := id.Parse(f.Get("reply"))
	var m chat.Message
	if f.Get("do") != "preview" {
		t, broken := a.s.Topic(r.Context(), viewer(r), x)
		if broken != nil {
			return broken
		}
		m, err = a.write(r, t.Channel, chat.Draft{Topic: x, Text: f.Get("text"), Reply: reply, Section: thing(f, "section"), Nonce: f.Get("nonce")})
	}
	switch script := r.Header.Get("X-Part") != ""; {
	case script && err != nil:
		return err // the script then sends the form as a browser does, and the person sees why
	case script:
		p, err := a.s.Place(r.Context(), viewer(r), m.Channel)
		if err != nil {
			return err
		}
		list, err := a.items(r, p, []chat.Message{m}, 0, true)
		if err != nil {
			return err
		}
		return a.part(w, r, "messages", list)
	case err == nil && m.ID != 0:
		return to(w, r, ui.Local(f.Get("back"), chat.TopicURL(m.Topic)+"#new"))
	}
	d, broken := a.topicData(r)
	if broken != nil {
		return broken
	}
	if d.Form != nil {
		if broken := a.answer(r, d.Form, reply); broken != nil {
			return broken
		}
	}
	return a.show(w, r, "topic", d, d.Form, f, err)
}

// Latest returns the topics with the newest messages in some channels as HTML, for the page of a group. The map has the names of the channels. It is empty without messages.
func (a *Web) Latest(r *http.Request, n int, channels map[id.ID]string) (template.HTML, error) {
	list, err := a.s.Latest(r.Context(), viewer(r), n, slices.Sorted(maps.Keys(channels))...)
	if err != nil || len(list) == 0 {
		return "", err
	}
	d, books := channelData{}, a.shelf(r)
	for _, t := range list {
		x := topic{Topic: t}
		if err := books.topic(&x); err != nil {
			return "", err
		}
		if len(channels) > 1 {
			x.In = channels[t.Channel]
		}
		d.Topics = append(d.Topics, x)
	}
	return a.web.Part(r, "latest", d)
}
