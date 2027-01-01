package chatweb

import (
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/chat"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
)

// acts says what the viewer can do with a message.
type acts struct{ Edit, Move, Delete, Report bool }

// Any reports whether the message has a menu.
func (a acts) Any() bool { return a.Edit || a.Move || a.Delete || a.Report }

func (a *Web) may(v access.Viewer, p chat.Place, m chat.Message) acts {
	if !v.SignedIn() || !m.There() {
		return acts{}
	}
	own := m.Author.ID == v.User
	return acts{Edit: own && p.Rights.Write, Move: !p.Direct() && (p.Rights.Move || own && p.Rights.Write), Delete: p.Rights.Delete || own, Report: a.opt.Report && !own && m.Author.ID != 0}
}

// turns says what the viewer can do with a topic.
type turns struct{ Name, Done, Cover bool }

// Any reports whether the topic has a menu.
func (t turns) Any() bool { return t.Name || t.Done || t.Cover }

func turn(p chat.Place, t chat.Topic) turns {
	if p.Direct() {
		return turns{} // its only topic has no name and is never done
	}
	return turns{Name: p.Rights.Move, Done: t.Day == "" && (p.Rights.Resolve || t.Mine && p.Rights.Write)}
}

// place is the address of a message in its topic. The page there says what was done.
func place(m chat.Message, done string) string {
	address := chat.TopicURL(m.Topic) + "?at=" + m.ID.String()
	if done != "" {
		address += "&done=" + done
	}
	return address + "#m" + m.ID.String()
}

// tend is the data of the pages that change one message.
type tend struct {
	head
	Topic    topic
	Message  item
	Version  int  // the one that the form changes
	Changed  bool // the message has a newer text than the form
	Versions []chat.Version
	Move     *move
}

// move is the form for a move, or for the name of a topic.
type move struct {
	To     string // the address
	What   chat.Span
	Name   string
	Topic  id.ID
	Topics []topic
}

// one returns the message in the address, with the place where it is.
func (a *Web) one(r *http.Request) (d tend, err error) {
	x, err := number(r)
	if err != nil {
		return d, err
	}
	m, err := a.s.Get(r.Context(), viewer(r), x)
	if err != nil {
		return d, err
	}
	if !m.There() {
		return d, errs.New(errs.NotFound, "this message does not exist, or you cannot see it")
	}
	if d.head, err = a.head(r, m.Channel); err != nil {
		return d, err
	}
	t, err := a.s.Topic(r.Context(), viewer(r), m.Topic)
	if err != nil {
		return d, err
	}
	d.Topic = called(d.Place, t)
	if err := a.shelf(r).topic(&d.Topic); err != nil {
		return d, err
	}
	list, err := a.items(r, d.Place, []chat.Message{m}, 0, false)
	if err != nil {
		return d, err
	}
	d.Message, d.Version = list[0], m.Version
	return d, nil
}

func (a *Web) history(w http.ResponseWriter, r *http.Request) error {
	d, err := a.one(r)
	if err != nil {
		return err
	}
	if d.Versions, err = a.s.Versions(r.Context(), viewer(r), d.Message.ID); err != nil {
		return err
	}
	if err := a.s.FinishVersions(r.Context(), a.view(r), d.Versions); err != nil {
		return err
	}
	slices.Reverse(d.Versions)
	return a.web.Show(w, r, "history", d)
}

// mine returns a message that the viewer can change, with a form that has its text.
func (a *Web) mine(r *http.Request) (tend, error) {
	d, err := a.one(r)
	if err != nil {
		return d, err
	}
	if d.Message.Author.ID != viewer(r).User {
		return d, errs.New(errs.Denied, "only the author can change this message")
	}
	if !d.Message.May.Edit && d.Place.Direct() {
		return d, errs.New(errs.Denied, "you cannot write in this conversation")
	}
	if !d.Message.May.Edit {
		return d, errs.New(errs.Denied, "you cannot write in this channel")
	}
	d.Form = blank("/messages/" + d.Message.ID.String() + "/edit")
	d.Form.Editor.Text = d.Message.Text
	return d, nil
}

func (a *Web) editPage(w http.ResponseWriter, r *http.Request) error {
	d, err := a.mine(r)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "edit", d)
}

func (a *Web) edit(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	d, err := a.mine(r)
	if err != nil {
		return err
	}
	text := strings.ReplaceAll(f.Get("text"), "\r\n", "\n")
	d.Version, _ = strconv.Atoi(f.Get("version")) // zero is an old version, and the service says so
	if f.Get("do") != "preview" {
		m, broken := a.s.Edit(r.Context(), viewer(r), d.Message.ID, chat.Edit{Text: text, Version: d.Version})
		if broken == nil {
			return to(w, r, place(m, "edit"))
		}
		if errs.KindOf(broken) == errs.Conflict {
			// The page shows the new text above the form, so the next try is about that one.
			d.Changed, d.Version = true, d.Message.Version
		}
		err = broken
	}
	f.Set("text", text)
	return a.show(w, r, "edit", d, d.Form, f, err)
}

