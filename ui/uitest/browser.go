package uitest

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Browser opens pages and sends their forms as a person without JavaScript does. It checks the structure of each page that it gets, so a test of a feature is a test of the pages for a screen reader too.
type Browser struct {
	Status int    // of the last answer
	URL    string // of the page, after all redirects
	Text   string // what a person reads on the page, with one space between words

	t      *testing.T
	base   string
	client *http.Client
	page   *html.Node
	files  map[string][][]byte
}

// NewBrowser returns a browser with no cookies. Two of them are two people.
func NewBrowser(t *testing.T, base string) *Browser {
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &Browser{t: t, base: base, client: &http.Client{Jar: jar}}
}

// Open goes to an address of the site, as "/settings".
func (b *Browser) Open(path string) *Browser {
	b.t.Helper()
	b.send(http.MethodGet, b.address(path), "", nil)
	return b
}

// Click goes to the address of the first link with this text or label. A link around a title and more has the text of the title too.
func (b *Browser) Click(text string) *Browser {
	b.t.Helper()
	return b.ClickIn("", text)
}

// ClickIn is Click for a link in the first list item or article that has a text.
func (b *Browser) ClickIn(item, text string) *Browser {
	b.t.Helper()
	for n := range b.all(atom.A) {
		if (words(n) == text || attr(n, "aria-label") == text || title(n) == text) && within(n, item) {
			return b.Open(attr(n, "href"))
		}
	}
	b.t.Fatalf("%s has no link %q in %q\n%s", b.URL, text, item, b.Text)
	return nil
}

// ClickOn is Click for the first link that has the text somewhere in it, as a line of a list that is one large link.
func (b *Browser) ClickOn(text string) *Browser {
	b.t.Helper()
	for n := range b.all(atom.A) {
		if strings.Contains(words(n), text) {
			return b.Open(attr(n, "href"))
		}
	}
	b.t.Fatalf("%s has no link with %q\n%s", b.URL, text, b.Text)
	return nil
}

// Link returns the address of the first link with this text, as one that leaves the site.
func (b *Browser) Link(text string) string {
	b.t.Helper()
	for n := range b.all(atom.A) {
		if words(n) == text {
			return attr(n, "href")
		}
	}
	b.t.Fatalf("%s has no link %q\n%s", b.URL, text, b.Text)
	return ""
}

// title returns the bold text at the start of a link or a button.
func title(n *html.Node) string {
	if b := n.FirstChild; b != nil && b.DataAtom == atom.B {
		return words(b)
	}
	return ""
}

// Press sends the form that has a button with this text. The fields are pairs of a name and a value. All other fields keep the value of the page. Two fields with one name get their values in the order of the pairs. A checkbox has the value "on" or "", or one value for each pair when the form has more of them with this name.
func (b *Browser) Press(button string, fields ...string) *Browser {
	b.t.Helper()
	return b.PressIn("", button, fields...)
}

// PressIn is Press for a button in the first list item or article that has a text.
func (b *Browser) PressIn(item, button string, fields ...string) *Browser {
	b.t.Helper()
	for form := range b.all(atom.Form) {
		for n := range form.Descendants() {
			if n.DataAtom != atom.Button || words(n) != button && attr(n, "aria-label") != button && title(n) != button || !within(n, item) {
				continue
			}
			values := b.fill(form, fields)
			if name := attr(n, "name"); name != "" {
				values.Add(name, attr(n, "value"))
			}
			if strings.EqualFold(attr(form, "method"), "post") {
				b.post(form, values)
			} else {
				b.send(http.MethodGet, b.address(attr(form, "action"))+"?"+values.Encode(), "", nil)
			}
			return b
		}
	}
	b.t.Fatalf("%s has no button %q in %q\n%s", b.URL, button, item, b.Text)
	return nil
}

// Attach chooses a file for a field of the next form.
func (b *Browser) Attach(field string, data []byte) *Browser {
	if b.files == nil {
		b.files = map[string][][]byte{}
	}
	b.files[field] = append(b.files[field], data)
	return b
}

// Picture loads the first picture that has this description, and returns its type and the status of the answer.
func (b *Browser) Picture(alt string) (kind string, status int) {
	b.t.Helper()
	for n := range b.all(atom.Img) {
		if attr(n, "alt") != alt {
			continue
		}
		a := b.do(http.MethodGet, b.address(attr(n, "src")), "", nil)
		return a.kind, a.status
	}
	b.t.Fatalf("%s has no picture %q\n%s", b.URL, alt, b.Text)
	return "", 0
}

