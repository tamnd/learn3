package pack_test

import (
	"archive/zip"
	"context"
	"errors"
	"html"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/tamnd/learn3/library/pack"
)

const small = "testdata/small"

// files returns the small pack in memory, so that a test can break it.
func files(t *testing.T) fstest.MapFS {
	t.Helper()
	m := fstest.MapFS{}
	err := fs.WalkDir(os.DirFS(small), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(filepath.Join(small, name))
		m[name] = &fstest.MapFile{Data: b}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func problems(t *testing.T, p *pack.Pack) []string {
	t.Helper()
	list, err := p.Check(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, x := range list {
		out = append(out, x.String())
	}
	return out
}

func TestTheSmallPack(t *testing.T) {
	name := filepath.Join(t.TempDir(), "small.pack")
	f, err := os.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	if err := errors.Join(z.AddFS(os.DirFS(small)), z.Close(), f.Close()); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{small, name} {
		p, err := pack.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		if got := problems(t, p); len(got) > 0 {
			t.Errorf("%s has problems:\n%s", name, strings.Join(got, "\n"))
		}
		text, err := p.Answer("en", "exr:meet", pack.Hint)
		if err != nil || !strings.Contains(text, "Solve the second equation") {
			t.Errorf("the hint is %q, %v", text, err)
		}
		if _, err := p.Section("vi", "L1/01-lines/exercises"); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("a section without a translation gives %v", err)
		}
		if _, err := p.Section("en", "../../pack"); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("a path out of the pack gives %v", err)
		}
		if _, err := p.Picture("pack.json"); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("a file that is no picture gives %v", err)
		}
		var paths []string
		for v, s := range p.Sections {
			paths = append(paths, v.Code+" "+s.Path)
		}
		if len(paths) != 6 || paths[1] != "L1 L1/01-lines" {
			t.Errorf("the sections are %q", paths)
		}
		if got := p.Volumes[0].Title.In("fr", p.Source()); got != "Lines in the plane" {
			t.Errorf("the title in a language without a text is %q", got)
		}
		if err := p.Close(); err != nil {
			t.Error(err)
		}
	}
}

func TestMistakes(t *testing.T) {
	const eq = "sections/en/L1/01-lines/01-equations.html"
	for _, c := range []struct{ name, file, old, new, want string }{
		{"counts", "pack.json", `"items": 7`, `"items": 8`, "pack.json: the counts are"},
		{"edition", "pack.json", `"2026.12.27"`, `"next"`, `the edition "next" is not a number`},
		{"language", "pack.json", `["en", "vi"]`, `["en", "Vietnamese!"]`, `"Vietnamese!" is not the name of a language`},
		{"kind", "pack.json", `"is": "box"`, `"is": "thing"`, `the kind "proof" is "thing"`},
		{"license", "pack.json", `"the learn3 authors"`, `""`, "the license needs a name and a holder"},
		{"path", "volumes.json", `"L1/01-lines/works"`, `"L2/01-lines/works"`, `the section "L2/01-lines/works" has a wrong path`},
		{"page", "volumes.json", `"kind": "works"`, `"kind": "page"`, `has the kind "page"`},
		{"needs", "volumes.json", `"needs": []`, `"needs": ["Z9"]`, "volumes.json: warning: the volume L1 needs Z9"},
		{"shelf", "shelves.json", `["L1"]`, `[]`, "the volume L1 is on no shelf"},
		{"cycle", "concepts.json", `"needs": []`, `"needs": ["determinant"]`, "these concepts need each other: line, determinant, line"},
		{"home", "concepts.json", `"home": ""`, `"home": "L1/02"`, `the home "L1/02" of plane is not in the pack`},
		{"label", "items.json", `"label": "eq:line"`, `"label": "def:line"`, `the label "def:line" has a wrong form or is there two times`},
		{"exercise", "items.json", `"label": "exr:meet"`, `"label": "thm:meet"`, `thm:meet has a label that does not go with the kind "exercise"`},
		{"uses", "items.json", `"concept:determinant"`, `"concept:rank"`, `uses "concept:rank", which is not in the pack`},
		{"answer", "items.json", `["answer"]`, `["answer", "hint"]`, "answers/en/chk/parallel.hint.html: this file is not in the pack"},
		{"no answer", "items.json", `["answer"]`, `[]`, "answers/en/chk/parallel.answer.html: no table names this file"},
		{"place of an item", "items.json", `"section": "L1/01-lines/01-equations", "title"`, `"section": "L1/01-lines/works", "title"`, "sections/en/L1/01-lines/works.html: the item def:line is not in this section"},
		{"old name", "redirects.json", `"thm:lines-meet"`, `"def:line"`, `"def:line" goes to "thm:one-point"`},
		{"lean", "lean.json", `"stated"`, `"maybe"`, `the wrong state "maybe"`},
		{"symbol", "notation.json", `"concept": "determinant"`, `"concept": "rank"`, `has the concept "rank"`},
		{"new id", eq, `id="three-forms"`, `id="thm:other"`, `items.json has no item "thm:other"`},
		{"dead link", eq, `"/L1/01-lines/works#euclid"`, `"/L1/01-lines/works#gauss"`, eq + `:15: the link "/L1/01-lines/works#gauss" leads to nothing`},
		{"dead label", eq, `href="eq:line"`, `href="eq:lines"`, `the link "eq:lines" leads to nothing`},
		{"dead place", "sections/en/L1/01-lines/02-two-lines.html", `href="#program"`, `href="#programs"`, `the link "#programs" leads to no place`},
		{"formula", eq, `\tfrac{y}{2}`, `\tfrac{y`, eq + ": warning: the formula"},
		{"block", eq, `data-kind="definition"`, `data-kind="law"`, eq + `:2: pack.json has no kind "law"`},
		{"translation", "sections/vi/L1/01-lines/01-equations.html", `id="def:line"`, ``, "01-equations.html: warning: the translation has no item def:line"},
		{"tag", eq, `<strong>line</strong>`, `<script>line</script>`, eq + ":3: the tag <script> is not allowed"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := files(t)
			old := string(m[c.file].Data)
			if !strings.Contains(old, c.old) {
				t.Fatalf("%s has no %s", c.file, c.old)
			}
			m[c.file].Data = []byte(strings.Replace(old, c.old, c.new, 1))
			p, err := pack.Read(m)
			if err != nil {
				t.Fatal(err)
			}
			got := problems(t, p)
			if !slices.ContainsFunc(got, func(s string) bool { return strings.Contains(s, c.want) }) {
				t.Errorf("there is no problem %q in:\n%s", c.want, strings.Join(got, "\n"))
			}
		})
	}
}