// gone returns a message that the viewer can delete.
func (a *Web) gone(r *http.Request) (tend, error) {
	d, err := a.one(r)
	if err == nil && !d.Message.May.Delete {
		err = errs.New(errs.Denied, "you cannot delete this message")
	}
	return d, err
}

func (a *Web) deletePage(w http.ResponseWriter, r *http.Request) error {
	d, err := a.gone(r)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "delete", d)
}

func (a *Web) delete(w http.ResponseWriter, r *http.Request) error {
	d, err := a.gone(r)
	if err != nil {
		return err
	}
	if err := a.s.Delete(r.Context(), viewer(r), d.Message.ID); err != nil {
		return err
	}
	// A topic goes away with its last message.
	_, err = a.s.Topic(r.Context(), viewer(r), d.Topic.ID)
	if errs.KindOf(err) == errs.NotFound {
		return to(w, r, d.URL()+"?done=delete")
	}
	if err != nil {
		return err
	}
	return to(w, r, d.Topic.URL()+"?done=delete#new")
}

// moves returns a message that the viewer can move, with the topics to choose from.
func (a *Web) moves(r *http.Request) (tend, error) {
	d, err := a.one(r)
	if err != nil {
		return d, err
	}
	if !d.Message.May.Move {
		return d, errs.New(errs.Denied, "you cannot move this message")
	}
	page, err := a.s.Topics(r.Context(), viewer(r), d.Place.ID, 0)
	if err != nil {
		return d, err
	}
	d.Move = &move{To: "/messages/" + d.Message.ID.String() + "/move", What: chat.One}
	books := a.shelf(r)
	for _, t := range page.Topics {
		x := topic{Topic: t}
		if err := books.topic(&x); err != nil {
			return d, err
		}
		if t.ID != d.Topic.ID {
			d.Move.Topics = append(d.Move.Topics, x)
		}
	}
	return d, nil
}

func (a *Web) movePage(w http.ResponseWriter, r *http.Request) error {
	d, err := a.moves(r)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "move", d)
}

func (a *Web) move(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	d, err := a.moves(r)
	if err != nil {
		return err
	}
	d.Move.Name, d.Move.What = f.Get("name"), chat.Span(f.Get("what"))
	if s := f.Get("topic"); s != "" {
		if d.Move.Topic, err = id.Parse(s); err != nil {
			return a.web.Fail(w, r, "move", d, errs.Field("topic", "this topic does not exist, or you cannot see it"))
		}
	}
	if d.Move.Topic != 0 && strings.TrimSpace(d.Move.Name) != "" {
		return a.web.Fail(w, r, "move", d, errs.Field("name", "choose a topic or write a name, but not both"))
	}
	m, err := a.s.Move(r.Context(), viewer(r), d.Message.ID, chat.Move{Topic: d.Move.Topic, Name: d.Move.Name, What: d.Move.What})
	if err != nil {
		return a.web.Fail(w, r, "move", d, err)
	}
	return to(w, r, place(m, "move"))
}

// named returns the topic in the address for the form with its name.
func (a *Web) named(r *http.Request) (d topicData, err error) {
	x, err := number(r)
	if err != nil {
		return d, err
	}
	if d.Topic.Topic, err = a.s.Topic(r.Context(), viewer(r), x); err != nil {
		return d, err
	}
	if d.head, err = a.head(r, d.Topic.Channel); err != nil {
		return d, err
	}
	if d.May = turn(d.Place, d.Topic.Topic); !d.May.Name {
		return d, errs.New(errs.Denied, "you cannot give this topic another name")
	}
	d.Move = &move{To: d.Topic.URL() + "/name", Name: d.Topic.Name}
	return d, nil
}

func (a *Web) namePage(w http.ResponseWriter, r *http.Request) error {
	d, err := a.named(r)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "name", d)
}

func (a *Web) name(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	d, err := a.named(r)
	if err != nil {
		return err
	}
	if d.Move.Name = f.Get("name"); d.Topic.Last == nil {
		return errs.New(errs.NotFound, "this topic does not exist, or you cannot see it")
	}
	m, err := a.s.Move(r.Context(), viewer(r), d.Topic.Last.ID, chat.Move{Name: d.Move.Name, What: chat.Whole})
	if err != nil {
		return a.web.Fail(w, r, "name", d, err)
	}
	return to(w, r, chat.TopicURL(m.Topic)+"?done=name#new")
}

func (a *Web) settle(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	t, err := a.s.Settle(r.Context(), viewer(r), x, f.Get("done") == "yes")
	if err != nil {
		return err
	}
	done := "open"
	if !t.Resolved.IsZero() {
		done = "done"
	}
	return to(w, r, chat.TopicURL(t.ID)+"?done="+done+"#new")
}