// Is checks the status of the last answer.
func (b *Browser) Is(status int) *Browser {
	b.t.Helper()
	if b.Status != status {
		b.t.Fatalf("%s: the status is %d, want %d\n%s", b.URL, b.Status, status, b.Text)
	}
	return b
}

// Sees checks that a person reads each text on the page.
func (b *Browser) Sees(texts ...string) *Browser {
	b.t.Helper()
	for _, s := range texts {
		if !strings.Contains(b.Text, s) {
			b.t.Fatalf("%s has no text %q\n%s", b.URL, s, b.Text)
		}
	}
	return b
}

// Misses checks that no text of the list is on the page.
func (b *Browser) Misses(texts ...string) *Browser {
	b.t.Helper()
	for _, s := range texts {
		if strings.Contains(b.Text, s) {
			b.t.Fatalf("%s has the text %q\n%s", b.URL, s, b.Text)
		}
	}
	return b
}

// Value returns the value of a field.
func (b *Browser) Value(name string) string {
	b.t.Helper()
	for n := range b.page.Descendants() {
		if n.Type == html.ElementNode && attr(n, "name") == name {
			if n.DataAtom == atom.Textarea {
				return raw(n)
			}
			if n.DataAtom == atom.Select {
				return chosen(n)
			}
			return attr(n, "value")
		}
	}
	b.t.Fatalf("%s has no field %q", b.URL, name)
	return ""
}

// Copy returns the text of the first element with this class.
func (b *Browser) Copy(class string) string {
	b.t.Helper()
	for n := range b.page.Descendants() {
		if slices.Contains(strings.Fields(attr(n, "class")), class) {
			return words(n)
		}
	}
	b.t.Fatalf("%s has no element with the class %q", b.URL, class)
	return ""
}

// chosen returns the value of a list: the entry that is selected, or else the first one.
func chosen(list *html.Node) string {
	first, found := "", false
	for n := range list.Descendants() {
		if n.DataAtom != atom.Option {
			continue
		}
		if has(n, "selected") {
			return attr(n, "value")
		}
		if !found {
			first, found = attr(n, "value"), true
		}
	}
	return first
}

// Data returns the value of the first attribute with this name, as data-make.
func (b *Browser) Data(name string) string {
	b.t.Helper()
	for n := range b.page.Descendants() {
		if has(n, name) {
			return attr(n, name)
		}
	}
	b.t.Fatalf("%s has no element with %s", b.URL, name)
	return ""
}

// Has says if the page has an element of this kind with the attribute, as a details that is open.
func (b *Browser) Has(kind, name string) bool {
	for n := range b.page.Descendants() {
		if n.Type == html.ElementNode && n.Data == kind && has(n, name) {
			return true
		}
	}
	return false
}

func (b *Browser) address(path string) string {
	base, err := url.Parse(b.base)
	if err != nil {
		b.t.Fatal(err)
	}
	if b.URL != "" {
		if base, err = url.Parse(b.URL); err != nil {
			b.t.Fatal(err)
		}
	}
	to, err := base.Parse(path)
	if err != nil {
		b.t.Fatal(err)
	}
	return to.String()
}

// post sends the values of a form, and the files when the form takes files.
func (b *Browser) post(form *html.Node, values url.Values) {
	b.t.Helper()
	to := b.address(attr(form, "action"))
	files := b.files
	b.files = nil
	if attr(form, "enctype") != "multipart/form-data" {
		if files != nil {
			b.t.Fatalf("%s: the form takes no files", b.URL)
		}
		b.send(http.MethodPost, to, "application/x-www-form-urlencoded", []byte(values.Encode()))
		return
	}
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	add := func(part io.Writer, err error, data []byte) {
		if err == nil {
			_, err = part.Write(data)
		}
		if err != nil {
			b.t.Fatal(err)
		}
	}
	for name, list := range values {
		for _, v := range list {
			part, err := w.CreateFormField(name)
			add(part, err, []byte(v))
		}
	}
	for n := range form.Descendants() {
		if n.DataAtom != atom.Input || attr(n, "type") != "file" {
			continue
		}
		name := attr(n, "name")
		for _, data := range files[name] {
			part, err := w.CreateFormFile(name, "file")
			add(part, err, data)
		}
		if files[name] == nil { // a browser says that the field is there
			part, err := w.CreateFormFile(name, "")
			add(part, err, nil)
		}
		delete(files, name)
	}
	if len(files) != 0 {
		b.t.Fatalf("%s: the form has not all fields for the files", b.URL)
	}
	if err := w.Close(); err != nil {
		b.t.Fatal(err)
	}
	b.send(http.MethodPost, to, w.FormDataContentType(), body.Bytes())
}