func TestFiguresWithMistakes(t *testing.T) {
	const ns = `xmlns="http://www.w3.org/2000/svg"`
	for _, c := range []struct{ data, want string }{
		{`<svg ` + ns + `><script>x</script></svg>`, "cannot have <script>"},
		{`<svg ` + ns + ` onload="x()"/>`, `cannot have onload="x()"`},
		{`<svg ` + ns + `><image href="https://example.org/a.png"/></svg>`, `cannot have href="https://example.org/a.png"`},
		{`<svg ` + ns + `><a xmlns:x="http://www.w3.org/1999/xlink" x:href="javascript:x()"/></svg>`, `cannot have href="javascript:x()"`},
		{`<svg ` + ns + `><style>@import "a.css";</style></svg>`, "cannot load a file"},
		{`<svg ` + ns + `><rect fill="url( 'https://example.org/a')"/></svg>`, "cannot have fill="},
		{`<svg ` + ns + `><foreignObject/></svg>`, "cannot have <foreignObject>"},
		{`<!DOCTYPE svg [<!ENTITY a "b">]><svg ` + ns + `/>`, "entities"},
		{`<html/>`, "this is not an SVG"},
		{`<svg ` + ns + `>`, "this is not an SVG"},
		{``, "this is not an SVG"},
		{`<svg ` + ns + `><rect fill="url(#a)"/></svg>`, "the name must start with"},
	} {
		m := files(t)
		m["figures/0123456789abcdef.svg"] = &fstest.MapFile{Data: []byte(c.data)}
		p, err := pack.Read(m)
		if err != nil {
			t.Fatal(err)
		}
		got := problems(t, p)
		if !slices.ContainsFunc(got, func(s string) bool { return strings.Contains(s, c.want) }) {
			t.Errorf("%s: there is no problem %q in %q", c.data, c.want, got)
		}
	}
}

func TestReadStops(t *testing.T) {
	for _, c := range []struct{ file, data, want string }{
		{"pack.json", `{"format": 2, "title": 5}`, "pack.json"},
		{"pack.json", `{"format": 2}`, "this pack has the format 2"},
		{"items.json", `{`, "items.json"},
	} {
		m := files(t)
		m[c.file].Data = []byte(c.data)
		if _, err := pack.Read(m); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s gives %v", c.data, err)
		}
	}
	m := files(t)
	delete(m, "items.json")
	if _, err := pack.Read(m); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a pack without a table gives %v", err)
	}
	p, err := pack.Read(files(t))
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if _, err := p.Check(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("a check that has to stop gives %v", err)
	}
}

