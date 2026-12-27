package pack

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/text/language"

	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/doc/mathml"
	"github.com/tamnd/learn3/ref"
)

// Problem is something in a pack that is not right. A pack with a warning still works.
type Problem struct {
	File    string
	Line    int // zero when there is no line
	Text    string
	Warning bool
}

func (p Problem) String() string {
	s := p.File
	if p.Line > 0 {
		s += ":" + strconv.Itoa(p.Line)
	}
	if p.Warning {
		s += ": warning"
	}
	return s + ": " + p.Text
}

var (
	slugForm    = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
	pathForm    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*(?:/[A-Za-z0-9][A-Za-z0-9_-]*)+$`)
	codeForm    = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]{0,9}$`)
	editionForm = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+)*$`)
	kindsOfPage = "opening section notes summary exercises works front back"
)

func label(s string) bool {
	_, ok := doc.Label(s, "x")
	return ok && !strings.Contains(s, "/")
}

type checker struct {
	*Pack
	source   string
	paths    map[string]*Section
	labels   map[string]string // the kind of each item, and "section" for a section
	concepts map[string]*Concept
	volumes  map[string]bool
	files    map[string]bool // the files that the tables name

	mu       sync.Mutex
	problems []Problem
	ids      map[string]map[string]bool // the ids of each section in the source language
	links    []link
	tex      map[string]string // each formula with the first file that has it
	figures  map[string]bool
}

type link struct {
	from Problem // the place
	href string
}

func (c *checker) add(p Problem) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.problems = append(c.problems, p)
}

func (c *checker) bad(file, format string, args ...any) {
	c.add(Problem{File: file, Text: fmt.Sprintf(format, args...)})
}

func (c *checker) warn(file, format string, args ...any) {
	c.add(Problem{File: file, Text: fmt.Sprintf(format, args...), Warning: true})
}

// Check tests the tables, all texts, all figures and all formulas. It uses all processors, and a large pack needs some minutes. The error is only for a file that cannot be read or a context that ends.
func (p *Pack) Check(ctx context.Context) ([]Problem, error) { return p.check(ctx, true) }

// CheckTexts is Check without the formulas. A formula with an error is only a warning, so a program can install a pack without problems from CheckTexts.
func (p *Pack) CheckTexts(ctx context.Context) ([]Problem, error) { return p.check(ctx, false) }

func (p *Pack) check(ctx context.Context, formulas bool) ([]Problem, error) {
	c := &checker{
		Pack: p, source: p.Source(),
		paths: map[string]*Section{}, labels: map[string]string{}, concepts: map[string]*Concept{}, volumes: map[string]bool{}, files: map[string]bool{},
		ids: map[string]map[string]bool{}, tex: map[string]string{}, figures: map[string]bool{},
	}
	for _, name := range []string{"pack.json", "shelves.json", "volumes.json", "concepts.json", "items.json", "notation.json", "lean.json", "redirects.json"} {
		c.files[name] = true
	}
	c.checkInfo()
	c.checkVolumes()
	c.checkItems()
	c.checkConcepts()
	c.checkRest()
	if err := c.checkFiles(ctx); err != nil {
		return nil, err
	}
	c.checkLinks()
	c.checkCounts()
	if formulas {
		if err := c.checkFormulas(ctx); err != nil {
			return nil, err
		}
	}
	slices.SortStableFunc(c.problems, func(a, b Problem) int {
		return cmp.Or(cmp.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line))
	})
	return c.problems, nil
}

// text tests a text in more than one language.
func (c *checker) text(file, what string, t Text) {
	if strings.TrimSpace(t[c.source]) == "" {
		c.bad(file, "%s has no text in %q", what, c.source)
	}
	c.langs(file, what, maps.Keys(t))
}

func (c *checker) langs(file, what string, langs func(func(string) bool)) {
	for l := range langs {
		if !slices.Contains(c.Info.Languages, l) {
			c.bad(file, "%s has the language %q, which is not in the list of pack.json", what, l)
		}
	}
}

func (c *checker) checkInfo() {
	const file = "pack.json"
	i := c.Info
	if !slugForm.MatchString(i.Subject) {
		c.bad(file, "the subject %q is not a word in small letters", i.Subject)
	}
	if !editionForm.MatchString(i.Edition) {
		c.bad(file, "the edition %q is not a number as 2026.12.27", i.Edition)
	}
	if len(i.Languages) == 0 {
		c.bad(file, "there is no language")
	}
	seen := map[string]bool{}
	for _, l := range i.Languages {
		if t, err := language.Parse(l); err != nil || t.String() != l {
			c.bad(file, "%q is not the name of a language, as en or zh-CN", l)
		}
		if seen[l] {
			c.bad(file, "the language %q is there two times", l)
		}
		seen[l] = true
	}
	c.text(file, "the title", i.Title)
	if i.License.Name == "" || i.License.Holder == "" {
		c.bad(file, "the license needs a name and a holder")
	}
	for _, u := range []string{i.License.URL, i.Source.URL, i.Lean.URL} {
		if t, _, ok := Link(u); u != "" && (!ok || t != ToSite) {
			c.bad(file, "%q is not a web address", u)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(i.Kinds)) {
		k := i.Kinds[name]
		if !kindForm.MatchString(name) || name == Equation || name == Figure {
			c.bad(file, "%q cannot be the name of a kind", name)
		}
		if k.Is != Statement && k.Is != Exercise && k.Is != Box {
			c.bad(file, "the kind %q is %q, and it must be statement, exercise or box", name, k.Is)
		}
		c.text(file, "the kind "+strconv.Quote(name), k.Name)
	}
}

func (c *checker) checkVolumes() {
	const file = "volumes.json"
	for _, v := range c.Volumes {
		if !codeForm.MatchString(v.Code) || c.volumes[v.Code] {
			c.bad(file, "the code %q of a volume has a wrong form or is there two times", v.Code)
		}
		c.volumes[v.Code] = true
		c.text(file, "the volume "+v.Code, v.Title)
		for _, ch := range v.Chapters {
			c.text(file, "the chapter "+strconv.Quote(ch.Number)+" of "+v.Code, ch.Title)
			if len(ch.Sections) == 0 {
				c.bad(file, "the chapter %q of %s has no section", ch.Number, v.Code)
			}
		}
	}
	for v, s := range c.Sections {
		what := "the section " + strconv.Quote(s.Path)
		if !pathForm.MatchString(s.Path) || !strings.HasPrefix(s.Path, v.Code+"/") {
			c.bad(file, "%s has a wrong path, because it is in the volume %s", what, v.Code)
			continue
		}
		if c.paths[s.Path] != nil {
			c.bad(file, "%s is there two times", what)
			continue
		}
		c.paths[s.Path] = s
		c.files[SectionFile(c.source, s.Path)] = true
		c.text(file, what, s.Title)
		if !word(kindsOfPage, s.Kind) {
			c.bad(file, "%s has the kind %q, which is none of %s", what, s.Kind, kindsOfPage)
		}
		c.langs(file, what, maps.Keys(s.State))
		for l, state := range s.State {
			if state != Draft && state != Reviewed || l == c.source {
				c.bad(file, "%s has the state %q in %q", what, state, l)
			}
			c.files[SectionFile(l, s.Path)] = true
		}
		if s.Label != "" {
			if !strings.HasPrefix(s.Label, "sec:") || !label(s.Label) || c.labels[s.Label] != "" {
				c.bad(file, "%s has the label %q, which has a wrong form or is there two times", what, s.Label)
			}
			c.labels[s.Label] = "section"
		}
	}
	for _, v := range c.Volumes {
		for _, n := range v.Needs {
			if !c.volumes[n] {
				c.warn(file, "the volume %s needs %s, which is not in the pack", v.Code, n)
			}
		}
	}
	onShelf := map[string]bool{}
	for _, s := range c.Shelves {
		c.text("shelves.json", "the shelf "+s.Code, s.Title)
		for _, v := range s.Volumes {
			if !c.volumes[v] || onShelf[v] {
				c.bad("shelves.json", "the shelf %s has the volume %q, which is not in the pack or is on a shelf already", s.Code, v)
			}
			onShelf[v] = true
		}
	}
	for _, v := range c.Volumes {
		if !onShelf[v.Code] {
			c.bad("shelves.json", "the volume %s is on no shelf", v.Code)
		}
	}
}

func (c *checker) checkItems() {
	const file = "items.json"
	for _, i := range c.Items {
		if !label(i.Label) || strings.HasPrefix(i.Label, "sec:") || c.labels[i.Label] != "" {
			c.bad(file, "the label %q has a wrong form or is there two times", i.Label)
			continue
		}
		c.labels[i.Label] = cmp.Or(i.Kind, "?")
		is := c.Info.Kinds[i.Kind].Is
		if i.Kind != Equation && i.Kind != Figure && is != Statement && is != Exercise {
			c.bad(file, "%s has the kind %q, and pack.json has no such kind with labels", i.Label, i.Kind)
		}
		if r, _ := doc.Label(i.Label, "x"); (is == Exercise) != (r.Kind == ref.Exercise) {
			c.bad(file, "%s has a label that does not go with the kind %q", i.Label, i.Kind)
		}
		if c.paths[i.Section] == nil {
			c.bad(file, "%s is in the section %q, which is not in the pack", i.Label, i.Section)
		}
		if len(i.Title) > 0 {
			c.text(file, "the title of "+i.Label, i.Title)
		}
		if i.Level < 0 || i.Level > 4 || i.Level > 0 && is != Exercise {
			c.bad(file, "%s has the level %d", i.Label, i.Level)
		}
		for n, a := range i.Answers {
			if a != Hint && a != Solution && a != Answer || is != Exercise || slices.Contains(i.Answers[:n], a) {
				c.bad(file, "%s cannot have the answer %q", i.Label, a)
			}
			c.files[AnswerFile(c.source, i.Label, a)] = true
		}
	}
}

func (c *checker) checkConcepts() {
	const file = "concepts.json"
	for i := range c.Concepts {
		x := &c.Concepts[i]
		if !slugForm.MatchString(x.ID) || c.concepts[x.ID] != nil {
			c.bad(file, "the id %q has a wrong form or is there two times", x.ID)
			continue
		}
		c.concepts[x.ID] = x
		c.text(file, "the concept "+x.ID, x.Term)
		c.langs(file, "the concept "+x.ID, maps.Keys(x.Forms))
		if x.Home != "" && c.paths[x.Home] == nil {
			c.bad(file, "the home %q of %s is not in the pack", x.Home, x.ID)
		}
		if x.FirstMet != "" && !c.volumes[x.FirstMet] && c.paths[x.FirstMet] == nil {
			c.warn(file, "the reader meets %s first in %q, which is not in the pack", x.ID, x.FirstMet)
		}
	}
	for _, x := range c.Concepts {
		for _, n := range x.Needs {
			if c.concepts[n] == nil {
				c.bad(file, "%s needs %q, which is no concept", x.ID, n)
			}
		}
	}
	if loop := c.cycle(); loop != nil {
		c.bad(file, "these concepts need each other: %s", strings.Join(loop, ", "))
	}
	for _, i := range c.Items {
		for _, n := range i.Concepts {
			if c.concepts[n] == nil {
				c.bad("items.json", "%s trains %q, which is no concept", i.Label, n)
			}
		}
		for _, u := range i.Uses {
			t, to, ok := Link(u)
			if !ok || t == ToConcept && c.concepts[to] == nil || t == ToLabel && c.labels[to] == "" || t != ToConcept && t != ToLabel {
				c.bad("items.json", "%s uses %q, which is not in the pack", i.Label, u)
			}
		}
	}
}

// cycle returns concepts that need each other in a circle. The first one is also the last one.
func (c *checker) cycle() []string {
	const inWork, done = 1, 2
	state := map[string]int{}
	var way []string
	var visit func(id string) []string
	visit = func(id string) []string {
		switch state[id] {
		case done:
			return nil
		case inWork:
			return append(slices.Clone(way[slices.Index(way, id):]), id)
		}
		state[id] = inWork
		way = append(way, id)
		if x := c.concepts[id]; x != nil {
			for _, n := range x.Needs {
				if loop := visit(n); loop != nil {
					return loop
				}
			}
		}
		way = way[:len(way)-1]
		state[id] = done
		return nil
	}
	for _, x := range c.Concepts {
		if loop := visit(x.ID); loop != nil {
			return loop
		}
	}
	return nil
}

// checkRest tests the notation, the Lean table and the old names.
func (c *checker) checkRest() {
	for _, s := range c.Symbols {
		c.text("notation.json", "the symbol "+s.Latex, s.Meaning)
		if s.Concept != "" && c.concepts[s.Concept] == nil {
			c.bad("notation.json", "the symbol %s has the concept %q, which is not in the pack", s.Latex, s.Concept)
		}
	}
	for _, l := range c.Lean {
		if k := c.labels[l.Label]; k == "" || k == "section" {
			c.bad("lean.json", "%s has the label %q, which is no item", l.Name, l.Label)
		}
		if l.Name == "" || l.State != Complete && l.State != Gap && l.State != Stated {
			c.bad("lean.json", "the entry for %s has no name or the wrong state %q", l.Label, l.State)
		}
	}
	const file = "redirects.json"
	c.moved(file, c.Moved.Labels, func(s string) bool { return c.labels[s] != "" })
	c.moved(file, c.Moved.Sections, func(s string) bool { return c.paths[s] != nil })
	c.moved(file, c.Moved.Concepts, func(s string) bool { return c.concepts[s] != nil })
}

func (c *checker) moved(file string, names map[string]string, there func(string) bool) {
	for _, from := range slices.Sorted(maps.Keys(names)) {
		if there(from) || !there(names[from]) {
			c.bad(file, "%q goes to %q, but the first must not be in the pack and the second must be", from, names[from])
		}
	}
}

func (c *checker) checkFiles(ctx context.Context) error {
	var names []string
	err := fs.WalkDir(c.Pack.files, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		names = append(names, name)
		return nil
	})
	if err != nil {
		return err
	}
	there := map[string]bool{}
	var work []func() error
	for _, name := range names {
		there[name] = true
		dir, rest, _ := strings.Cut(name, "/")
		lang, _, _ := strings.Cut(rest, "/")
		known := c.files[name]
		switch dir {
		case "sections":
			if known {
				work = append(work, func() error { return c.checkText(name, lang) })
			}
		case "answers":
			// An answer in another language has no entry in a table.
			known = known || slices.Contains(c.Info.Languages, lang) && c.files["answers/"+c.source+strings.TrimPrefix(rest, lang)]
			if known {
				work = append(work, func() error { return c.checkText(name, lang) })
			}
		case "figures":
			if known = figureName.MatchString(name); known {
				work = append(work, func() error { return c.checkFigure(name) })
			}
		}
		if !known {
			c.bad(name, "no table names this file")
		}
	}
	for _, name := range slices.Sorted(maps.Keys(c.files)) {
		if !there[name] && strings.Contains(name, "/") {
			c.bad(name, "this file is not in the pack")
		}
	}
	return parallel(ctx, len(work), func(i int) error { return work[i]() })
}

// parallel calls a function for each number with all processors, and returns the first error.
func parallel(ctx context.Context, n int, fn func(i int) error) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	next := make(chan int)
	var wg sync.WaitGroup
	for range runtime.GOMAXPROCS(0) {
		wg.Go(func() {
			for i := range next {
				if err := fn(i); err != nil {
					cancel(err)
				}
			}
		})
	}
	for i := range n {
		if ctx.Err() != nil {
			break
		}
		next <- i
	}
	close(next)
	wg.Wait()
	return context.Cause(ctx)
}

// checkText tests a section or an answer.
func (c *checker) checkText(name, lang string) error {
	b, err := c.read(name)
	if err != nil {
		return err
	}
	ids := map[string]bool{}
	var links []link
	formulas := map[string]bool{}
	pictures := map[string]bool{}
	faults := Scan(string(b), func(t Token) {
		if id, ok := t.Get("id"); ok {
			ids[id] = true
			if label(id) && c.labels[id] == "" {
				c.add(Problem{File: name, Line: t.Line, Text: fmt.Sprintf("items.json has no item %q", id)})
			}
		}
		switch {
		case t.Type == Formula:
			formulas[t.Text] = true
		case t.Tag == "a" && t.Type == Start:
			href, _ := t.Get("href")
			if kind, _, _ := Link(href); kind != ToSite {
				links = append(links, link{Problem{File: name, Line: t.Line}, href})
			}
		case t.Tag == "img" && t.Type == Start:
			src, _ := t.Get("src")
			pictures[src] = true
		case t.Type == Start:
			if kind, ok := t.Get("data-kind"); ok && kind != Figure && c.Info.Kinds[kind].Is == "" {
				c.add(Problem{File: name, Line: t.Line, Text: fmt.Sprintf("pack.json has no kind %q", kind)})
			}
		}
	})
	for _, f := range faults {
		c.add(Problem{File: name, Line: f.Line, Text: f.Text})
	}
	for _, l := range links {
		if kind, to, _ := Link(l.href); kind == ToPlace && !ids[to] {
			l.from.Text = fmt.Sprintf("the link %q leads to no place", l.href)
			c.add(l.from)
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.links = append(c.links, links...)
	maps.Copy(c.figures, pictures)
	for tex := range formulas {
		if at, ok := c.tex[tex]; !ok || name < at {
			c.tex[tex] = name
		}
	}
	if strings.HasPrefix(name, "sections/") {
		c.ids[lang+"/"+strings.TrimSuffix(strings.TrimPrefix(name, "sections/"+lang+"/"), ".html")] = ids
	}
	return nil
}

// checkLinks tests what needs all texts: the links from one section to another, and that each item is in its section.
func (c *checker) checkLinks() {
	for _, l := range c.links {
		kind, to, _ := Link(l.href)
		ok := true
		switch kind {
		case ToLabel:
			ok = c.labels[to] != ""
		case ToConcept:
			ok = c.concepts[to] != nil
		case ToSection:
			p, id, _ := strings.Cut(to, "#")
			ok = c.paths[p] != nil && (id == "" || c.ids[c.source+"/"+p][id])
		}
		if !ok {
			l.from.Text = fmt.Sprintf("the link %q leads to nothing", l.href)
			c.add(l.from)
		}
	}
	for _, i := range c.Items {
		s := c.paths[i.Section]
		if s == nil {
			continue
		}
		if ids := c.ids[c.source+"/"+i.Section]; ids != nil && !ids[i.Label] {
			c.bad(SectionFile(c.source, i.Section), "the item %s is not in this section", i.Label)
		}
		for l := range s.State {
			if ids := c.ids[l+"/"+i.Section]; ids != nil && !ids[i.Label] {
				c.warn(SectionFile(l, i.Section), "the translation has no item %s", i.Label)
			}
		}
	}
	there := map[string]bool{}
	entries, _ := fs.ReadDir(c.Pack.files, "figures")
	for _, e := range entries {
		there["figures/"+e.Name()] = true
	}
	for name := range c.figures {
		if !there[name] {
			c.bad(name, "a text shows this figure, and it is not in the pack")
		}
	}
	for name := range there {
		if !c.figures[name] {
			c.warn(name, "no text shows this figure")
		}
	}
}

func (c *checker) checkCounts() {
	got := Counts{Volumes: len(c.Volumes), Sections: len(c.paths), Items: len(c.Items), Concepts: len(c.Concepts)}
	entries, _ := fs.ReadDir(c.Pack.files, "figures")
	got.Figures = len(entries)
	if got != c.Info.Counts {
		c.bad("pack.json", "the counts are %+v, and the pack has %+v", c.Info.Counts, got)
	}
}

// checkFormulas makes MathML from each formula. A formula with an error is a warning, because the reader can show its TeX.
func (c *checker) checkFormulas(ctx context.Context) error {
	m, err := mathml.New(nil)
	if err != nil {
		return err
	}
	list := slices.Sorted(maps.Keys(c.tex))
	return parallel(ctx, len(list), func(i int) error {
		tex := list[i]
		if _, err := m.MathML(tex, false); err != nil {
			c.warn(c.tex[tex], "the formula %q has an error: %v", tex, err)
		}
		return nil
	})
}

func (c *checker) checkFigure(name string) error {
	b, err := c.read(name)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(b)
	if want := hex.EncodeToString(sum[:8]); !strings.HasPrefix(path.Base(name), want+".") {
		c.bad(name, "the name must start with %s, which is the hash of the file", want)
	}
	if strings.HasSuffix(name, ".png") {
		if !strings.HasPrefix(string(b), "\x89PNG\r\n\x1a\n") {
			c.bad(name, "this is not a PNG")
		}
		return nil
	}
	if why := badSVG(string(b)); why != "" {
		c.bad(name, "%s", why)
	}
	return nil
}

// badSVG says what is wrong with a picture. A picture has no script and loads nothing. The server also sends each picture with a policy that stops scripts, so this is the first of two doors.
func badSVG(src string) string {
	dec := xml.NewDecoder(strings.NewReader(src))
	first := true
	outside := func(s string) bool {
		s = strings.ToLower(s)
		if strings.Contains(s, "@import") || strings.Contains(s, "expression(") {
			return true
		}
		for {
			_, rest, ok := strings.Cut(s, "url(")
			if !ok {
				return false
			}
			if !strings.HasPrefix(strings.TrimLeft(rest, ` '"`), "#") {
				return true
			}
			s = rest
		}
	}
	for {
		t, err := dec.Token()
		if errors.Is(err, io.EOF) {
			if first {
				return "this is not an SVG"
			}
			return ""
		}
		if err != nil {
			return "this is not an SVG: " + err.Error()
		}
		switch t := t.(type) {
		case xml.StartElement:
			name := strings.ToLower(t.Name.Local)
			if first && name != "svg" {
				return "this is not an SVG"
			}
			first = false
			switch name {
			case "script", "foreignobject", "iframe", "object", "embed", "audio", "video", "handler", "listener", "set", "animate", "animatetransform", "animatemotion":
				return fmt.Sprintf("a figure cannot have <%s>", t.Name.Local)
			}
			for _, a := range t.Attr {
				key, v := strings.ToLower(a.Name.Local), strings.TrimSpace(a.Value)
				if strings.HasPrefix(key, "on") || key == "href" && !strings.HasPrefix(v, "#") && !strings.HasPrefix(v, "data:image/png;") || outside(v) {
					return fmt.Sprintf("a figure cannot have %s=%q", a.Name.Local, a.Value[:min(len(a.Value), 60)])
				}
			}
		case xml.CharData:
			if outside(string(t)) {
				return "the style of a figure cannot load a file"
			}
		case xml.Directive:
			if strings.Contains(strings.ToUpper(string(t)), "ENTITY") {
				return "a figure cannot have entities of its own"
			}
		}
	}
}
