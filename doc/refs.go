package doc

import (
	"bytes"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"golang.org/x/text/unicode/norm"

	"github.com/tamnd/learn3/ref"
)

var kindRef = ast.NewNodeKind("Ref")

// refNode is a reference in a line of text: a concept, a label, a person or a tag.
type refNode struct {
	ast.BaseInline
	ref     ref.Ref
	at      int    // where it starts in the source
	written string // as in the source
	text    string // the words that the writer chose
}

func (n *refNode) Kind() ast.NodeKind { return kindRef }
func (n *refNode) Dump(src []byte, level int) {
	ast.DumpHelper(n, src, level, map[string]string{"Ref": n.ref.String()}, nil)
}

func (n *refNode) words() string {
	if n.text != "" {
		return n.text
	}
	return n.written
}

// labels has the known first parts of labels. A label with another first part is a person and a colon.
var labels = map[string]ref.Kind{
	"thm": ref.Statement, "prop": ref.Statement, "lem": ref.Statement, "cor": ref.Statement, "def": ref.Statement,
	"rem": ref.Statement, "alg": ref.Statement, "ex": ref.Statement, "pit": ref.Statement, "eq": ref.Statement, "fig": ref.Statement,
	"law": ref.Statement, "exr": ref.Exercise, "chk": ref.Exercise, "sec": ref.Section,
}

var labelForm = regexp.MustCompile(`^(?:([a-z][a-z0-9-]*)/)?([a-z]+):([a-z0-9]+(?:[-_][a-z0-9]+)*)`)

// Label reads a label as "thm:rank-nullity" or "physics/law:ohm". The subject is for a label that does not name one.
func Label(s, subject string) (ref.Ref, bool) {
	r, n := label([]byte(s), subject)
	return r, n == len(s) && n > 0 && !r.IsZero()
}

// label returns the length of the label at the start of s. The reference is zero when there is no subject.
func label(s []byte, subject string) (ref.Ref, int) {
	m := labelForm.FindSubmatch(s)
	if m == nil {
		return ref.Ref{}, 0
	}
	kind, ok := labels[string(m[2])]
	if !ok || len(m[0]) > 150 {
		return ref.Ref{}, 0
	}
	if len(m[1]) > 0 {
		subject = string(m[1])
	}
	if subject == "" {
		return ref.Ref{}, len(m[0])
	}
	return ref.Ref{Kind: kind, Key: subject + "/" + string(m[2]) + ":" + string(m[3])}, len(m[0])
}

// Person returns the reference to a person by user name, as the text has it. Its key is "@kim", because the text does not know the id.
func Person(name string) ref.Ref { return ref.Ref{Kind: ref.User, Key: "@" + strings.ToLower(name)} }

type ats struct{}

func (ats) Trigger() []byte { return []byte{'@'} }

func (ats) Parse(_ ast.Node, block text.Reader, pc parser.Context) ast.Node {
	if inWord(block.PrecendingCharacter()) {
		return nil
	}
	line, seg := block.PeekLine()
	d := documentOf(pc)
	if r, n := label(line[1:], d.profile.Subject); n > 0 {
		block.Advance(n + 1)
		if r.IsZero() {
			d.problem(seg.Start, "Name the subject of this label, as in @math/thm:rank-nullity.")
			return ast.NewTextSegment(seg.WithStop(seg.Start + n + 1))
		}
		return &refNode{ref: r, written: string(line[:n+1])}
	}
	n := 1
	for n < len(line) && isName(line[n]) {
		n++
	}
	if n-1 < 3 || n-1 > 30 {
		return nil
	}
	if r, _ := utf8.DecodeRune(line[n:]); n < len(line) && (r == '@' || inWord(r)) {
		return nil
	}
	block.Advance(n)
	return &refNode{ref: Person(string(line[1:n])), written: string(line[:n])}
}

func isName(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_'
}

func inWord(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) || r == '_'
}

type hashes struct{}

func (hashes) Trigger() []byte { return []byte{'#'} }

const maxTag = 60

func (hashes) Parse(_ ast.Node, block text.Reader, _ parser.Context) ast.Node {
	if p := block.PrecendingCharacter(); inWord(p) || p == '#' || p == '/' || p == '&' {
		return nil
	}
	line, _ := block.PeekLine()
	r, n := tag(line[1:])
	if n == 0 {
		return nil
	}
	block.Advance(1 + n)
	return &refNode{ref: r, written: string(line[:1+n])}
}

// tag returns the free tag at the start of s, which has no "#", and its length. The length is zero when there is none.
func tag(s []byte) (ref.Ref, int) {
	n, letter := 0, false
	for n < len(s) {
		r, size := utf8.DecodeRune(s[n:])
		if !inWord(r) && r != '-' {
			break
		}
		letter = letter || unicode.IsLetter(r)
		n += size
	}
	word := bytes.TrimRight(s[:n], "-_")
	if !letter || len(word) == 0 || word[0] == '-' || word[0] == '_' {
		return ref.Ref{}, 0
	}
	name := strings.ToLower(norm.NFC.String(string(word)))
	if utf8.RuneCountInString(name) > maxTag {
		return ref.Ref{}, 0
	}
	return ref.Ref{Kind: ref.Tag, Key: name}, len(word)
}

// Tag reads a free tag as "reading-log" or "#Reading-Log". Two words that differ only in capital letters are the same tag.
func Tag(s string) (ref.Ref, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	r, n := tag([]byte(s))
	return r, n == len(s) && n > 0
}

// wikiLinks reads [[rank]] and [[rank|the rank]].
type wikiLinks struct{}

func (wikiLinks) Trigger() []byte { return []byte{'['} }

func (wikiLinks) Parse(_ ast.Node, block text.Reader, pc parser.Context) ast.Node {
	line, seg := block.PeekLine()
	if !bytes.HasPrefix(line, []byte("[[")) {
		return nil
	}
	end := bytes.Index(line[:min(len(line), 400)], []byte("]]"))
	if end < 0 {
		return nil
	}
	target, words, _ := strings.Cut(string(line[2:end]), "|")
	r, ok := Concept(target, documentOf(pc).profile.Subject)
	if !ok {
		return nil
	}
	if words = strings.TrimSpace(words); words == "" {
		words = strings.TrimSpace(target)
	}
	block.Advance(end + 2)
	return &refNode{ref: r, at: seg.Start, written: string(line[:end+2]), text: words}
}

// Concept reads the target of [[target]]. It is "rank" or "physics/force". The words of a title become a slug, so [[Rank of a matrix]] is the same as [[rank-of-a-matrix]].
func Concept(target, subject string) (ref.Ref, bool) {
	if s, rest, ok := strings.Cut(target, "/"); ok && s != "" && Slug(s) == s {
		subject, target = s, rest
	}
	slug := Slug(target)
	if slug == "" {
		return ref.Ref{}, false
	}
	if subject != "" {
		slug = subject + "/" + slug
	}
	return ref.Ref{Kind: ref.Concept, Key: slug}, true
}

// Slug makes a short name for an address out of a title: letters and digits in lower case, with "-" between words.
func Slug(s string) string {
	var b strings.Builder
	n, gap := 0, false
	for _, r := range strings.ToLower(norm.NFC.String(s)) {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) {
			gap = n > 0
			continue
		}
		if n >= 80 {
			break
		}
		if gap {
			b.WriteByte('-')
			gap = false
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}
