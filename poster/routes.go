package poster

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/ref"
)

// Source returns the card of a thing for a visitor. It reports false for a thing that a visitor cannot read.
type Source func(r *http.Request, thing ref.Ref) (Card, bool, error)

// URL is the address of the picture of a thing. The name of the card is in it, so a thing that changes gets a new address, and a network does not keep the old picture.
func (c Card) URL(f Format, thing ref.Ref) string {
	return (&url.URL{Path: "/posters/" + c.Hash() + "/" + string(f) + "/" + thing.String() + ".png"}).EscapedPath()
}

// Routes adds the pictures to a program. Each picture is for a visitor, whoever asks for it. So a thing that is deleted or private has none, also at an address that somebody kept.
func Routes(m *httpx.Mux, cards Source) {
	s := NewShop()
	m.Page("GET /posters/{hash}/{format}/{thing...}", func(w http.ResponseWriter, r *http.Request) error {
		name, ok := strings.CutSuffix(r.PathValue("thing"), ".png")
		f := Format(r.PathValue("format"))
		thing, err := ref.Parse(name)
		if !ok || err != nil || !slices.Contains(Formats(), f) {
			return errs.ErrNotFound
		}
		ctx := r.Context()
		c, ok, err := cards(r.WithContext(access.With(ctx, access.Viewer{})), thing)
		if err != nil {
			return err
		}
		if !ok {
			return errs.ErrNotFound
		}
		hash := c.Hash()
		b, err := s.PNG(ctx, c, f)
		if err != nil {
			return err
		}
		h := w.Header()
		h.Set("Content-Type", "image/png")
		if r.PathValue("hash") == hash {
			h.Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			// The thing changed after somebody shared it. The picture is the one of today.
			h.Set("Cache-Control", "public, max-age=300")
			h.Add("Vary", "Cookie, Accept-Language")
		}
		_, err = w.Write(b)
		return err
	}, httpx.Open())
}

// Shop draws the pictures, two at a time at most, and keeps the last ones. A link that many people see at the same moment is drawn once or twice.
type Shop struct {
	busy chan struct{}

	mu    sync.Mutex
	kept  map[string][]byte
	order []string // the names of the kept pictures, the oldest first
}

// NewShop returns a shop without pictures.
func NewShop() *Shop { return &Shop{busy: make(chan struct{}, 2), kept: map[string][]byte{}} }

// most is the number of pictures that the program keeps. They need about 6 MB.
const most = 64

func (s *Shop) find(name string) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.kept[name]
}

// PNG returns the picture of a card.
func (s *Shop) PNG(ctx context.Context, c Card, f Format) ([]byte, error) {
	name := c.Hash() + string(f)
	if b := s.find(name); b != nil {
		return b, nil
	}
	select {
	case s.busy <- struct{}{}:
		defer func() { <-s.busy }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if b := s.find(name); b != nil { // another request drew it in the meantime
		return b, nil
	}
	b, err := c.PNG(f)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.kept[name] == nil {
		s.kept[name], s.order = b, append(s.order, name)
	}
	if len(s.order) > most {
		delete(s.kept, s.order[0])
		s.order = s.order[1:]
	}
	return b, nil
}
