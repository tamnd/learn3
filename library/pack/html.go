package pack

import (
	"cmp"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

// Token is one piece of the text of a section.
type Token struct {
	Type TokenType
	Tag  string // for Start and End
	Attr []Attr
	Text string // the text, or the TeX of a formula
	Line int
}

// Attr is an attribute of a tag.
type Attr struct{ Name, Value string }

// TokenType is the type of a token.
type TokenType int

// The types of tokens. A formula is one token, and its attributes are "display", "data-number" and "id".
const (
	Start TokenType = iota
	End
	Chars
	Formula
)

// Get returns the value of an attribute, and whether the tag has it.
func (t Token) Get(name string) (string, bool) {
	for _, a := range t.Attr {
		if a.Name == name {
			return a.Value, true
		}
	}
	return "", false
}

// Fault is something in a text that the format does not allow.
type Fault struct {
	Line int
	Text string
}

const math = "l3-math"

// tag has the rules for one tag.
type tag struct {
	inline bool // it can be in a paragraph
	holds  bool // it can hold blocks, as "div"
	attrs  string
}

var tags = map[string]tag{
	"p": {attrs: "class"}, "h2": {}, "h3": {}, "h4": {}, "h5": {},
	"ul": {holds: true}, "ol": {holds: true, attrs: "start type"}, "li": {holds: true}, "blockquote": {holds: true},
	"div":    {holds: true, attrs: "class data-kind data-depth data-number"},
	"figure": {holds: true, attrs: "data-kind"}, "figcaption": {holds: true},
	"table": {holds: true}, "thead": {holds: true}, "tbody": {holds: true}, "tr": {holds: true},
	"th": {holds: true, attrs: "class colspan rowspan"}, "td": {holds: true, attrs: "class colspan rowspan"},
	"pre":  {attrs: "data-lang"},
	"code": {inline: true}, "em": {inline: true}, "strong": {inline: true}, "sup": {inline: true}, "sub": {inline: true}, "br": {inline: true},
	"span": {inline: true, attrs: "class"},
	"a":    {inline: true, attrs: "href"},
	"img":  {inline: true, attrs: "src alt width height"},
	math:   {inline: true, attrs: "display data-number"},
}

// inside has the parents of a tag that has only some.
var inside = map[string]string{
	"li": "ul ol", "figcaption": "figure", "thead": "table", "tbody": "table", "tr": "thead tbody", "th": "tr", "td": "tr",
}

// only has the children of a tag that has only some. Text is not one of them.
var only = map[string]string{
	"ul": "li", "ol": "li", "table": "thead tbody", "thead": "tr", "tbody": "tr", "tr": "th td",
}

var classes = map[string]string{
	"p": "cont", "div": "line works", "span": "head qed note", "th": "left right center", "td": "left right center",
}

var (
	idForm     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9:._-]{0,149}$`)
	kindForm   = regexp.MustCompile(`^[a-z][a-z-]{0,29}$`)
	langForm   = regexp.MustCompile(`^[a-z0-9+#-]{1,20}$`)
	numberForm = regexp.MustCompile(`^[0-9A-Za-z.*†‡′']{1,12}$`)
	small      = regexp.MustCompile(`^[0-9]{1,4}$`)
	figureName = regexp.MustCompile(`^figures/[0-9a-f]{16}\.(svg|png)$`)
)

func word(list, w string) bool { return slices.Contains(strings.Fields(list), w) }

// Scan reads the text of a section or an answer and gives its tokens to a function. It returns what the format does not allow, and such a tag or attribute does not become a token. So a text that is made again from the tokens has only what the format allows.
func Scan(src string, fn func(Token)) []Fault {
	s := scanner{z: html.NewTokenizer(strings.NewReader(src)), out: fn, line: 1, ids: map[string]bool{}}
	for s.next() {
	}
	for _, o := range slices.Backward(s.open) {
		s.fault("<%s> has no end", o.tag)
		s.end(o)
	}
	return s.faults
}

type opened struct {
	tag     string
	dropped bool // the start was not allowed, so the end is no token
}

type scanner struct {
	z      *html.Tokenizer
	out    func(Token)
	line   int
	open   []opened
	ids    map[string]bool
	faults []Fault
}

func (s *scanner) fault(format string, args ...any) {
	s.faults = append(s.faults, Fault{s.line, fmt.Sprintf(format, args...)})
}

func (s *scanner) emit(t Token) {
	t.Line = s.line
	s.out(t)
}

func (s *scanner) next() bool {
	kind := s.z.Next()
	defer func(n int) { s.line += n }(strings.Count(string(s.z.Raw()), "\n"))
	switch kind {
	case html.ErrorToken:
		return false
	case html.TextToken:
		s.text(string(s.z.Text()))
	case html.StartTagToken:
		t := s.z.Token()
		if t.Data == math {
			s.formula(t)
			return true
		}
		ok := s.start(t)
		if t.Data != "br" && t.Data != "img" {
			s.open = append(s.open, opened{t.Data, !ok})
		}
	case html.EndTagToken:
		name, _ := s.z.TagName()
		s.close(string(name))
	case html.SelfClosingTagToken:
		s.fault("write <%s> without the slash", s.z.Token().Data)
	default:
		s.fault("a comment or another declaration is not allowed")
	}
	return true
}

// parent is the tag around the next token, or empty.
func (s *scanner) parent() string {
	for _, o := range slices.Backward(s.open) {
		if !o.dropped {
			return o.tag
		}
	}
	return ""
}

func (s *scanner) text(t string) {
	if parent := s.parent(); only[parent] != "" && strings.TrimSpace(t) != "" {
		s.fault("<%s> has text outside its cells or items", parent)
		return
	}
	s.emit(Token{Type: Chars, Text: t})
}

func (s *scanner) close(name string) {
	i := slices.IndexFunc(s.open, func(o opened) bool { return o.tag == name })
	if i < 0 {
		s.fault("</%s> has no start", name)
		return
	}
	for {
		last := s.open[len(s.open)-1]
		s.open = s.open[:len(s.open)-1]
		s.end(last)
		if last.tag == name {
			return
		}
		s.fault("<%s> has no end before </%s>", last.tag, name)
		if len(s.open) == 0 {
			return
		}
	}
}

func (s *scanner) end(o opened) {
	if !o.dropped {
		s.emit(Token{Type: End, Tag: o.tag})
	}
}

// start reports whether the tag became a token.
func (s *scanner) start(t html.Token) bool {
	rule, ok := tags[t.Data]
	if !ok {
		s.fault("the tag <%s> is not allowed", t.Data)
		return false
	}
	if !s.place(t.Data, rule) {
		return false
	}
	attrs, ok := s.attrs(t, rule)
	if !ok {
		return false
	}
	s.emit(Token{Type: Start, Tag: t.Data, Attr: attrs})
	return true
}

// place says whether a tag can be where it is.
func (s *scanner) place(name string, rule tag) bool {
	parent := s.parent()
	if list := inside[name]; list != "" && !word(list, parent) || only[parent] != "" && !word(only[parent], name) {
		s.fault("<%s> cannot be in <%s>", name, cmp.Or(parent, "the text"))
		return false
	}
	for _, o := range s.open {
		if o.dropped {
			continue
		}
		if !rule.inline && !tags[o.tag].holds || name == "a" && o.tag == "a" {
			s.fault("<%s> cannot be in <%s>", name, o.tag)
			return false
		}
	}
	return true
}

// attrs returns the attributes that are allowed. It says false when the tag makes no sense without one that is wrong.
func (s *scanner) attrs(t html.Token, rule tag) (list []Attr, ok bool) {
	for _, a := range t.Attr {
		why := ""
		switch {
		case a.Key == "id":
			if !idForm.MatchString(a.Val) {
				why = "has a wrong form"
			} else if s.ids[a.Val] {
				why = "is there two times"
			}
			s.ids[a.Val] = true
		case !word(rule.attrs, a.Key):
			why = "is not allowed"
		case !value(t.Data, a.Key, a.Val):
			why = "has a wrong value"
		}
		if why != "" {
			s.fault("%s=%q of <%s> %s", a.Key, a.Val, t.Data, why)
			continue
		}
		list = append(list, Attr{a.Key, a.Val})
	}
	got := Token{Attr: list}
	for _, need := range map[string][]string{"a": {"href"}, "img": {"src", "alt"}}[t.Data] {
		if v, has := got.Get(need); !has || v == "" {
			s.fault("<%s> has no %s", t.Data, need)
			return nil, false
		}
	}
	return list, true
}

func value(tag, name, v string) bool {
	switch name {
	case "class":
		return word(classes[tag], v)
	case "data-kind":
		return kindForm.MatchString(v)
	case "data-lang":
		return langForm.MatchString(v)
	case "data-depth":
		return len(v) == 1 && v[0] >= '0' && v[0] <= '9'
	case "data-number":
		return numberForm.MatchString(v)
	case "type":
		return len(v) == 1 && strings.Contains("1aAiI", v)
	case "start", "colspan", "rowspan", "width", "height":
		return small.MatchString(v)
	case "src":
		return figureName.MatchString(v)
	case "display":
		return v == ""
	case "href":
		_, _, ok := Link(v)
		return ok
	}
	return true
}

// formula reads the tags and the content of <l3-math>.
func (s *scanner) formula(t html.Token) {
	ok := s.place(math, tags[math])
	attrs, _ := s.attrs(t, tags[math])
	var tex strings.Builder
	for {
		switch s.z.Next() {
		case html.TextToken:
			s.line += strings.Count(string(s.z.Raw()), "\n")
			tex.Write(s.z.Text())
			continue
		case html.EndTagToken:
			if name, _ := s.z.TagName(); string(name) != math {
				s.fault("a formula has </%s> in it", name)
				continue
			}
		case html.ErrorToken:
			s.fault("a formula has no end")
		default:
			s.fault("a formula has %s in it, so write &lt; for the sign", s.z.Raw())
			continue
		}
		break
	}
	if strings.TrimSpace(tex.String()) == "" {
		s.fault("a formula is empty")
		return
	}
	if ok {
		s.emit(Token{Type: Formula, Attr: attrs, Text: tex.String()})
	}
}

// LinkType is the type of a link.
type LinkType int

// The types of links.
const (
	ToLabel   LinkType = iota // "thm:rank-nullity"
	ToConcept                 // "concept:rank", and the target is "rank"
	ToSection                 // "/A1/02-systems/works#hart2011", and the target has no slash at the start
	ToPlace                   // "#step-2", and the target is "step-2"
	ToSite                    // "https://example.org"
)

// Link reads the href of a link.
func Link(href string) (t LinkType, target string, ok bool) {
	switch {
	case strings.HasPrefix(href, "#"):
		return ToPlace, href[1:], idForm.MatchString(href[1:])
	case strings.HasPrefix(href, "/"):
		path, id, has := strings.Cut(href[1:], "#")
		return ToSection, href[1:], pathForm.MatchString(path) && (!has || idForm.MatchString(id))
	case strings.HasPrefix(href, "https://"), strings.HasPrefix(href, "http://"):
		u, err := url.Parse(href)
		return ToSite, href, err == nil && u.Host != ""
	case strings.HasPrefix(href, "concept:"):
		id := strings.TrimPrefix(href, "concept:")
		return ToConcept, id, slugForm.MatchString(id)
	}
	return ToLabel, href, label(href)
}
