package poster_test

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tamnd/learn3/cover"
	"github.com/tamnd/learn3/poster"
)

// cards has the kinds of cards that the site makes, and some that are difficult.
var cards = map[string]poster.Card{
	"sentence": {Look: cover.Of("Algebra", "Linear Algebra"), Above: "Kim understood", Title: "The rank counts what survives. Two maps with the same rank are the same map in other clothes.", Under: "6.5 Change of basis", Tiles: []int{3, 3, 2, 1, 1, 0, 0}, Site: "learn3"},
	"chapter":  {Look: cover.Of("Analysis", "Real Analysis"), Above: "Lan learned", Title: "Chapter 5: Basis and dimension", Under: "Linear Algebra", Tiles: []int{2, 2, 2, 2, 2, 3, 3}, Facts: "11 concepts, 9 exercises, 6 days", Site: "learn3"},
	"week":     {Look: cover.Of("Geometry", "Topology"), Above: "Minh, December 28 to January 3", Title: "5 days, 12\u00a0sections", Under: "Linear Algebra, Real Analysis", Tiles: []int{1, 1, 0, 1, 1, 1, 0}, Site: "learn3"},
	"section":  {Look: cover.Of("School", "Fractions"), Above: "Fractions", Title: "1.2 Two lines", Site: "learn3"},
	"maths":    {Look: cover.Of("Number theory", "Number Theory"), Above: "Thu understood", Title: "∑_(i=1)^n xᵢ² ≤ ‖x‖², and ker T = {0} ⟺ T is injective on ℝⁿ.", Under: "3.1 Norms", Site: "learn3"},
	"words":    {Look: cover.Of("Foundations", "Set theory"), Above: "Nguyễn Thị Hằng đã hiểu", Title: "Hạng của ma trận đếm những gì còn lại. Hai ánh xạ cùng hạng chỉ khác nhau ở cách chọn cơ sở.", Under: "6.5 Đổi cơ sở", Tiles: []int{1, 1, 0}, Facts: "Ở Việt Nam, ngày 1 tháng 1", Site: "Học toán"},
	"long":     {Look: cover.Of("Discrete", "Graph theory"), Above: strings.Repeat("A long name ", 20), Title: strings.Repeat("Many words that say very little about the thing. ", 30), Under: strings.Repeat("under ", 50), Tiles: make([]int, 60), Facts: strings.Repeat("facts ", 50), Site: strings.Repeat("site ", 20)},
	"one":      {Look: cover.Of("Probability", "Chance"), Title: strings.Repeat("Donaudampfschiff", 12), Site: "learn3"},
	"none":     {Look: cover.Of("Computation", "Algorithms")},
}

// TestPNG draws each card in each format. With LEARN3_PICTURES, the pictures go into this folder, so a person can look at them.
func TestPNG(t *testing.T) {
	folder := os.Getenv("LEARN3_PICTURES")
	for name, c := range cards {
		for _, f := range poster.Formats() {
			b, err := c.PNG(f)
			if err != nil {
				t.Fatalf("%s %s: %v", name, f, err)
			}
			if len(b) > 300_000 {
				t.Errorf("%s %s has %d bytes", name, f, len(b))
			}
			p, err := png.DecodeConfig(bytes.NewReader(b))
			if w, h := f.Size(); err != nil || p.Width != w || p.Height != h {
				t.Errorf("%s %s: %d by %d, %v", name, f, p.Width, p.Height, err)
			}
			if folder != "" {
				if err := os.WriteFile(filepath.Join(folder, name+"-"+string(f)+".png"), b, 0o600); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

// All figures of the covers are small enough in a picture.
func TestFigures(t *testing.T) {
	for _, figure := range cover.Figures() {
		b, err := poster.Card{Look: cover.Look{Subject: "algebra", Figure: figure, Seed: 7}, Title: figure, Site: "learn3"}.PNG(poster.Wide)
		if err != nil || len(b) > 200_000 {
			t.Errorf("%s has %d bytes, %v", figure, len(b), err)
		}
	}
	for _, c := range []poster.Card{{}, {Look: cover.Look{Subject: "algebra", Figure: "cat"}}} {
		if _, err := c.PNG(poster.Wide); err == nil {
			t.Errorf("there is a picture for %+v", c.Look)
		}
	}
	if _, err := cards["section"].PNG("round"); err == nil {
		t.Error("there is a round picture")
	}
}

func TestHash(t *testing.T) {
	a, b := cards["section"], cards["section"]
	if b.Title += "."; a.Hash() == b.Hash() || a.Hash() != cards["section"].Hash() {
		t.Error("the name of a picture does not follow from its words")
	}
}

func TestCan(t *testing.T) {
	for text, want := range map[string]bool{"Hạng của ma trận": true, "ker T = {0}, x ∈ ℝⁿ, 𝑓 ⟺ ∅": true, "الرياضيات": false, "a 😀": false, "Ha\u0323ng": true} {
		if poster.Can(text) != want {
			t.Errorf("Can(%q) is %v", text, !want)
		}
	}
}

func BenchmarkPNG(b *testing.B) {
	for b.Loop() {
		if _, err := cards["sentence"].PNG(poster.Wide); err != nil {
			b.Fatal(err)
		}
	}
}
