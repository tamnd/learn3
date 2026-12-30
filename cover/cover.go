// Package cover draws the covers of books, articles and paths. A cover is a true figure of its subject: a lattice, a knot, the prime numbers on a spiral. The name of the work chooses the figure and its numbers, so the same work always has the same cover, and nothing is stored.
//
// Of chooses the look of a work, and Look.URL is the address of the picture. Routes adds the pictures to a program.
package cover

import (
	"cmp"
	"hash/fnv"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
)

// Look says how a cover looks. Another program can make one from its own rules.
type Look struct {
	Subject string // the colour, as "algebra"
	Figure  string // the figure, as "lattice"
	Seed    int    // the numbers in the figure, from 0 to 999
}

// Colours has the background of each subject. The variables with the same names in the style of the shell have the same values.
var Colours = map[string]string{
	"school": "#e9ad12", "foundations": "#4a5568", "algebra": "#2456d6", "analysis": "#b4183c", "geometry": "#0b7a75",
	"number": "#7a3fc4", "discrete": "#c2410c", "probability": "#b0307a", "computation": "#1f6f9e",
}

// Dark says that the letters on a colour are dark. All other colours have white letters.
func (l Look) Dark() bool { return l.Subject == "school" }

// subjects finds the colour from a word in the name of a shelf.
var subjects = []struct{ word, subject string }{
	{"school", "school"}, {"foundation", "foundations"}, {"logic", "foundations"}, {"number", "number"}, {"algebra", "algebra"}, {"analysis", "analysis"}, {"calculus", "analysis"},
	{"geometry", "geometry"}, {"topology", "geometry"}, {"discrete", "discrete"}, {"combinator", "discrete"}, {"probab", "probability"}, {"statist", "probability"}, {"comput", "computation"}, {"appl", "computation"},
}

// figures finds the figure from a word in the name of a work. The first word that fits wins, so a narrow word stands before a wide one.
var figures = []struct{ word, figure string }{
	{"graph theory", "graph"}, {"functions and graphs", "area"}, {"elliptic curve", "cubic"}, {"elliptic eq", "levels"}, {"number field", "ulam"}, {"local field", "tree"}, {"geometric group", "tree"}, {"lie ", "lattice"},
	{"algebraic number", "ulam"}, {"numerical linear", "lattice"}, {"linear functions", "area"}, {"several complex", "conformal"}, {"special functions", "spiral"},
	{"algebraic topology", "knot"}, {"differential topology", "saddle"}, {"differential geometry", "saddle"}, {"differential eq", "field"}, {"numbers to", "blocks"}, {"adding", "blocks"}, {"multipl", "blocks"}, {"big numbers", "blocks"}, {"integers", "blocks"},
	{"fraction", "parts"}, {"decimal", "parts"}, {"ratio", "parts"}, {"divid", "parts"}, {"shapes", "triangle"}, {"euclid", "triangle"}, {"classical geo", "triangle"}, {"transformation", "triangle"}, {"trigonometry", "wave"},
	{"pattern", "pascal"}, {"counting", "pascal"}, {"combinator", "pascal"}, {"ring", "pascal"}, {"polynomial", "cubic"}, {"equations", "cubic"}, {"varieties", "cubic"}, {"cryptograph", "cubic"}, {"scheme", "arrows"}, {"categor", "arrows"}, {"homolog", "arrows"}, {"module", "arrows"},
	{"group", "star"}, {"galois", "star"}, {"symmetr", "star"}, {"complex", "conformal"}, {"riemann surf", "conformal"},
	{"surface", "saddle"}, {"manifold", "saddle"}, {"riemann", "saddle"}, {"symplectic", "field"}, {"dynamic", "field"}, {"mechanic", "field"}, {"multivariable", "field"}, {"vector", "lattice"}, {"linear", "lattice"}, {"matri", "lattice"},
	{"topolog", "knot"}, {"knot", "knot"}, {"stochastic", "walk"}, {"random", "walk"}, {"ergodic", "walk"}, {"process", "walk"}, {"fourier", "wave"}, {"harmonic", "wave"}, {"spectral", "wave"}, {"signal", "wave"},
	{"sequence", "spiral"}, {"exponential", "spiral"}, {"asymptotic", "spiral"}, {"integral", "area"}, {"measure", "area"}, {"calculus", "area"}, {"real analysis", "area"}, {"optimi", "levels"}, {"numerical", "levels"}, {"functional", "levels"},
	{"set theory", "sets"}, {"proofs", "sets"}, {"forcing", "tree"}, {"proof", "tree"}, {"logic", "tree"}, {"comput", "tree"}, {"algorithm", "tree"}, {"type theory", "tree"}, {"information", "tree"}, {"coding", "tree"}, {"complexity", "tree"}, {"formal", "tree"}, {"model", "sets"},
	{"data", "bars"}, {"statist", "bell"}, {"probab", "bell"}, {"chance", "bell"}, {"number", "ulam"}, {"prime", "ulam"}, {"diophant", "ulam"}, {"graph", "graph"}, {"network", "graph"}, {"discrete", "graph"}, {"function", "area"}, {"analysis", "area"}, {"geometry", "triangle"}, {"algebra", "star"},
}

// Of chooses the look of a work. Shelf and name are the English names, so the cover is the same in each language.
func Of(shelf, name string) Look {
	shelf, name = strings.ToLower(shelf), strings.ToLower(name)
	h := fnv.New32a()
	h.Write([]byte(name)) //nolint:errcheck,gosec // a hash never fails
	n := h.Sum32()
	l := Look{Seed: int(n % 1000)}
	for _, s := range subjects {
		if strings.Contains(shelf, s.word) {
			l.Subject = s.subject
			break
		}
	}
	if l.Subject == "" {
		names := []string{"algebra", "analysis", "computation", "discrete", "foundations", "geometry", "number", "probability"}
		h.Reset()
		h.Write([]byte(shelf)) //nolint:errcheck,gosec // a hash never fails
		l.Subject = names[h.Sum32()%8]
	}
	for _, f := range figures {
		if strings.Contains(name, f.word) {
			l.Figure = f.figure
			return l
		}
	}
	names := Figures()
	l.Figure = names[int(n/1000)%len(names)]
	return l
}

// Figures returns the names of all figures in the order of the alphabet.
func Figures() []string {
	names := make([]string, 0, len(draw))
	for name := range draw {
		names = append(names, name)
	}
	slices.SortFunc(names, cmp.Compare[string])
	return names
}

// URL is the address of the picture of a cover. What is at an address never changes: when a figure gets a better drawing, the number of the version in the address is a new one.
func (l Look) URL() string {
	return "/covers/" + version + "/" + l.Subject + "/" + l.Figure + "/" + strconv.Itoa(l.Seed) + ".svg"
}

const version = "1"

// Routes adds the pictures to a program. They have no secret, so each person can see them.
func Routes(m *httpx.Mux) {
	m.Page("GET /covers/{version}/{subject}/{figure}/{seed}", func(w http.ResponseWriter, r *http.Request) error {
		seed, ok := strings.CutSuffix(r.PathValue("seed"), ".svg")
		n, err := strconv.Atoi(seed)
		l := Look{r.PathValue("subject"), r.PathValue("figure"), n}
		if r.PathValue("version") != version || !ok || err != nil || r.URL.Path != l.URL() {
			return errs.ErrNotFound
		}
		b := l.SVG()
		if b == nil {
			return errs.ErrNotFound
		}
		h := w.Header()
		h.Set("Content-Type", "image/svg+xml")
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
		_, err = w.Write(b)
		return err
	}, httpx.Open(), httpx.Cost(0)) // one page has many covers
}
