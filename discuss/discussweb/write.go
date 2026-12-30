package discussweb

import (
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/tamnd/learn3/discuss"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/ui"
)

// lines makes one character of each new line. A browser sends two.
func lines(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }

// asking is the form for a question.
type asking struct {
	In    *forum       // the channel, for a thread in one
	Kind  discuss.Kind // question or discussion
	Title string
	Text  string
	Tried string
	About ref.Ref
	Card  *ref.Card
	Same  []discuss.Thread // questions about the same thing
	Work  bool             // the form can take the work of the viewer on the exercise

	Preview, PreviewTried string

	Edit    *discuss.Thread // the question that the form changes
	Version int
	Changed bool // somebody, perhaps the same person in another window, changed the question before
}

// Editor describes the field for the question.
func (d asking) Editor() ui.Editor {
	return ui.Editor{Name: "text", Text: d.Text, Profile: "answer", Max: discuss.MaxText, Preview: d.Preview}
}

// EditorTried describes the field for what the person tried.
func (d asking) EditorTried() ui.Editor {
	return ui.Editor{Name: "tried", Text: d.Tried, Profile: "answer", Max: discuss.MaxText, Preview: d.PreviewTried}
}

// work returns what the viewer wrote about the exercise.
func (a *Web) work(r *http.Request, about ref.Ref) (string, error) {
	if a.opt.Work == nil || about.Kind != ref.Exercise {
		return "", nil
	}
	return a.opt.Work(r, about)
}

// about fills the part of the form that depends on the thing.
func (a *Web) about(r *http.Request, d *asking) (work string, err error) {
	if d.About.IsZero() {
		return "", nil
	}
	if d.Card, err = a.s.About(r.Context(), viewer(r), d.About); err != nil {
		return "", err
	}
	if d.In == nil { // the other questions are for everybody, and this one is for the people of the channel
		if d.Same, err = a.named(r, d.About, boxSize); err != nil {
			return "", err
		}
	}
	work, err = a.work(r, d.About)
	d.Work = strings.TrimSpace(work) != ""
	return work, err
}

func (a *Web) askPage(w http.ResponseWriter, r *http.Request) error {
	about, err := thing(r.URL.Query().Get("about"))
	if err != nil {
		return err
	}
	// The script of the reader knows the label of a block, and the words that the person selected.
	if x, ok := doc.Label(r.URL.Query().Get("block"), about.Subject()); ok && (x.Kind == ref.Statement || x.Kind == ref.Exercise) {
		about = x
	}
	d := asking{Kind: discuss.Question, About: about, Title: r.URL.Query().Get("title")}
	if quote := strings.TrimSpace(r.URL.Query().Get("quote")); quote != "" {
		d.Text = "> " + strings.ReplaceAll(lines(quote), "\n", "\n> ") + "\n\n"
	}
	if d.In, err = a.startIn(r, r.URL.Query().Get("channel")); err != nil {
		return err
	}
	if _, err := a.about(r, &d); err != nil {
		return err
	}
	return a.web.Show(w, r, "ask", d)
}

func (a *Web) ask(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	about, err := thing(f.Get("about"))
	if err != nil {
		return err
	}
	d := asking{Kind: discuss.Question, Title: f.Get("title"), Text: lines(f.Get("text")), Tried: lines(f.Get("tried")), About: about}
	if d.In, err = a.startIn(r, f.Get("channel")); err != nil {
		return err
	}
	n := discuss.Draft{Title: d.Title, Text: d.Text, Tried: d.Tried, About: d.About, Lang: a.u.Lang(r)}
	if d.In != nil {
		if f.Get("kind") == string(discuss.Discussion) {
			d.Kind = discuss.Discussion
		}
		n.Channel, n.Kind = d.In.ID, d.Kind
	}
	work, err := a.about(r, &d)
	if err != nil {
		return err
	}
	switch f.Get("do") {
	case "work":
		if !strings.Contains(d.Tried, work) {
			d.Tried = strings.TrimSpace(d.Tried + "\n\n" + work)
		}
		return a.web.Show(w, r, "ask", d)
	case "preview":
		return a.previewAsk(w, r, d)
	}
	t, err := a.s.Ask(r.Context(), viewer(r), n)
	if err != nil {
		return a.web.Fail(w, r, "ask", d, err)
	}
	if t.Kind == discuss.Discussion {
		return to(w, r, t.URL()+"?done=say")
	}
	return to(w, r, t.URL()+"?done=ask")
}

