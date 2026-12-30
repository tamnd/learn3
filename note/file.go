package note

import (
	"encoding/json/v2"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// File is a note as a Markdown file. The lines at the top, between two lines with "---", are YAML, as Obsidian and many other programs write them.
//
// A file that String made comes back from ReadFile with no change.
type File struct {
	Path string // with slashes, as "2027/rank.md"

	Title   string // empty when the file does not say it
	ID      id.ID  // the id that the note had on the site that wrote the file
	Created time.Time
	Saved   time.Time
	Deleted time.Time // the note was in the bin
	Pinned  bool
	Kind    Kind     // Margin or Understood when the title comes from the place, or empty
	Aliases []string // other names of the note
	Tags    []string // the tags of the text. ReadFile returns only the ones that the text does not have
	Place   *Place

	// Front has the lines of the top that no field has. Another program needs them, so they stay as they are.
	Front string
	Text  string
}

// ofFile is the kind for a file. A page and a day say it with their titles.
func (k Kind) ofFile() Kind {
	if k.Placed() {
		return k
	}
	return ""
}

const (
	mark       = "---"
	fileTime   = "2006-01-02T15:04:05.999Z07:00"
	keyID      = "learn3" // other programs have their own "id"
	keyDeleted = "deleted"
)

// Name returns the name of the file without its folder and its ending.
func (f File) Name() string {
	base := path.Base(f.Path)
	return strings.TrimSuffix(base, path.Ext(base))
}

// Body returns the text of the note. The tags that only the top of the file has are at its end.
func (f File) Body() string {
	if len(f.Tags) == 0 {
		return f.Text
	}
	text := strings.TrimRight(f.Text, " \n")
	if text != "" {
		text += "\n\n"
	}
	return text + "#" + strings.Join(f.Tags, " #")
}

// String returns the text of the file.
func (f File) String() string {
	var b strings.Builder
	theirs := map[string]bool{}
	for _, p := range split(f.Front) {
		theirs[p.key] = true
	}
	line := func(key, value string) {
		// Two lines with one key are not YAML, and the one of the other program stays.
		if value != "" && !theirs[key] {
			b.WriteString(key + ": " + value + "\n")
		}
	}
	list := func(key string, values []string) {
		if len(values) > 0 {
			all := make([]string, len(values))
			for i, v := range values {
				all[i] = quoted(v)
			}
			line(key, "["+strings.Join(all, ", ")+"]")
		}
	}
	when := func(key string, t time.Time) {
		if !t.IsZero() {
			line(key, t.UTC().Format(fileTime))
		}
	}
	yes := func(key string, on bool) {
		if on {
			line(key, "true")
		}
	}
	// The lines of the other program are first, so a comment before its first key does not go to one of the keys here.
	b.WriteString(mark + "\n" + f.Front)
	line("title", quoted(f.Title))
	if f.ID != 0 {
		line(keyID, quoted(f.ID.String()))
	}
	when("created", f.Created)
	when("saved", f.Saved)
	when(keyDeleted, f.Deleted)
	yes("pinned", f.Pinned)
	yes("margin", f.Kind == Margin)
	yes("understood", f.Kind == Understood)
	list("aliases", f.Aliases)
	list("tags", f.Tags)
	if p := f.Place; p != nil {
		line("about", quoted(p.Ref.String()))
		line("quote", quoted(p.Quote))
		line("before", quoted(p.Before))
		line("after", quoted(p.After))
		line("lang", quoted(p.Lang))
	}
	b.WriteString(mark + "\n\n" + f.Text + "\n")
	return b.String()
}

// quoted writes a string for YAML. A string in JSON is a string in YAML too. An empty one gives nothing.
func quoted(s string) string {
	if s == "" {
		return ""
	}
	q, _ := json.Marshal(strings.ToValidUTF8(s, ""))
	return string(q)
}

// ReadFile reads a Markdown file. It has no error: what it does not understand stays in Front or in Text.
func ReadFile(name, text string) File {
	f := File{Path: name}
	text = lines.Replace(strings.ToValidUTF8(strings.TrimPrefix(text, "\ufeff"), ""))
	front, body, ok := top(text)
	f.Text = strings.TrimSuffix(body, "\n")
	if !ok {
		return f
	}
	parts := split(front)
	about := false
	for _, p := range parts {
		if p.key == "about" {
			r, err := ref.Parse(p.value())
			about = err == nil
			f.Place = &Place{Ref: r}
		}
	}
	if !about {
		f.Place = nil
	}
	var rest strings.Builder
	seen := map[string]bool{}
	for _, p := range parts {
		if seen[p.key] || !f.take(p) {
			rest.WriteString(p.raw)
		}
		seen[p.key] = p.key != ""
	}
	f.Front = rest.String()
	f.guess(parts)
	return f
}

// take puts one key into its field. It returns false when the key belongs to another program, or when its value is not what this program writes.
func (f *File) take(p part) (ok bool) {
	when := func(t *time.Time) bool {
		*t, ok = moment(p.value())
		return ok
	}
	yes := func(on *bool) bool {
		v := p.value()
		*on = v == "true"
		return v == "true" || v == "false"
	}
	kind := func(k Kind) (ok bool) {
		var on bool
		if ok = yes(&on); on {
			f.Kind = k
		}
		return ok
	}
	place := func(s func(*Place) *string) bool {
		if f.Place == nil {
			return false
		}
		*s(f.Place) = p.value()
		return true
	}
	switch p.key {
	case "title":
		f.Title = p.value()
		return f.Title != ""
	case keyID:
		var err error
		f.ID, err = id.Parse(p.value())
		return err == nil
	case "created":
		return when(&f.Created)
	case "saved":
		return when(&f.Saved)
	case keyDeleted:
		return when(&f.Deleted)
	case "pinned":
		return yes(&f.Pinned)
	case "margin":
		return kind(Margin)
	case "understood":
		return kind(Understood)
	case "aliases":
		f.Aliases = p.list(false)
		return true
	case "tags":
		return f.takeTags(p.list(true))
	case "about":
		return f.Place != nil
	case "quote":
		return place(func(l *Place) *string { return &l.Quote })
	case "before":
		return place(func(l *Place) *string { return &l.Before })
	case "after":
		return place(func(l *Place) *string { return &l.After })
	case "lang":
		return place(func(l *Place) *string { return &l.Lang })
	}
	return false
}

// takeTags keeps the tags that the text does not have. A tag with a folder, as "math/algebra", becomes "math-algebra". It returns false when a word cannot be a tag here.
func (f *File) takeTags(tags []string) bool {
	d, _ := doc.Parse(f.Text, doc.Note)
	has, all := d.Tags(), true
	for _, t := range tags {
		r, ok := doc.Tag(t)
		if !ok {
			r, ok = doc.Tag(doc.Slug(t))
		}
		if !ok {
			all = false
		} else if !slices.Contains(has, r.Key) {
			has = append(has, r.Key)
			f.Tags = append(f.Tags, r.Key)
		}
	}
	return all
}

// guess finds the times in the keys of other programs, which stay in Front.
func (f *File) guess(parts []part) {
	for _, p := range parts {
		t, ok := moment(p.value())
		switch {
		case !ok:
		case f.Created.IsZero() && (p.key == "date" || p.key == "date created"):
			f.Created = t
		case f.Saved.IsZero() && slices.Contains([]string{"updated", "modified", "lastmod", "date modified"}, p.key):
			f.Saved = t
		}
	}
}

// moment reads a time. One without a zone is in UTC.
func moment(s string) (time.Time, bool) {
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02T15:04", "2006-01-02 15:04", time.DateOnly} {
		if t, err := time.Parse(layout, s); err == nil && t.Year() > 0 && t.Year() < 10000 {
			return t.UTC().Truncate(time.Millisecond), true
		}
	}
	return time.Time{}, false
}

