package full

import (
	"html/template"
	"net/http"

	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/ui"
)

// waits returns what waits for the viewer in one feature, and whether they use the feature at all. The HTML is empty when nothing waits.
type waits func(r *http.Request) (template.HTML, bool, error)

// today is the first page of a person who studies: the meetings of the day, the next steps, the cards that come back and the open exercises. It has an end, and it says when nothing waits.
type today struct {
	web *ui.Web

	// Each of these is nil when the site does not have the feature. A person with a path has their next section there, so reading is for the others.
	meetings, paths, reading, cards, exercises waits
}

func (today) Name() string { return "today" }

func (t today) Routes(m *httpx.Mux) { m.Page("GET /today", t.show, httpx.Member()) }

func (t today) show(w http.ResponseWriter, r *http.Request) error {
	d := struct {
		Parts []template.HTML
		Used  bool
		Path  bool
	}{Path: t.paths != nil}
	add := func(part waits) (bool, error) {
		if part == nil {
			return false, nil
		}
		h, used, err := part(r)
		if h != "" {
			d.Parts = append(d.Parts, h)
		}
		d.Used = d.Used || used
		return h != "", err
	}
	if _, err := add(t.meetings); err != nil {
		return err
	}
	next, err := add(t.paths)
	if err != nil {
		return err
	}
	if !next {
		if _, err := add(t.reading); err != nil {
			return err
		}
	}
	for _, part := range []waits{t.cards, t.exercises} {
		if _, err := add(part); err != nil {
			return err
		}
	}
	return t.web.Show(w, r, "today", d)
}