// previewAsk shows the form again with the texts as a reader sees them, for a browser without a script.
func (a *Web) previewAsk(w http.ResponseWriter, r *http.Request, d asking) (err error) {
	if d.Preview, err = a.s.Preview(r.Context(), a.view(r), d.Text); err != nil {
		return a.web.Fail(w, r, "ask", d, err)
	}
	if d.PreviewTried, err = a.s.Preview(r.Context(), a.view(r), d.Tried); err != nil {
		return a.web.Fail(w, r, "ask", d, err)
	}
	return a.web.Show(w, r, "ask", d)
}

var errNotMine = errs.New(errs.Denied, "only the author can change a text")

// myThread returns the question, the report or the proof of the address when the viewer wrote it.
func (a *Web) myThread(r *http.Request) (*discuss.Thread, error) { return a.thread(r, false) }

// thread returns the first text of the address when the viewer wrote it. With staff, a person who looks after the channel gets it too.
func (a *Web) thread(r *http.Request, staff bool) (*discuss.Thread, error) {
	x, err := number(r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	t, err := a.s.Get(r.Context(), viewer(r), x)
	switch {
	case err != nil:
		return nil, err
	case t.Removed:
		return nil, errPage
	case staff && t.May != nil && t.May.Delete:
	case t.Author.ID != viewer(r).User || !viewer(r).SignedIn():
		if t.Kind != discuss.Question {
			return nil, errNotMine
		}
		return nil, errs.New(errs.Denied, "only the person who asked can do this")
	}
	return &t, a.s.Finish(r.Context(), a.view(r), []*discuss.Thread{&t})
}

func (a *Web) changePage(w http.ResponseWriter, r *http.Request) error {
	t, err := a.myThread(r)
	if err != nil {
		return err
	}
	switch t.Kind {
	case discuss.Erratum:
		return a.web.Show(w, r, "fault", telling{Text: t.Text, Card: t.Card, Edit: t, Version: t.Version})
	case discuss.Proof:
		return a.web.Show(w, r, "give", giving{Text: t.Text, Tried: t.Tried, Card: t.Card, Edit: t, Version: t.Version})
	}
	in, err := a.in(r, t.Channel)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "ask", asking{In: in, Kind: t.Kind, Title: t.Title, Text: t.Text, Tried: t.Tried, Card: t.Card, Edit: t, Version: t.Version})
}

func (a *Web) change(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	t, err := a.myThread(r)
	if err != nil {
		return err
	}
	switch t.Kind {
	case discuss.Erratum:
		return a.changeFault(w, r, f, t)
	case discuss.Proof:
		return a.changeProof(w, r, f, t)
	}
	d := asking{Kind: t.Kind, Title: f.Get("title"), Text: lines(f.Get("text")), Tried: lines(f.Get("tried")), Card: t.Card, Edit: t}
	if d.In, err = a.in(r, t.Channel); err != nil {
		return err
	}
	d.Version, _ = strconv.Atoi(f.Get("version")) // zero is an old version, and the service says so
	if f.Get("do") == "preview" {
		return a.previewAsk(w, r, d)
	}
	if _, err := a.s.Change(r.Context(), viewer(r), t.ID, discuss.Change{Title: &d.Title, Text: &d.Text, Tried: &d.Tried, Version: d.Version}); err != nil {
		if errs.KindOf(err) == errs.Conflict {
			// The page shows the new text above the form, so the next try is about that one.
			d.Changed, d.Version = true, t.Version
		}
		return a.web.Fail(w, r, "ask", d, err)
	}
	return to(w, r, t.URL()+"?done=edit")
}

// sure is the page before a text goes away.
type sure struct {
	In       *forum
	Question bool
	To, Back string
	Lang     string
	Heading  string
	HTML     string
}

func (a *Web) sureThread(w http.ResponseWriter, r *http.Request) error {
	t, err := a.thread(r, true)
	if err != nil {
		return err
	}
	in, err := a.in(r, t.Channel)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "delete", sure{in, t.Kind == discuss.Question, t.URL() + "/delete", t.URL(), t.Lang, t.Heading, t.HTML})
}

func (a *Web) deleteThread(w http.ResponseWriter, r *http.Request) error {
	t, err := a.thread(r, true)
	if err != nil {
		return err
	}
	if err := a.s.Delete(r.Context(), viewer(r), t.ID); err != nil {
		return err
	}
	switch {
	case t.Kind == discuss.Erratum:
		return to(w, r, "/questions/errors?done=gone")
	case t.Kind == discuss.Proof:
		return to(w, r, "/questions/proofs?done=gone")
	case t.Kind == discuss.Discussion:
		return to(w, r, ForumURL(t.Channel)+"?done=gone")
	case t.Channel != 0:
		return to(w, r, ForumURL(t.Channel)+"?done=delete")
	}
	return to(w, r, "/questions?done=delete")
}