// top cuts a file into the lines between the marks and the text after them. A text can start with a line "---" too, so all lines before the second mark must look like YAML.
func top(text string) (front, body string, ok bool) {
	rest, ok := strings.CutPrefix(text, mark+"\n")
	if !ok {
		return "", text, false
	}
	for at := 0; at < len(rest); {
		line, _, _ := strings.Cut(rest[at:], "\n")
		next := min(at+len(line)+1, len(rest))
		if l := strings.TrimRight(line, " \t"); l == mark || l == "..." {
			return rest[:at], strings.TrimPrefix(rest[next:], "\n"), true
		}
		if key(line) == "" && !more(line) {
			break
		}
		at = next
	}
	return "", text, false
}

// key returns the key at the start of a line, as "title" in "title: Rank".
func key(line string) string {
	k, after, ok := strings.Cut(line, ":")
	if !ok || more(line) || after != "" && after[0] != ' ' && after[0] != '\t' {
		return ""
	}
	return strings.ToLower(strings.Trim(strings.TrimSpace(k), `"'`))
}

// more says that a line belongs to the key above it, or that it is a comment.
func more(line string) bool {
	return strings.TrimSpace(line) == "" || strings.ContainsAny(line[:1], " \t#") || line == "-" || strings.HasPrefix(line, "- ")
}

