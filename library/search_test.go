package library

import (
	"strings"
	"testing"

	"github.com/tamnd/learn3/library/pack"
)

func TestSearch(t *testing.T) {
	e := books(t, "set A1/01/01", "vector-space A1/01/02", "vector A1/01/03", "topological-vector-space B1/01/01", "dinh-thuc A1/02/01")
	e.Info.Subject = "math"
	e.Volumes[0].Title = pack.Text{"en": "Vector Spaces", "vi": "Không gian vectơ"}
	e.sections["A1/01/02"].Section.Title = pack.Text{"en": "Spaces of vectors"}
	e.concepts["vector-space"].Term = pack.Text{"en": "vector space", "vi": "không gian vectơ"}
	e.concepts["dinh-thuc"].Term = pack.Text{"en": "determinant", "vi": "Định thức"}
	for words, want := range map[string]string{
		"Vector":       "concept:math/vector volume:math/A1 concept:math/vector-space concept:math/topological-vector-space section:math/A1/01/02",
		"vector space": "concept:math/vector-space volume:math/A1 concept:math/topological-vector-space section:math/A1/01/02",
		"a1":           "volume:math/A1 section:math/A1/01/01 section:math/A1/01/02 section:math/A1/01/03 section:math/A1/02/01 section:math/A1/02/02 section:math/A1/02/03",
		"KHONG GIAN":   "volume:math/A1 concept:math/vector-space",
		"định":         "concept:math/dinh-thuc",
		"dinh thuc":    "concept:math/dinh-thuc",
		"determ":       "concept:math/dinh-thuc",
		"ector":        "",
		" - ":          "",
		"":             "",
	} {
		var got []string
		for _, r := range e.Search(words, 20) {
			got = append(got, r.String())
		}
		if s := strings.Join(got, " "); s != want {
			t.Errorf("%q\n got %s\nwant %s", words, s, want)
		}
	}
	if n := len(e.Search("vector", 2)); n != 2 {
		t.Errorf("%d results", n)
	}
}
