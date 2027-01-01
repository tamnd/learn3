package chatweb

import (
	"net/http"
	"slices"
	"strings"

	"github.com/tamnd/learn3/chat"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/ui"
)

// This file has the rooms. The room of a chapter is the topic about its first section, so each topic about such a section is a room.

// Chapter is a chapter of a book.
type Chapter struct {
	Thing  ref.Ref // its first section, which stands for the chapter
	Number string  // as "1", or empty
	Name   string  // without formulas
	Steps  []Step
}

// Step is a section of a chapter that a message can be about.
type Step struct {
	Section ref.Ref
	Number  string
	Title   string // without formulas
}

// Name returns the number and the title.
func (s Step) Name() string { return strings.TrimSpace(s.Number + " " + s.Title) }

// RoomURL is the address of the room for the chapter that the group of a channel reads now.
func RoomURL(channel id.ID) string { return URL(channel) + "/room" }

// shelf finds the chapters for one page. Each chapter is read one time.
type shelf struct {
	r     *http.Request
	find  func(r *http.Request, section ref.Ref) (Chapter, bool, error)
	known map[ref.Ref]*Chapter // by each section in it, and nil for a section without a chapter
}

func (a *Web) shelf(r *http.Request) *shelf {
	return &shelf{r, a.opt.Chapter, map[ref.Ref]*Chapter{}}
}

// chapter returns the chapter of a section, or nil.
func (s *shelf) chapter(section ref.Ref) (*Chapter, error) {
	if s.find == nil || section.Kind != ref.Section {
		return nil, nil
	}
	if c, ok := s.known[section]; ok {
		return c, nil
	}
	c, ok, err := s.find(s.r, section)
	if err != nil || !ok {
		s.known[section] = nil
		return nil, err
	}
	s.known[section], s.known[c.Thing] = &c, &c
	for _, x := range c.Steps {
		s.known[x.Section] = &c
	}
	return &c, nil
}

// name puts the number of a section before its title.
func (s *shelf) name(card *ref.Card) error {
	if card == nil {
		return nil
	}
	c, err := s.chapter(card.Ref)
	if c == nil {
		return err
	}
	if i := slices.IndexFunc(c.Steps, func(x Step) bool { return x.Section == card.Ref }); i >= 0 {
		card.Title = c.Steps[i].Name()
	}
	return nil
}

// topic gives a topic the name of its chapter when it is a room.
func (s *shelf) topic(t *topic) error {
	c, err := s.chapter(t.About)
	if c != nil && c.Thing == t.About {
		t.Chapter = c
	}
	if err == nil && t.Last != nil {
		err = s.name(t.Last.Card)
	}
	return err
}

// room returns the topic for the chapter that the group of a channel reads now, or nil. It has no id before the first message.
func (a *Web) room(r *http.Request, s *shelf, p chat.Place) (*topic, error) {
	if a.opt.Room == nil || p.Since == 0 || p.Direct() {
		return nil, nil
	}
	thing, err := a.opt.Room(r, p)
	if err != nil || thing.IsZero() {
		return nil, err
	}
	x := &topic{Topic: chat.Topic{Channel: p.ID, About: thing}, Now: true}
	switch t, err := a.s.On(r.Context(), viewer(r), p.ID, thing); {
	case err == nil:
		x.Topic = t
	case errs.KindOf(err) != errs.NotFound:
		return nil, err
	case !p.Rights.Write || !p.Rights.Start:
		return nil, nil // nobody wrote there, and the viewer cannot be the first
	}
	if err := s.topic(x); err != nil || x.Chapter == nil {
		return nil, err
	}
	return x, nil
}

// empty returns the page of a room in which nobody wrote.
func (a *Web) empty(r *http.Request) (d channelData, err error) {
	x, err := number(r)
	if err != nil {
		return d, err
	}
	if d.head, err = a.head(r, x); err != nil {
		return d, err
	}
	if d.Room, err = a.room(r, a.shelf(r), d.Place); err != nil || d.Room == nil {
		return d, err
	}
	d.Form = blank(d.URL())
	d.Form.in(*d.Room)
	return d, nil
}

// enter opens the room of a channel. Before the first message, it is a page with a form.
func (a *Web) enter(w http.ResponseWriter, r *http.Request) error {
	d, err := a.empty(r)
	switch {
	case err != nil:
		return err
	case d.Room == nil:
		return to(w, r, d.URL())
	case d.Room.ID != 0:
		return to(w, r, d.Room.URL()+"#new")
	}
	return a.web.Show(w, r, "room", d)
}

// cover switches the cover of a channel on or off for the viewer.
func (a *Web) cover(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	if err := a.s.Cover(r.Context(), viewer(r), x, f.Get("cover") == "yes"); err != nil {
		return err
	}
	return to(w, r, ui.Local(f.Get("back"), URL(x)))
}
