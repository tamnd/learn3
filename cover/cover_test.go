package cover_test

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/tamnd/learn3/cover"
	"github.com/tamnd/learn3/httpx"
)

func TestOf(t *testing.T) {
	for _, c := range []struct{ shelf, name, subject, figure string }{
		{"Algebra", "Linear Algebra", "algebra", "lattice"},
		{"Algebra", "Groups", "algebra", "star"},
		{"Analysis", "Calculus", "analysis", "area"},
		{"Analysis", "Ordinary Differential Equations", "analysis", "field"},
		{"Analysis", "Complex Analysis", "analysis", "conformal"},
		{"Geometry and topology", "Topology", "geometry", "knot"},
		{"Number theory", "Elementary Number Theory", "number", "ulam"},
		{"Discrete mathematics", "Graph Theory", "discrete", "graph"},
		{"Probability and statistics", "Probability", "probability", "bell"},
		{"Foundations", "Set Theory", "foundations", "sets"},
		{"School", "Fractions", "school", "parts"},
		{"Computation and applications", "Optimization", "computation", "levels"},
	} {
		l := cover.Of(c.shelf, c.name)
		if l.Subject != c.subject || l.Figure != c.figure {
			t.Errorf("%s in %s has %s and %s, want %s and %s", c.name, c.shelf, l.Subject, l.Figure, c.subject, c.figure)
		}
		if l != cover.Of(c.shelf, c.name) {
			t.Errorf("%s has two looks", c.name)
		}
	}
	// A shelf that nobody thought of has a cover too.
	if l := cover.Of("Cooking", "Bread"); l.SVG() == nil || l.Dark() {
		t.Errorf("the look of a book about bread is %+v", l)
	}
	if a, b := cover.Of("Algebra", "Groups"), cover.Of("Algebra", "Finite Groups"); a.URL() == b.URL() {
		t.Error("two books have one cover")
	}
}

// Each figure is well-formed and small with different numbers in it, and it has no number that is not finite.
func TestSVG(t *testing.T) {
	bad := regexp.MustCompile(`NaN|Inf|e[+-]\d`)
	for _, figure := range cover.Figures() {
		for seed := 0; seed < 1000; seed += 37 {
			b := cover.Look{Subject: "algebra", Figure: figure, Seed: seed}.SVG()
			if len(b) > 6<<10 {
				t.Errorf("%s %d has %d bytes", figure, seed, len(b))
			}
			if m := bad.Find(b); m != nil {
				t.Errorf("%s %d has the number %s", figure, seed, m)
			}
			d := xml.NewDecoder(bytes.NewReader(b))
			for {
				if _, err := d.Token(); errors.Is(err, io.EOF) {
					break
				} else if err != nil {
					t.Fatalf("%s %d: %v", figure, seed, err)
				}
			}
		}
	}
	for _, l := range []cover.Look{{"red", "knot", 1}, {"algebra", "cat", 1}, {"algebra", "knot", -1}, {"algebra", "knot", 1000}} {
		if l.SVG() != nil {
			t.Errorf("there is a picture for %+v", l)
		}
	}
}

func TestRoutes(t *testing.T) {
	m := httpx.New(httpx.Options{Log: slog.New(slog.DiscardHandler)})
	cover.Routes(m)
	h := m.Handler()
	ask := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
		return w
	}
	url := cover.Of("Algebra", "Linear Algebra").URL()
	w := ask(url)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/svg+xml" || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("%s: %d %v", url, w.Code, w.Header())
	}
	for _, path := range []string{"/covers/0/algebra/knot/1.svg", "/covers/1/algebra/knot/1", "/covers/1/algebra/knot/01.svg", "/covers/1/algebra/knot/1000.svg", "/covers/1/algebra/cat/1.svg", "/covers/1/red/knot/1.svg", "/covers/1/algebra/knot/x.svg"} {
		if w := ask(path); w.Code != http.StatusNotFound {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
}

// The colours in the pictures and in the style of the shell are the same.
func TestColours(t *testing.T) {
	b, err := os.ReadFile("../ui/assets/learn3.css")
	if err != nil {
		t.Fatal(err)
	}
	for name, colour := range cover.Colours {
		if !strings.Contains(string(b), "--"+name+": "+colour+";") {
			t.Errorf("the style of the shell does not have the colour %s for %s", colour, name)
		}
	}
}
