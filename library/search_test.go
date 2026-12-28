package library

import (
	"strings"
	"testing"

	"github.com/tamnd/learn3/library/pack"
	"github.com/tamnd/learn3/ref"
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
	if got := e.Search("vector", 1, ref.Concept); len(got) != 1 || got[0].String() != "concept:math/vector" {
		t.Errorf("the concepts are %v", got)
	}
	if n := len(e.Search("vector", 2)); n != 2 {
		t.Errorf("%d results", n)
	}
}

// A word in one of the languages means its concept, when no other concept has it.
func TestCalled(t *testing.T) {
	e := books(t, "rank A1/01/01", "row A1/01/02", "order A1/01/03", "degree A1/02/01", "group A1/02/02")
	e.Info.Subject = "math"
	for id, term := range map[string]string{"rank": "hạng", "row": "hàng", "order": "bậc", "degree": "bậc", "group": "rank"} {
		e.concepts[id].Term = pack.Text{"en": id, "vi": term}
	}
	e.concepts["rank"].Forms = map[string][]string{"en": {"ranks", "rank of a matrix"}}
	for name, want := range map[string]string{
		"hạng":             "rank",
		"Hạng":             "rank",
		"hàng":             "row",
		"hang":             "rank row",
		"háng":             "",
		"bậc":              "order degree",
		"rank":             "rank group",
		"rank-of-a-matrix": "rank",
		"ran":              "",
		"#":                "",
	} {
		var got []string
		for _, r := range e.Called(name) {
			got = append(got, strings.TrimPrefix(r.String(), "concept:math/"))
		}
		if s := strings.Join(got, " "); s != want {
			t.Errorf("%q is %q, want %q", name, s, want)
		}
	}
	for name, want := range map[string]string{"hạng": "rank", "ranks": "rank", "hàng": "row", "hang": "", "bậc": "", "rank": ""} {
		if got := e.term(name); got != want {
			t.Errorf("%q means %q, want %q", name, got, want)
		}
	}
}