func TestScan(t *testing.T) {
	for _, c := range []struct{ src, out, fault string }{
		{`<p>a &amp; b<br>c</p>`, `<p>a &amp; b<br>c</p>`, ""},
		{`<l3-math display id="eq:a">x &lt; y</l3-math>`, `[display id=eq:a x < y]`, ""},
		{`<l3-math display id="eq:a" data-number="5.3">x</l3-math>`, `[display id=eq:a data-number=5.3 x]`, ""},
		{`<l3-math display data-number="5 3">x</l3-math>`, `[display x]`, `data-number="5 3" of <l3-math> has a wrong value`},
		{`<div class="line" data-number="4" data-depth="1">a</div>`, `<div class=line data-number=4 data-depth=1>a</div>`, ""},
		{`<p onclick="x()">a</p>`, `<p>a</p>`, `onclick="x()" of <p> is not allowed`},
		{`<p>a<script>alert(1)</script></p>`, `<p>aalert(1)</p>`, "the tag <script> is not allowed"},
		{`<iframe><p>a</p></iframe>`, `&lt;p&gt;a&lt;/p&gt;`, "the tag <iframe> is not allowed"},
		{`<p>a<div>b</div></p>`, `<p>ab</p>`, "<div> cannot be in <p>"},
		{`<p>a`, `<p>a</p>`, "<p> has no end"},
		{`<p><em>a</p>`, `<p><em>a</em></p>`, "<em> has no end before </p>"},
		{`a</p>`, `a`, "</p> has no start"},
		{`<ul>a<li>b</li></ul>`, `<ul><li>b</li></ul>`, "<ul> has text outside"},
		{`<li>b</li>`, `b`, "<li> cannot be in <the text>"},
		{`<table><tbody><tr><p>b</p></tr></tbody></table>`, `<table><tbody><tr></tr></tbody></table>`, "<p> cannot be in <tr>"},
		{`<a href="javascript:x">b</a>`, `b`, `href="javascript:x" of <a> has a wrong value`},
		{`<a href="//example.org">b</a>`, `b`, "has a wrong value"},
		{`<a href="thm:a">b<a href="thm:c">d</a></a>`, `<a href=thm:a>bd</a>`, "<a> cannot be in <a>"},
		{`<img src="https://example.org/a.png" alt="a">`, ``, "has a wrong value"},
		{`<img src="figures/0123456789abcdef.png">`, ``, "<img> has no alt"},
		{`<p id="a">b</p><p id="a">c</p>`, `<p id=a>b</p><p>c</p>`, `id="a" of <p> is there two times`},
		{`<p class="red">b</p>`, `<p>b</p>`, `class="red" of <p> has a wrong value`},
		{`<br/>`, ``, "write <br> without the slash"},
		{`a<!-- b -->`, `a`, "a comment"},
		{`<l3-math>a<b>c</b></l3-math>`, `[ac]`, "a formula has <b> in it"},
		{`<l3-math> </l3-math>`, ``, "a formula is empty"},
		{`<l3-math>a`, `[a]`, "a formula has no end"},
	} {
		var out strings.Builder
		faults := pack.Scan(c.src, func(t pack.Token) { write(&out, t) })
		if out.String() != c.out {
			t.Errorf("%s gives %s, not %s", c.src, &out, c.out)
		}
		if c.fault == "" && len(faults) > 0 || c.fault != "" && !slices.ContainsFunc(faults, func(f pack.Fault) bool { return strings.Contains(f.Text, c.fault) }) {
			t.Errorf("%s: the faults are %v, not %q", c.src, faults, c.fault)
		}
	}
}

func write(out *strings.Builder, t pack.Token) {
	switch t.Type {
	case pack.Chars:
		out.WriteString(html.EscapeString(t.Text))
	case pack.End:
		out.WriteString("</" + t.Tag + ">")
	case pack.Start, pack.Formula:
		var list []string
		if t.Tag != "" {
			list = append(list, t.Tag)
		}
		for _, a := range t.Attr {
			list = append(list, strings.TrimSuffix(a.Name+"="+a.Value, "="))
		}
		if t.Type == pack.Formula {
			out.WriteString("[" + strings.Join(append(list, t.Text), " ") + "]")
			return
		}
		out.WriteString("<" + strings.Join(list, " ") + ">")
	}
}

// FuzzScan tests that the text from the tokens has no fault of its own, and that nothing in it is outside the rules.
func FuzzScan(f *testing.F) {
	f.Add(`<p>a<l3-math display>x &lt; y</l3-math><a href="thm:a">b</a></p>`)
	f.Add(`<table><tr><td>a<script><!--</td></table>`)
	f.Add(`<div><ul><li><p>a</div>b</ul>`)
	f.Fuzz(func(t *testing.T, src string) {
		depth := 0
		pack.Scan(src, func(k pack.Token) {
			switch {
			case k.Type == pack.Start && k.Tag != "br" && k.Tag != "img":
				depth++
			case k.Type == pack.End:
				depth--
			}
			if depth < 0 {
				t.Fatalf("%q has an end without a start", src)
			}
		})
		if depth != 0 {
			t.Fatalf("%q leaves %d tags open", src, depth)
		}
	})
}
