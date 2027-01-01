package progressweb

import (
	"html/template"
	"net/http"
	"time"

	"github.com/tamnd/learn3/progress"
	"github.com/tamnd/learn3/ref"
)

// Ended is a section at its end, with how far the viewer is in its chapter.
type Ended struct {
	Section ref.Ref
	Number  string // of the section, as "6.3", or empty
	Chapter string // the number of the chapter
	Read    int    // the numbered sections of the chapter that the viewer read
	All     int    // the numbered sections of the chapter
	New     int    // the concepts that the chapter defines
	Tiles   string // one for each numbered section, for the template function "tiles"
	Tell    string // the address where the viewer tells others that they finished the chapter, or empty
	Friend  string // the address where the viewer starts the next chapter with a friend, or empty
	Minutes int    // the time for the section. Without it, the script does not mark the section as read
}

// Whole says that the viewer read the whole chapter.
func (e Ended) Whole() bool { return e.Number != "" && e.Read == e.All }

type finish struct {
	Ended
	Back string
	At   time.Time // zero when the person did not read it
}

// Finish returns the head for the end of a section. There the viewer says that they read it, or sees how far they are. For a visitor the result is empty.
func (a *Web) Finish(r *http.Request, e Ended) (h template.HTML, read bool, err error) {
	v := viewer(r)
	if !v.SignedIn() {
		return "", false, nil
	}
	when, err := a.s.WhenRead(r.Context(), v, e.Section)
	if err != nil {
		return "", false, err
	}
	d := finish{e, r.URL.Path, when[e.Section]}
	h, err = a.web.Part(r, "finish", d)
	return h, !d.At.IsZero(), err
}

// mostAsked is how many concepts the end of a section asks about.
const mostAsked = 5

type asked struct {
	Card ref.Card
	Tile int
	Said *progress.Evidence // the last answer, or nil
}

type explain struct {
	Back     string
	Concepts []asked
}

// Explain asks the viewer whether they can explain the concepts of a section. It is empty for a visitor and for a section without concepts.
func (a *Web) Explain(r *http.Request, concepts []ref.Ref) (template.HTML, error) {
	ctx, v := r.Context(), viewer(r)
	concepts = concepts[:min(mostAsked, len(concepts))]
	if !v.SignedIn() || len(concepts) == 0 {
		return "", nil
	}
	known, err := a.s.Some(ctx, v, concepts...)
	if err != nil {
		return "", err
	}
	cards, err := a.opt.Cards(ctx, concepts)
	if err != nil {
		return "", err
	}
	d := explain{Back: r.URL.Path}
	for _, x := range concepts {
		if cards[x].URL == "" {
			continue
		}
		c := known[x]
		one := asked{Card: cards[x], Tile: min(int(c.State), 3)}
		for i, e := range c.Evidence { // there is at most one
			if e.Kind == progress.Said {
				one.Said = &c.Evidence[i]
				break
			}
		}
		d.Concepts = append(d.Concepts, one)
	}
	if len(d.Concepts) == 0 {
		return "", nil
	}
	return a.web.Part(r, "explain", d)
}