// part is one key of the top of a file with its lines.
type part struct {
	key string // empty for lines before the first key
	raw string
}

func split(front string) (parts []part) {
	for line := range strings.Lines(front) {
		bare := strings.TrimSuffix(line, "\n")
		if k := key(bare); k != "" || len(parts) == 0 {
			parts = append(parts, part{key: k})
		}
		parts[len(parts)-1].raw += line
	}
	return parts
}

// rest returns everything after the colon.
func (p part) rest() string {
	_, after, _ := strings.Cut(p.raw, ":")
	return strings.TrimSpace(after)
}

// value returns the value of a key as text. One without quotes becomes one line.
func (p part) value() string {
	s := p.rest()
	switch {
	case s == "":
		return ""
	case s[0] == '"' || s[0] == '\'':
		s, _ = scalar(s, "")
		return s
	case s[0] == '|' || s[0] == '>':
		s = strings.TrimLeft(s, "|>-+")
	default:
		s, _ = scalar(s, "")
	}
	return strings.Join(strings.Fields(s), " ")
}

// list returns the values of a key: "[a, b]", or a line "- a" for each. One value alone is a list too, and with words it is cut at spaces and commas.
func (p part) list(words bool) (out []string) {
	add := func(s string) {
		if s = strings.Join(strings.Fields(s), " "); s != "" {
			out = append(out, s)
		}
	}
	s := p.rest()
	switch {
	case strings.HasPrefix(s, "["):
		for s = s[1:]; ; {
			var v string
			v, s = scalar(strings.TrimSpace(s), ",]")
			add(v)
			if s = strings.TrimSpace(s); s == "" || s[0] != ',' {
				return out
			}
			s = s[1:]
		}
	case strings.HasPrefix(s, "- "):
		for line := range strings.Lines(s) {
			if v, ok := strings.CutPrefix(strings.TrimSpace(line), "- "); ok {
				v, _ = scalar(strings.TrimSpace(v), "")
				add(v)
			}
		}
	case words:
		v, _ := scalar(s, "")
		for v := range strings.FieldsFuncSeq(v, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' }) {
			add(v)
		}
	default:
		v, _ := scalar(s, "")
		add(v)
	}
	return out
}

// scalar reads one value at the start of s and returns what comes after it. A value without quotes ends at one of the stops or at a comment.
func scalar(s, stops string) (value, rest string) {
	if s == "" {
		return "", ""
	}
	switch s[0] {
	case '"':
		for i := 1; i < len(s); i++ {
			switch s[i] {
			case '\\':
				i++
			case '"':
				if json.Unmarshal([]byte(s[:i+1]), &value) != nil {
					value = s[1:i] // YAML has some more escapes than JSON. They stay as they are
				}
				return value, s[i+1:]
			}
		}
	case '\'':
		for i := 1; i < len(s); i++ {
			if s[i] != '\'' {
				continue
			}
			if i+1 < len(s) && s[i+1] == '\'' {
				i++
				continue
			}
			return strings.ReplaceAll(s[1:i], "''", "'"), s[i+1:]
		}
	}
	end := len(s)
	if i := strings.IndexAny(s, stops); i >= 0 {
		end = i
	}
	if i := strings.Index(s[:end], " #"); i >= 0 && stops == "" {
		s, end = s[:i], i
	}
	value, rest = strings.TrimSpace(s[:end]), s[end:]
	if value == "~" || value == "null" {
		value = ""
	}
	return value, rest
}
