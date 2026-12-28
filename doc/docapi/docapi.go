// Package docapi has the route that shows how a text will look, for an editor.
package docapi

import (
	"context"

	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/ref"
)

// Options has what the texts need. All fields can be empty.
type Options struct {
	Subject string     // the subject of a label that does not name one, as "math"
	Math    doc.Math   // shows the formulas
	Cards   ref.Lookup // gives the titles of references

	// Word gives the names of the blocks in the language of the viewer in the context.
	Word func(ctx context.Context) func(kind string) string
}

// API is the feature with the route.
type API struct{ opt Options }

// New returns the feature.
func New(opt Options) *API { return &API{opt} }

// Name returns "doc.api".
func (a *API) Name() string { return "doc.api" }

// Routes adds the route.
func (a *API) Routes(m *httpx.Mux) {
	m.JSON[PreviewReq, Preview]("POST /api/v1/preview", a.preview, httpx.Summary("Show how a text will look"))
}

// PreviewReq is a text that a person writes now.
type PreviewReq struct {
	Text    string `json:"text"`
	Profile string `json:"profile"` // message, post, answer, page or note
}

// Preview is the text as a reader will see it.
type Preview struct {
	HTML     string        `json:"html"`
	Problems []doc.Problem `json:"problems"`
}

var profiles = map[string]doc.Profile{"message": doc.Message, "post": doc.Post, "answer": doc.Answer, "page": doc.Page, "note": doc.Note}

func (a *API) preview(ctx context.Context, r PreviewReq) (Preview, error) {
	profile, ok := profiles[r.Profile]
	if !ok {
		return Preview{}, errs.Field("profile", "the profile is message, post, answer, page or note")
	}
	d, problems := doc.Parse(r.Text, profile.In(a.opt.Subject))
	html := doc.Renderer{Math: a.opt.Math}
	p := Preview{Problems: append([]doc.Problem{}, problems...)}
	p.HTML, problems = html.Render(d)
	p.Problems = append(p.Problems, problems...)
	var v doc.View
	if a.opt.Word != nil {
		v.Word = a.opt.Word(ctx)
	}
	return p, doc.Finish(ctx, a.opt.Cards, v, &p.HTML)
}