// Script sends the values to an address, as a script of the page does, and returns the status. The page stays.
func (b *Browser) Script(path string, fields ...string) int {
	b.t.Helper()
	status, _ := b.Ask(path, fields...)
	return status
}

// Ask is Script for a test that reads the answer too.
func (b *Browser) Ask(path string, fields ...string) (status int, body string) {
	b.t.Helper()
	values := url.Values{}
	for i := 0; i+1 < len(fields); i += 2 {
		values.Add(fields[i], fields[i+1])
	}
	a := b.do(http.MethodPost, b.address(path), "application/x-www-form-urlencoded", []byte(values.Encode()))
	return a.status, string(a.body)
}

// Listen opens a stream of server-sent events, as a script does with EventSource. Each call of next waits for a message and returns it. It returns an empty text when the server ended the stream. A test that waits longer than a minute fails.
func (b *Browser) Listen(path string) (next func() string) {
	b.t.Helper()
	ctx, cancel := context.WithTimeout(b.t.Context(), time.Minute)
	b.t.Cleanup(cancel)
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, b.address(path), nil)
	if err != nil {
		b.t.Fatal(err)
	}
	resp, err := b.client.Do(r)
	if err != nil {
		b.t.Fatal(err)
	}
	b.t.Cleanup(func() { resp.Body.Close() })
	if kind := resp.Header.Get("Content-Type"); resp.StatusCode != http.StatusOK || kind != "text/event-stream" {
		b.t.Fatalf("%s has the status %d and the type %q", path, resp.StatusCode, kind)
	}
	lines := bufio.NewScanner(resp.Body)
	return func() string {
		b.t.Helper()
		for lines.Scan() {
			if text, ok := strings.CutPrefix(lines.Text(), "data: "); ok {
				return text
			}
		}
		if err := lines.Err(); err != nil {
			b.t.Fatalf("%s: %v", path, err)
		}
		return ""
	}
}

// answer is what the site sent back, after all redirects.
type answer struct {
	status    int
	url, kind string
	body      []byte
}

// do sends a request with the headers of a browser and reads the answer.
func (b *Browser) do(method, to, kind string, data []byte) answer {
	b.t.Helper()
	r, err := http.NewRequestWithContext(b.t.Context(), method, to, bytes.NewReader(data))
	if err != nil {
		b.t.Fatal(err)
	}
	if kind != "" {
		r.Header.Set("Content-Type", kind)
	}
	// These two are what a browser sends with a form of the same site.
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	r.Header.Set("Origin", b.base)
	r.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64; rv:150.0) Gecko/20100101 Firefox/150.0")
	resp, err := b.client.Do(r)
	if err != nil {
		b.t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		b.t.Fatal(err)
	}
	return answer{resp.StatusCode, resp.Request.URL.String(), resp.Header.Get("Content-Type"), body}
}

func (b *Browser) send(method, to, kind string, data []byte) {
	b.t.Helper()
	a := b.do(method, to, kind, data)
	b.Status, b.URL = a.status, a.url
	if !strings.HasPrefix(a.kind, "text/html") {
		b.t.Fatalf("%s has the type %q and is not a page: %s", b.URL, a.kind, a.body)
	}
	var err error
	if b.page, err = html.ParseWithOptions(bytes.NewReader(a.body), html.ParseOptionEnableScripting(false)); err != nil {
		b.t.Fatal(err)
	}
	b.Text = words(b.page)
	for _, p := range problems(b.page) {
		b.t.Errorf("%s: %s", b.URL, p)
	}
}

// fill returns the values of a form with the changes of the test.
func (b *Browser) fill(form *html.Node, fields []string) url.Values {
	b.t.Helper()
	change := url.Values{}
	for i := 0; i+1 < len(fields); i += 2 {
		change.Add(fields[i], fields[i+1])
	}
	out, seen := url.Values{}, map[string]int{}
	for n := range form.Descendants() {
		name := attr(n, "name")
		if n.Type != html.ElementNode || name == "" || n.DataAtom == atom.Button || attr(n, "type") == "file" || off(n) {
			continue
		}
		seen[name]++
		list, changed := change[name]
		value := attr(n, "value")
		switch {
		case n.DataAtom == atom.Input && (attr(n, "type") == "checkbox" || attr(n, "type") == "radio"):
			if value == "" {
				value = "on"
			}
			if changed && !slices.Contains(list, value) || !changed && !has(n, "checked") {
				continue
			}
		case changed:
			value = list[min(seen[name], len(list))-1]
		case n.DataAtom == atom.Textarea:
			value = raw(n)
		case n.DataAtom == atom.Select:
			value = chosen(n)
		}
		out.Add(name, value)
	}
	for name := range change {
		if seen[name] == 0 {
			b.t.Fatalf("%s: the form has no field %q", b.URL, name)
		}
	}
	return out
}