func (a *Web) mark(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	t, err := a.myThread(r)
	if err != nil {
		return err
	}
	x, err := number(f.Get("answer"))
	if err != nil {
		return err
	}
	if err := a.s.Mark(r.Context(), viewer(r), t.ID, x); err != nil {
		return err
	}
	if x == 0 {
		return to(w, r, t.URL()+"?done=unmark")
	}
	done := "mark"
	if t.Kind == discuss.Proof {
		done = "agree"
	}
	return to(w, r, t.URL()+"?done="+done+"#c"+x.String())
}

// draft is the form for an answer or a reply.
type draft struct {
	In      *forum
	Thread  discuss.Thread
	Text    string
	Gives   discuss.Gives
	Reply   *discuss.Comment // the text that the reply answers
	Preview string

	Edit    *discuss.Comment // the text that the form changes
	Version int
	Changed bool

	Key url.Values // the secret of a shared note
}

// Room says that the text is a comment, and not an answer.
func (d draft) Room() bool { return d.Thread.Kind != discuss.Question }

// Action returns the address that takes the form.
func (d draft) Action() string {
	switch {
	case d.Edit != nil:
		return add("/comments/"+d.Edit.ID.String()+"/edit", d.Key)
	case d.Thread.Kind.Room():
		return d.Back()
	}
	return d.Thread.URL() + "/comments"
}

// Back returns the address of the question or the room.
func (d draft) Back() string { return add(d.Thread.URL(), d.Key) }

// Short says that the text is a reply.
func (d draft) Short() bool { return d.Reply != nil || d.Edit != nil && d.Edit.ReplyTo != 0 }

// Asks says that the form asks what the answer gives.
func (d draft) Asks() bool { return !d.Room() && d.Thread.About.Kind == ref.Exercise && !d.Short() }

// Editor describes the field.
func (d draft) Editor() ui.Editor {
	e := ui.Editor{Name: "text", Text: d.Text, Profile: "answer", Max: discuss.MaxText, Preview: d.Preview}
	if d.Short() {
		e.Max = discuss.MaxReply
	}
	return e
}

// write is the page that has only the form.
type write struct{ Form *draft }

// one returns an answer or a reply that is ready for a page, and its question.
func (a *Web) one(r *http.Request, s string) (*discuss.Comment, discuss.Thread, error) {
	x, err := number(s)
	if err != nil {
		return nil, discuss.Thread{}, err
	}
	c, err := a.s.Comment(r.Context(), viewer(r), x)
	if err != nil {
		return nil, discuss.Thread{}, err
	}
	if c.Removed {
		return nil, discuss.Thread{}, errPage
	}
	t, err := a.s.Get(r.Context(), viewer(r), c.Thread)
	if err != nil {
		return nil, t, err
	}
	return &c, t, a.s.Finish(r.Context(), a.view(r), []*discuss.Thread{&t}, &c)
}

func (a *Web) replyPage(w http.ResponseWriter, r *http.Request) error {
	c, t, err := a.one(r, r.PathValue("id"))
	if err != nil {
		return err
	}
	d := draft{Thread: t, Reply: c, Key: key(r)}
	if d.In, err = a.in(r, t.Channel); err != nil {
		return err
	}
	if c.ReplyTo != 0 && c.Author.ID != viewer(r).User {
		// The replies to one answer are in one list, so the name says whom this one is for.
		d.Text = "@" + c.Author.Handle + " "
	}
	return a.web.Show(w, r, "write", write{&d})
}

func (a *Web) say(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r.PathValue("id"))
	if err != nil {
		return err
	}
	return a.publish(w, r, func(n discuss.Say) (discuss.Comment, error) {
		return a.s.Say(r.Context(), viewer(r), x, n)
	}, func() (discuss.Thread, error) {
		return a.s.Get(r.Context(), viewer(r), x)
	})
}

// publish takes the form for an answer, a comment or a reply. The function get returns the question or the room for a page that shows the form again.
func (a *Web) publish(w http.ResponseWriter, r *http.Request, say func(discuss.Say) (discuss.Comment, error), get func() (discuss.Thread, error)) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	d := draft{Key: key(r), Text: lines(f.Get("text")), Gives: discuss.Gives(f.Get("gives"))}
	var above id.ID
	if s := f.Get("reply"); s != "" {
		if d.Reply, d.Thread, err = a.one(r, s); err != nil {
			return err
		}
		above = d.Reply.ID
	} else {
		if d.Thread, err = get(); err != nil {
			return err
		}
		if err := a.s.Finish(r.Context(), a.view(r), []*discuss.Thread{&d.Thread}); err != nil {
			return err
		}
	}
	if d.In, err = a.in(r, d.Thread.Channel); err != nil {
		return err
	}
	if f.Get("do") == "preview" {
		return a.preview(w, r, d)
	}
	c, err := say(discuss.Say{Text: d.Text, ReplyTo: above, Gives: d.Gives, Lang: a.u.Lang(r)})
	if err != nil {
		return a.web.Fail(w, r, "write", write{&d}, err)
	}
	return a.back(w, r, c.ID, "say")
}

