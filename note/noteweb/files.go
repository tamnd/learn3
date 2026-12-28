package noteweb

import (
	"bytes"
	"mime/multipart"
	"net/http"

	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/note"
)

// moved is the page that takes files and gives them.
type moved struct {
	Result  *note.Imported
	Skipped []skipped
	More    int // skipped files that the page does not name
}

type skipped struct{ Path, Problem string }

// maxSkipped is the number of skipped files that the page names.
const maxSkipped = 50

func (a *Web) filesPage(w http.ResponseWriter, r *http.Request) error {
	return a.web.Show(w, r, "files", moved{})
}

func (a *Web) bring(w http.ResponseWriter, r *http.Request) error {
	if _, err := httpx.Form(r); err != nil {
		return a.web.Fail(w, r, "files", moved{}, err)
	}
	var u note.Upload
	if r.MultipartForm != nil {
		defer func() { _ = r.MultipartForm.RemoveAll() }()
		for _, h := range r.MultipartForm.File["files"] {
			if h.Filename == "" {
				continue
			}
			if err := add(&u, h); err != nil {
				return a.web.Fail(w, r, "files", moved{}, err)
			}
		}
	}
	out, err := a.s.Import(r.Context(), viewer(r), &u)
	if err != nil {
		return a.web.Fail(w, r, "files", moved{}, err)
	}
	d := moved{Result: &out}
	for _, s := range out.Skipped {
		if len(d.Skipped) == maxSkipped {
			d.More = len(out.Skipped) - maxSkipped
			break
		}
		text, ok := a.web.Message(r, s.Err)
		if !ok {
			return s.Err
		}
		d.Skipped = append(d.Skipped, skipped{s.Path, text})
	}
	return a.web.Show(w, r, "files", d)
}

func add(u *note.Upload, h *multipart.FileHeader) error {
	f, err := h.Open()
	if err != nil {
		return err
	}
	defer f.Close()
	return u.Add(h.Filename, f, h.Size)
}

func (a *Web) zip(w http.ResponseWriter, r *http.Request) error {
	var b bytes.Buffer // an error must not leave the person with half a file
	if err := a.s.Zip(r.Context(), viewer(r), &b); err != nil {
		return err
	}
	return httpx.Zip(w, "notes.zip", b.Bytes())
}
