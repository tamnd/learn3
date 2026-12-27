package postweb

import (
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"slices"
	"strconv"

	"github.com/tamnd/learn3/blob"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/post"
)

// shown is a picture on a page. The width and the height are for the page, so that the text does not jump when the picture arrives.
type shown struct {
	URL, Alt      string
	N             int
	Width, Height int
}

// One picture has the size that fits in this box. More than one are in a row with one height, and only a very wide one is lower. Nothing is cut.
const (
	boxWidth, boxHeight = 560, 430
	rowHeight           = 208
	quoteHeight         = 144
)

func show(x id.ID, list []post.Picture, height int) []shown {
	out := make([]shown, len(list))
	for i, p := range list {
		w, h := p.Width, p.Height
		if len(list) > 1 || height != rowHeight {
			w, h = w*height/h, height
		}
		if w > boxWidth {
			w, h = boxWidth, h*boxWidth/w
		}
		if h > boxHeight {
			w, h = w*boxHeight/h, boxHeight
		}
		out[i] = shown{address(x) + "/pictures/" + strconv.Itoa(p.N), p.Alt, p.N, max(w, 1), max(h, 1)}
	}
	return out
}

// Shown returns the pictures of a post.
func (i item) Shown() []shown { return show(i.ID, i.Pictures, rowHeight) }

// quote is a post in a box.
type quote struct{ *post.Quote }

// Shown returns the pictures of the quoted post.
func (q quote) Shown() []shown { return show(q.ID, q.Pictures, quoteHeight) }

// Quoted returns the box with the post that this one quotes.
func (i item) Quoted() *quote {
	if i.Quote == nil {
		return nil
	}
	return &quote{i.Quote}
}

// attached is a picture in the form, or the reason why there is none.
type attached struct {
	ID      id.ID // zero for a picture that the post has already
	URL     string
	Alt     string
	Problem string
}

// waiting is a picture that is in no post yet. The route of blob/blobapi shows it to the person who added it.
func waiting(x id.ID, alt string) attached {
	return attached{ID: x, URL: "/api/v1/pictures/" + x.String(), Alt: alt}
}

// addPicture takes a picture from the script of the form and returns its place in the form.
func (a *Web) addPicture(w http.ResponseWriter, r *http.Request) error {
	var v attached
	p, err := a.s.Pictures().Add(r.Context(), viewer(r), httpx.Body(r))
	if err != nil {
		text, ok := a.web.Message(r, err)
		if !ok {
			return err
		}
		v.Problem = text
	} else {
		v = waiting(p.ID, "")
	}
	html, err := a.web.Part(r, "attached", v)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, err = io.WriteString(w, string(html))
	return err
}

// pictures reads the pictures that the form has already, without the one that the person took out.
func pictures(f url.Values) (list []attached, err error) {
	alts := f["alt"]
	for i, s := range f["picture"] {
		x, err := number(s)
		if err != nil {
			return nil, err
		}
		if s == f.Get("remove") || i >= len(alts) {
			continue
		}
		list = append(list, waiting(x, alts[i]))
	}
	return list, nil
}

// upload adds the files that a browser without a script sends with the form.
func (a *Web) upload(r *http.Request, d *draft) error {
	if r.MultipartForm == nil || a.s.Pictures() == nil {
		return nil
	}
	files := slices.DeleteFunc(slices.Clone(r.MultipartForm.File["files"]), func(f *multipart.FileHeader) bool { return f.Size == 0 })
	if len(d.Pictures)+len(files) > post.MaxPictures {
		return errs.Field("pictures", "a post has at most %d pictures", post.MaxPictures)
	}
	for _, h := range files {
		p, err := a.file(r, h)
		if err != nil {
			return err
		}
		d.Pictures, d.Added = append(d.Pictures, waiting(p.ID, "")), true
	}
	return nil
}

func (a *Web) file(r *http.Request, h *multipart.FileHeader) (blob.Picture, error) {
	f, err := h.Open()
	if err != nil {
		return blob.Picture{}, err
	}
	defer f.Close()
	return a.s.Pictures().Add(r.Context(), viewer(r), f)
}
