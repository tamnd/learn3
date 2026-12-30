package arch

import (
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// ownRule finds the rule that a style sheet has for a class alone, as ".card {".
var ownRule = regexp.MustCompile(`(?m)^\.[a-z-]+ \{`)

// TestStyleNames finds a class name that has two meanings. The style sheet of the shell is on each page, so a second rule for the same class changes things on pages that its author did not think of.
func TestStyleNames(t *testing.T) {
	const shell = "../ui/assets/learn3.css"
	rules := func(file string) []string {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		return ownRule.FindAllString(string(b), -1)
	}
	common := map[string]bool{}
	for _, r := range rules(shell) {
		if common[r] {
			t.Errorf("%s has two rules %s }", shell, r)
		}
		common[r] = true
	}
	files, err := filepath.Glob("../*/*/assets/*.css")
	if err != nil {
		t.Fatal(err)
	}
	if len(common) == 0 || len(files) == 0 {
		t.Fatal("there are no style sheets")
	}
	for _, file := range files {
		for _, r := range rules(file) {
			if common[r] {
				t.Errorf("%s has a rule %s }, and the style sheet of the shell has one too", file, r)
			}
		}
	}
}

// styles returns the text of each style sheet without its comments. The sheet of the formulas is made by another program, so it is not here.
func styles(t *testing.T) map[string]string {
	t.Helper()
	files, err := filepath.Glob("../*/*/assets/*.css")
	if err != nil {
		t.Fatal(err)
	}
	more, err := filepath.Glob("../ui/assets/*.css")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, file := range append(files, more...) {
		if filepath.Base(file) == "math.css" {
			continue
		}
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		out[file] = regexp.MustCompile(`(?s)/\*.*?\*/`).ReplaceAllString(string(b), "")
	}
	if len(out) < 5 {
		t.Fatalf("there are only %d style sheets", len(out))
	}
	return out
}

// TestStyleIsQuiet holds the rules of the design: no line around a thing or below it, no shadow on a thing that does not float, no gradient, and no colour outside the variables.
func TestStyleIsQuiet(t *testing.T) {
	line := regexp.MustCompile(`^border(-(top|right|bottom|left|block|inline|block-start|block-end|inline-start|inline-end))?(-(width|style|color))?$`)
	colour := regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b|\b(rgb|hsl|oklch|lab)a?\(`)
	for file, css := range styles(t) {
		// A person can ask the system for more contrast. Then a line is the thing that shows where a button is.
		if i := strings.Index(css, "@media (prefers-contrast: more), (forced-colors: active)"); i >= 0 {
			end := strings.Index(css[i:], "\n}")
			css = css[:i] + css[i+end:]
		}
		for _, d := range regexp.MustCompile(`([a-z-]+): ([^;{}]+);`).FindAllStringSubmatch(css, -1) {
			name, value := d[1], d[2]
			switch {
			case line.MatchString(name) && value != "0" && value != "none":
				t.Errorf("%s draws a line with %s", file, d[0])
			case name == "box-shadow" && value != "none" && value != "var(--float)":
				t.Errorf("%s has a shadow for a thing that does not float: %s", file, d[0])
			case strings.Contains(value, "gradient(") || name == "backdrop-filter":
				t.Errorf("%s has an effect that the design does not have: %s", file, d[0])
			case !strings.HasPrefix(name, "--") && colour.MatchString(value) && value != "#ffffff":
				t.Errorf("%s has a colour without a name: %s", file, d[0])
			}
		}
	}
}

// TestStyleSize keeps the style small. A page has the sheet of the shell and one or two sheets of its feature.
func TestStyleSize(t *testing.T) {
	for file, css := range styles(t) {
		limit := 8 << 10
		if strings.HasSuffix(file, "learn3.css") {
			limit = 42 << 10
		}
		if len(css) > limit {
			t.Errorf("%s has %d bytes without its comments, more than %d", file, len(css), limit)
		}
	}
}

// TestContrast calculates the contrast of the colours that stand on each other, in the light and in the dark theme. Words need 4.5 and marks need 3, as WCAG 2.2 AA says.
func TestContrast(t *testing.T) {
	b, err := os.ReadFile("../ui/assets/learn3.css")
	if err != nil {
		t.Fatal(err)
	}
	theme := func(start string) map[string]string {
		_, rule, ok := strings.Cut(string(b), start)
		if !ok {
			t.Fatalf("there is no rule %s", start)
		}
		rule, _, _ = strings.Cut(rule, "}")
		vars := map[string]string{}
		for _, m := range regexp.MustCompile(`--([a-z0-9-]+): (#[0-9a-f]{6});`).FindAllStringSubmatch(rule, -1) {
			vars[m[1]] = m[2]
		}
		return vars
	}
	light, dark, auto := theme(":root {"), theme(`:root[data-theme="dark"] {`), theme(`:root[data-theme="auto"] {`)
	if len(dark) < 10 || !maps.Equal(dark, auto) {
		t.Errorf("the dark colours are not the same for a person who chose them and for a person whose system has them:\n%v\n%v", dark, auto)
	}
	all := maps.Clone(light)
	maps.Copy(all, dark)
	light["white"], all["white"] = "#ffffff", "#ffffff"
	pairs := []struct {
		on   string
		text []string
		min  float64
	}{
		{"page", []string{"ink", "ink-2", "accent", "bad"}, 4.5},
		{"paper", []string{"ink", "ink-2", "accent", "bad"}, 4.5},
		{"raised", []string{"ink", "ink-2", "accent", "bad"}, 4.5},
		{"fill", []string{"ink", "ink-2", "accent", "bad"}, 4.5},
		{"fill-2", []string{"ink", "ink-2"}, 4.5},
		{"strong", []string{"on-strong"}, 4.5},
		{"strong-2", []string{"on-strong"}, 4.5},
		{"foundations", []string{"white"}, 4.5},
		{"algebra", []string{"white"}, 4.5},
		{"analysis", []string{"white"}, 4.5},
		{"geometry", []string{"white"}, 4.5},
		{"number", []string{"white"}, 4.5},
		{"discrete", []string{"white"}, 4.5},
		{"probability", []string{"white"}, 4.5},
		{"computation", []string{"white"}, 4.5},
		{"paper", []string{"does", "knows"}, 3},
	}
	for name, vars := range map[string]map[string]string{"light": light, "dark": all} {
		for _, p := range pairs {
			for _, text := range p.text {
				if vars[text] == "" || vars[p.on] == "" {
					t.Fatalf("the theme %s has no colour --%s or --%s", name, text, p.on)
				}
				if got := contrast(t, vars[text], vars[p.on]); got < p.min {
					t.Errorf("%s: --%s on --%s has the contrast %.2f, less than %.1f", name, text, p.on, got, p.min)
				}
			}
		}
	}
}

// contrast is the number of WCAG for two colours as #rrggbb.
func contrast(t *testing.T, a, b string) float64 {
	t.Helper()
	light := func(c string) float64 {
		n, err := strconv.ParseUint(c[1:], 16, 32)
		if err != nil {
			t.Fatal(err)
		}
		sum := 0.0
		for i, weight := range []float64{.0722, .7152, .2126} {
			v := float64(n>>(8*i)&0xff) / 255
			if v <= .04045 {
				v /= 12.92
			} else {
				v = math.Pow((v+.055)/1.055, 2.4)
			}
			sum += weight * v
		}
		return sum
	}
	x, y := light(a), light(b)
	return (max(x, y) + .05) / (min(x, y) + .05)
}