func (b *Browser) all(tag atom.Atom) func(func(*html.Node) bool) {
	return func(yield func(*html.Node) bool) {
		for n := range b.page.Descendants() {
			if n.DataAtom == tag && !yield(n) {
				return
			}
		}
	}
}

// problems finds what makes a page hard to use with a keyboard or a screen reader.
func problems(page *html.Node) (list []string) {
	ids, labels, headings, level := map[string]bool{}, map[string]bool{}, 0, 0
	for n := range page.Descendants() {
		if id := attr(n, "id"); id != "" {
			if ids[id] {
				list = append(list, "two elements have the id "+id)
			}
			ids[id] = true
		}
		if n.DataAtom == atom.Label {
			labels[attr(n, "for")] = true
		}
	}
	for n := range page.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		for _, a := range n.Attr {
			if strings.HasPrefix(a.Key, "on") || a.Key == "style" {
				list = append(list, "the policy of the page stops "+a.Key+` in "`+a.Val+`"`)
			}
		}
		for _, key := range []string{"aria-describedby", "aria-labelledby", "aria-controls", "for"} {
			for _, id := range strings.Fields(attr(n, key)) {
				if !ids[id] {
					list = append(list, key+" points to "+id+", which is not on the page")
				}
			}
		}
		switch n.DataAtom {
		case atom.Input, atom.Textarea, atom.Select:
			if attr(n, "type") != "hidden" && !labels[attr(n, "id")] && parent(n, atom.Label) == nil && attr(n, "aria-label")+attr(n, "aria-labelledby") == "" {
				list = append(list, "the field "+attr(n, "name")+" has no label")
			}
		case atom.A, atom.Button, atom.Summary:
			if words(n) == "" && attr(n, "aria-label") == "" && !has(n, "hidden") {
				list = append(list, "an element "+n.Data+" has no text")
			}
		case atom.Img:
			if !has(n, "alt") {
				list = append(list, "a picture has no alt text")
			}
		case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
			next := int(n.Data[1] - '0')
			if next == 1 {
				headings++
			}
			if next > level+1 {
				list = append(list, `the heading "`+words(n)+`" leaves out a level`)
			}
			level = next
		}
	}
	if headings != 1 {
		list = append(list, "a page has one h1")
	}
	return list
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func has(n *html.Node, key string) bool {
	return slices.ContainsFunc(n.Attr, func(a html.Attribute) bool { return a.Key == key })
}

func parent(n *html.Node, tag atom.Atom) *html.Node {
	for p := range n.Ancestors() {
		if p.DataAtom == tag {
			return p
		}
	}
	return nil
}

// within says whether an element is in a list item or an article with a text. No text is everywhere.
func within(n *html.Node, text string) bool {
	if text == "" {
		return true
	}
	for p := range n.Ancestors() {
		if (p.DataAtom == atom.Li || p.DataAtom == atom.Article) && strings.Contains(words(p), text) {
			return true
		}
	}
	return false
}

// off says whether a field is in a fieldset that is not in use. A browser does not send it.
func off(n *html.Node) bool {
	for p := range n.Ancestors() {
		if p.DataAtom == atom.Fieldset && has(p, "disabled") {
			return true
		}
	}
	return false
}

func raw(n *html.Node) string {
	var b strings.Builder
	for c := range n.Descendants() {
		if c.Type == html.TextNode {
			b.WriteString(c.Data)
		}
	}
	return b.String()
}

// words returns the text of an element, and of the pictures in it, with one space between words. It leaves out the parts that only a script shows.
func words(n *html.Node) string {
	if n == nil {
		return ""
	}
	var b strings.Builder
	var add func(n *html.Node)
	add = func(n *html.Node) {
		if n.Type == html.ElementNode {
			if n.DataAtom == atom.Script || n.DataAtom == atom.Style || n.Data == "annotation" || has(n, "hidden") {
				return
			}
			if slices.Contains([]atom.Atom{atom.P, atom.Li, atom.Br, atom.Label, atom.Option, atom.H1, atom.H2, atom.Title, atom.Button}, n.DataAtom) {
				b.WriteByte(' ')
			}
			if n.DataAtom == atom.Img {
				b.WriteString(" " + attr(n, "alt") + " ")
			}
		}
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		for c := range n.ChildNodes() {
			add(c)
		}
	}
	add(n)
	return strings.Join(strings.Fields(b.String()), " ")
}
