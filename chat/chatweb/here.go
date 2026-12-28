package chatweb

import (
	"encoding/json/v2"
	"net/http"
	"strings"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
)

// SettingsPage is the address where a person chooses whether the others see them.
const SettingsPage = "/chat/settings"

const mostHere = 3 // names on a page

// hereData is who else has the same chat open.
type hereData struct {
	Names string // the first ones
	More  int    // how many others there are
	All   string // the names by id as JSON, for the script
}

func present(list []access.Person) (d hereData, err error) {
	all, first := map[string]string{}, []string{}
	for i, p := range list {
		all[p.ID.String()] = p.Name
		if i < mostHere {
			first = append(first, p.Name)
		}
	}
	b, err := json.Marshal(all, json.Deterministic(true))
	return hereData{strings.Join(first, ", "), len(list) - len(first), string(b)}, err
}

// here hears from the script that the viewer has the page open, and answers with the others. The field topic says that the viewer writes there. A chat that does not show it has an answer without content, and the script stops.
func (a *Web) here(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	var topic id.ID
	if text := f.Get("topic"); text != "" {
		if topic, err = id.Parse(text); err != nil {
			return errs.New(errs.NotFound, "this page does not exist")
		}
	}
	list, err := a.s.Here(r.Context(), viewer(r), x, topic)
	if errs.KindOf(err) == errs.Off {
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
	if err != nil {
		return err
	}
	d, err := present(list)
	if err != nil {
		return err
	}
	return a.part(w, r, "here", d)
}

func (a *Web) settings(w http.ResponseWriter, r *http.Request) error {
	shown, err := a.s.Shown(r.Context(), viewer(r))
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "settings", shown)
}

func (a *Web) set(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	if err := a.s.Show(r.Context(), viewer(r), f.Get("shown") == "on"); err != nil {
		return err
	}
	return to(w, r, SettingsPage+"?done=saved")
}
