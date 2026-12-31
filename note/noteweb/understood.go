package noteweb

import (
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/note"
	"github.com/tamnd/learn3/ref"
)

// understood is the end of a section, where the person says in one sentence what they understood.
type understood struct {
	Section ref.Ref
	Back    string
	Post    string // the page that writes a post, or empty
	Most    int    // the largest number of characters
	Mine    *note.Note
	Others  []note.Note // what the person wrote in the other sections of the chapter, in the order of the book, when they read all of them
}

// Share is the address of a new post with the sentence.
func (d understood) Share() string {
	return d.Post + "?" + url.Values{"kind": {"understood"}, "about": {d.Section.String()}, "text": {d.Mine.Text}}.Encode()
}

// Understood returns what the viewer wrote about a section, for the top of the page, and the form for the end of it. The chapter has the sections whose sentences are at the end too. A visitor has none.
func (a *Web) Understood(r *http.Request, section ref.Ref, chapter []ref.Ref) (top, end template.HTML, err error) {
	if !viewer(r).SignedIn() {
		return "", "", nil
	}
	list, err := a.s.Understood(r.Context(), viewer(r), slices.Concat([]ref.Ref{section}, chapter)...)
	if err != nil {
		return "", "", err
	}
	all := make([]*note.Note, len(list))
	for i := range list {
		all[i] = &list[i]
	}
	if err := a.s.Finish(r.Context(), viewer(r), a.view(r), all...); err != nil {
		return "", "", err
	}
	d := understood{Section: section, Back: r.URL.Path, Post: a.opt.Post, Most: note.MaxSentence}
	for _, s := range slices.Concat([]ref.Ref{section}, chapter) {
		switch i := slices.IndexFunc(list, func(n note.Note) bool { return n.Place.Ref == s }); {
		case i < 0:
		case s == section:
			d.Mine = &list[i]
		default:
			d.Others = append(d.Others, list[i])
		}
	}
	if d.Mine != nil {
		if top, err = a.web.Part(r, "wrote", d); err != nil {
			return "", "", err
		}
	}
	end, err = a.web.Part(r, "understood", d)
	return top, end, err
}

// understand stores the sentence of a section, and goes back to its end.
func (a *Web) understand(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	section, err := ref.Parse(f.Get("section"))
	if err != nil || section.Kind != ref.Section {
		return errs.New(errs.NotFound, "this page does not exist")
	}
	if _, err := a.s.Understand(r.Context(), viewer(r), section, strings.ReplaceAll(f.Get("text"), "\r\n", "\n")); err != nil {
		return err
	}
	p, err := a.s.At(r.Context(), viewer(r), section)
	if err != nil {
		return err
	}
	return to(w, r, p.URL+"#read")
}