// back leads to an answer or a reply after a form.
func (a *Web) back(w http.ResponseWriter, r *http.Request, x id.ID, done string) error {
	place, err := a.place(r, x, done)
	if err != nil {
		return err
	}
	return to(w, r, place)
}

func (a *Web) preview(w http.ResponseWriter, r *http.Request, d draft) (err error) {
	if d.Preview, err = a.s.Preview(r.Context(), a.view(r), d.Text); err != nil {
		return a.web.Fail(w, r, "write", write{&d}, err)
	}
	return a.web.Show(w, r, "write", write{&d})
}

// mine returns the answer or the reply of the address when the viewer wrote it.
func (a *Web) mine(r *http.Request) (*discuss.Comment, discuss.Thread, error) {
	c, t, err := a.one(r, r.PathValue("id"))
	if err == nil && (c.Author.ID != viewer(r).User || !viewer(r).SignedIn()) {
		return nil, t, errNotMine
	}
	return c, t, err
}

func (a *Web) editPage(w http.ResponseWriter, r *http.Request) error {
	c, t, err := a.mine(r)
	if err != nil {
		return err
	}
	if c.Check != nil {
		return to(w, r, t.URL()+"/check") // its text changes together with the verdict
	}
	in, err := a.in(r, t.Channel)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "write", write{&draft{In: in, Thread: t, Text: c.Text, Gives: c.Gives, Edit: c, Version: c.Version, Key: key(r)}})
}

func (a *Web) edit(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	c, t, err := a.mine(r)
	if err != nil {
		return err
	}
	d := draft{Thread: t, Text: lines(f.Get("text")), Gives: discuss.Gives(f.Get("gives")), Edit: c, Key: key(r)}
	d.Version, _ = strconv.Atoi(f.Get("version"))
	if d.In, err = a.in(r, t.Channel); err != nil {
		return err
	}
	if f.Get("do") == "preview" {
		return a.preview(w, r, d)
	}
	if _, err := a.s.Edit(r.Context(), viewer(r), c.ID, discuss.Edit{Text: d.Text, Gives: &d.Gives, Version: d.Version}); err != nil {
		if errs.KindOf(err) == errs.Conflict {
			d.Changed, d.Version = true, c.Version
		}
		return a.web.Fail(w, r, "write", write{&d}, err)
	}
	return a.back(w, r, c.ID, "edit")
}

// deletable returns the answer, the comment or the reply of the address when the viewer can delete it.
func (a *Web) deletable(r *http.Request) (*discuss.Comment, discuss.Thread, error) {
	c, t, err := a.one(r, r.PathValue("id"))
	if err == nil && c.Author.ID != viewer(r).User && !owns(viewer(r), t) && (t.May == nil || !t.May.Delete) {
		return nil, t, errNotMine
	}
	return c, t, err
}

func (a *Web) sureComment(w http.ResponseWriter, r *http.Request) error {
	c, t, err := a.deletable(r)
	if err != nil {
		return err
	}
	in, err := a.in(r, t.Channel)
	if err != nil {
		return err
	}
	address := "/comments/" + c.ID.String()
	return a.web.Show(w, r, "delete", sure{in, false, add(address+"/delete", key(r)), add(address, key(r)), c.Lang, "", c.HTML})
}

func (a *Web) deleteComment(w http.ResponseWriter, r *http.Request) error {
	c, t, err := a.deletable(r)
	if err != nil {
		return err
	}
	if err := a.s.DeleteComment(r.Context(), viewer(r), c.ID); err != nil {
		return err
	}
	// The place of a deleted question goes away with its last answer.
	if _, err := a.s.Get(r.Context(), viewer(r), t.ID); err != nil {
		if t.Channel != 0 {
			return to(w, r, ForumURL(t.Channel)+"?done=gone")
		}
		return to(w, r, "/questions?done=gone")
	}
	q := url.Values{"done": {"gone"}}
	if t.Kind.Room() {
		maps.Copy(q, key(r))
	}
	return to(w, r, add(t.URL(), q))
}
