package blogweb

import (
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/tamnd/learn3/blog"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/ui"
)

// langs are the languages that the form offers, each one with its own name. A text can have another one through the JSON routes.
var langs = []ui.Choice{
	{Value: "ar", Text: "العربية"}, {Value: "de", Text: "Deutsch"}, {Value: "en", Text: "English"}, {Value: "es", Text: "Español"}, {Value: "fr", Text: "Français"},
	{Value: "hi", Text: "हिन्दी"}, {Value: "id", Text: "Bahasa Indonesia"}, {Value: "it", Text: "Italiano"}, {Value: "ja", Text: "日本語"}, {Value: "ko", Text: "한국어"},
	{Value: "pl", Text: "Polski"}, {Value: "pt", Text: "Português"}, {Value: "ru", Text: "Русский"}, {Value: "th", Text: "ไทย"}, {Value: "tr", Text: "Türkçe"},
	{Value: "uk", Text: "Українська"}, {Value: "vi", Text: "Tiếng Việt"}, {Value: "zh", Text: "中文"},
}

// clock is how a browser writes a day and a time in a field.
const clock = "2006-01-02T15:04"

// details is the form that publishes, with all that is not the text.
type details struct {
	blog.Draft
	Auto     string // the name when the field is empty
	Langs    []ui.Choice
	Concepts []concept
	Series   []blog.Arrangement // all series of the author
	Origins  []blog.Draft       // what the article can be a translation of
	Wrong    string             // the correction
	When     string             // for the field with the time
	At       string             // the exact time, which a script writes into the field with the clock of the reader
}

type concept struct {
	ref.Card
	On bool
}

// Live says that readers see the article now.
func (d details) Live() bool { return d.State == blog.Published }

// Named is the name of a language in that language.
func (details) Named(lang string) string { return named(lang) }

func named(lang string) string {
	for _, c := range langs {
		if c.Value == lang {
			return c.Text
		}
	}
	return lang
}

// details adds to an article what the form needs. The article can have the values that the author just sent.
func (a *Web) details(r *http.Request, x blog.Draft) (details, error) {
	d := details{Draft: x, Langs: langs, Auto: doc.Slug(x.Title)}
	if !slices.ContainsFunc(langs, func(c ui.Choice) bool { return c.Value == x.Lang }) {
		d.Langs = append([]ui.Choice{{Value: x.Lang, Text: x.Lang}}, langs...)
	}
	if !x.Due.IsZero() {
		d.When, d.At = x.Due.UTC().Format(clock), x.Due.UTC().Format(time.RFC3339)
	}
	cards, err := a.s.Offer(r.Context(), viewer(r), x)
	for _, c := range cards {
		d.Concepts = append(d.Concepts, concept{c, slices.Contains(x.About, c.Ref)})
	}
	if err != nil {
		return d, err
	}
	if d.Series, err = a.s.MySeries(r.Context(), viewer(r)); err != nil {
		return d, err
	}
	d.Origins, err = a.s.Originals(r.Context(), viewer(r), x.ID)
	return d, err
}

func (a *Web) publishPage(w http.ResponseWriter, r *http.Request) error {
	x, err := a.own(r)
	if err != nil {
		return err
	}
	d, err := a.details(r, x)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "publish", d)
}

// publish saves the details, and then the button says what comes next.
func (a *Web) publish(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	x, err := a.own(r)
	if err != nil {
		return err
	}
	c := blog.Change{Slug: new(f.Get("slug")), Summary: new(lines(f, "summary")), Lang: new(f.Get("lang")), Licence: new(blog.Licence(f.Get("licence"))), Canonical: new(f.Get("canonical")), Series: new(f.Get("series"))}
	origin, err := number(f.Get("translation_of"))
	if err != nil {
		return err
	}
	c.Origin = &origin
	c.Version, _ = strconv.Atoi(f.Get("version")) // zero is no version, and the service says so
	about := []ref.Ref{}
	for _, s := range f["about"] {
		if t, err := ref.Parse(s); err == nil {
			about = append(about, t)
		}
	}
	c.About = &about

	ctx, v, do := r.Context(), viewer(r), f.Get("do")
	done, wrong := a.s.Save(ctx, v, x.ID, c)
	if wrong == nil {
		x = done
		switch do {
		case "publish":
			done, wrong = a.s.Publish(ctx, v, x.ID, x.Version, f.Get("correction"))
		case "schedule":
			at, err := moment(f.Get("at"), f.Get("when"))
			if wrong = err; err == nil {
				done, wrong = a.s.Schedule(ctx, v, x.ID, x.Version, at)
			}
		}
	}
	if wrong == nil {
		if do == "publish" {
			return to(w, r, done.URL)
		}
		return to(w, r, address(done.ID))
	}
	// The page keeps what the author wrote. After a conflict it is about the text of now, and the next press of the button is good.
	x.Slug, x.Summary, x.Lang, x.Licence, x.Canonical, x.About, x.Series, x.Origin = *c.Slug, *c.Summary, *c.Lang, *c.Licence, *c.Canonical, about, *c.Series, origin
	d, err := a.details(r, x)
	if err != nil {
		return err
	}
	d.Wrong = lines(f, "correction")
	if do == "schedule" {
		d.When, d.At = f.Get("when"), f.Get("at")
	}
	return a.web.Fail(w, r, "publish", d, wrong)
}

// moment reads the time for a scheduled article. A script gives it exactly. Without a script it is the field of the page, and its time is UTC.
func moment(exact, field string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, exact); err == nil {
		return t, nil
	}
	if t, err := time.Parse(clock, field); err == nil {
		return t, nil
	}
	return time.Time{}, errs.Field("at", "choose a day and a time")
}
