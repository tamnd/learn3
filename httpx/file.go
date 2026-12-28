package httpx

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"time"

	"github.com/tamnd/learn3/errs"
)

// File sends a file that a person uploaded. The tag is another one when the content is another one, as a hash.
//
// The browser shows the file with the type that it has here, and runs nothing in it. It keeps the file for an hour and gives it to no other site.
func File(w http.ResponseWriter, r *http.Request, f io.ReadSeeker, kind, tag string) error {
	h := w.Header()
	h.Set("Content-Type", kind)
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Cache-Control", "private, max-age=3600")
	h.Set("ETag", `"`+tag+`"`)
	http.ServeContent(w, r, "", time.Time{}, f)
	return nil
}

// formMemory is how much of a form with files stays in memory. The rest is on the disk until the end of the request.
const formMemory = 1 << 20

// Form reads the fields of a form, and its files when it has some. A field that is not there is empty.
func Form(r *http.Request) (url.Values, error) {
	err := r.ParseForm() // the next call does not return an error of this one
	if err == nil {
		err = r.ParseMultipartForm(formMemory)
	}
	if err == nil || errors.Is(err, http.ErrNotMultipart) {
		return r.PostForm, nil
	}
	if err = tooLarge(err); errs.KindOf(err) == errs.TooLarge {
		return nil, err
	}
	return nil, errs.Wrap(errs.Invalid, err, "this form is broken")
}

// Zip sends a zip file with private data, which the browser stores under a name.
func Zip(w http.ResponseWriter, name string, data []byte) error {
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Header().Set("Cache-Control", "private, no-store")
	_, err := w.Write(data)
	return err
}
