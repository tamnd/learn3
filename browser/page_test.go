package browser

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/log"
	cdppage "github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"github.com/tamnd/learn3/account"
	"github.com/tamnd/learn3/blob"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/library"
	"github.com/tamnd/learn3/library/pack"
)

const secret = "a long secret of nobody"

// chrome is the browser of all tests. Each person has a window with its own cookies.
var chrome context.Context

func TestMain(m *testing.M) {
	// Chrome opens only the pages of this test, and its sandbox does not work in each container.
	// A new machine of the CI can need more than 30 seconds for the first start.
	alloc, stop := chromedp.NewExecAllocator(context.Background(), append(chromedp.DefaultExecAllocatorOptions[:], chromedp.NoSandbox, chromedp.StartTimeout(2*time.Minute))...)
	browser, end := chromedp.NewContext(alloc)
	if err := chromedp.Do(browser); err != nil {
		fmt.Fprintln(os.Stderr, "Chrome does not start:", err)
		os.Exit(1)
	}
	chrome = browser
	code := m.Run()
	end()
	stop()
	os.Exit(code)
}

type site struct {
	*full.Site
	url string

	mu    sync.Mutex
	links map[string]bool // the links that a check opened already
}

// newSite makes a site with all features and a small book. Kim is the owner.
func newSite(t *testing.T) *site {
	t.Helper()
	files, err := blob.NewFolder(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { files.Close() })
	s, err := full.New(full.Options{DB: dbtest.SQLite(t), Files: files, Log: slog.New(slog.DiscardHandler), Name: "Test site", Insecure: true, NoLimits: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.App.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	p, err := pack.Read(os.DirFS("../library/pack/testdata/small"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Library.Add(t.Context(), p, library.AddOptions{}); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		_ = s.App.Run(ctx)
	}()
	srv := httptest.NewServer(s.App.Handler())
	t.Cleanup(func() {
		srv.CloseClientConnections()
		srv.Close()
		stop()
		<-ended
	})
	return &site{Site: s, url: srv.URL, links: map[string]bool{}}
}

// page is the window of one person. The tests find a button, a link and a field by its name, as a person and a screen reader do.
type page struct {
	t    *testing.T
	s    *site
	ctx  context.Context
	mu   sync.Mutex
	said []string // the errors in the console
}

func (s *site) visitor(t *testing.T) *page {
	t.Helper()
	return s.window(t, chrome, chromedp.WithNewBrowserContext())
}

// window opens a window. It has the cookies of the window in from, when there is no option for new ones.
func (s *site) window(t *testing.T, from context.Context, opts ...chromedp.ContextOption) *page {
	t.Helper()
	ctx, end := chromedp.NewContext(from, opts...)
	t.Cleanup(end)
	ctx, stop := context.WithTimeout(ctx, 10*time.Minute)
	t.Cleanup(stop)
	p := &page{t: t, s: s, ctx: ctx}
	if err := chromedp.Listen(ctx, func(e any) {
		said := ""
		switch e := e.(type) {
		case *runtime.EventExceptionThrown:
			said = e.ExceptionDetails.Text
			if x := e.ExceptionDetails.Exception; x != nil {
				said += " " + x.Description
			}
		case *log.EventEntryAdded:
			if e.Entry.Level == log.EntryLevelError {
				said = e.Entry.Text + " " + e.Entry.URL
			}
		}
		if said != "" {
			p.mu.Lock()
			p.said = append(p.said, said)
			p.mu.Unlock()
		}
	}); err != nil {
		t.Fatal(err)
	}
	p.do(chromedp.EmulateViewport(1280, 900))
	return p
}

// enter makes an account and signs in.
func (s *site) enter(t *testing.T, handle, name string, role account.Role) *page {
	t.Helper()
	if _, err := s.Accounts.Add(t.Context(), handle, name, secret, role); err != nil {
		t.Fatal(err)
	}
	p := s.visitor(t)
	p.open("/signin").fill("User name", handle).fill("Password", secret).press("Sign in")
	return p
}

func (p *page) do(actions ...chromedp.Action[chromedp.Void]) {
	p.t.Helper()
	if err := chromedp.Do(p.ctx, actions...); err != nil {
		p.t.Fatalf("%v\n%s", err, p.text())
	}
}

func (p *page) open(path string) *page {
	p.t.Helper()
	if !strings.HasPrefix(path, "http") {
		path = p.s.url + path
	}
	res, err := chromedp.RunResponse(p.ctx, chromedp.Navigate(path))
	if err != nil {
		p.t.Fatalf("open %s: %v", path, err)
	}
	if res != nil && res.Status >= 400 {
		p.t.Fatalf("open %s: %d", path, res.Status)
	}
	return p
}

// run gives the value of a script on the page. It waits for a promise.
func run[T any](p *page, script string) T {
	p.t.Helper()
	got, err := chromedp.Run(p.ctx, chromedp.Evaluate[T](script, chromedp.EvalAwaitPromise))
	if err != nil {
		p.t.Fatalf("%v\n%s", err, p.text())
	}
	return got
}

func (p *page) address() string {
	p.t.Helper()
	at, err := chromedp.Run(p.ctx, chromedp.Location())
	if err != nil {
		p.t.Fatal(err)
	}
	return at
}

func (p *page) text() string {
	text, err := chromedp.Run(p.ctx, chromedp.Evaluate[string](`document.body.innerText`))
	if err != nil {
		return err.Error()
	}
	return text
}

// find marks the element with a name, and gives a selector for it. It waits until the element is there.
func (p *page) find(kind, name string) chromedp.CSS {
	p.t.Helper()
	var names []string
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		got, err := chromedp.Run(p.ctx, chromedp.Evaluate[found](fmt.Sprintf(finder, quote(kind), quote(name))))
		if err != nil {
			continue // the page goes away
		}
		if names = got.Names; got.Found {
			return chromedp.CSS(`[data-found="` + kind + `"]`)
		}
	}
	p.t.Fatalf("%s has no %s with the name %q, only %q", p.address(), kind, name, names)
	return ""
}

type found struct {
	Found bool     `json:"found"`
	Names []string `json:"names"`
}

const finder = `(() => {
	const kind = %s, name = %s
	const seen = e => e.checkVisibility({visibilityProperty: true}) && !e.closest('[inert], [aria-hidden=true]')
	const tidy = s => (s || '').replace(/\s+/g, ' ').trim()
	const label = e => tidy(e.getAttribute('aria-label')) || tidy(e.getAttribute('aria-labelledby') && document.getElementById(e.getAttribute('aria-labelledby'))?.innerText) || (kind === 'field' ? tidy([...(e.labels || [])].map(l => l.innerText).join(' ')) || tidy(e.placeholder) : tidy(e.innerText))
	const list = [...document.querySelectorAll({button: 'button, summary, input[type=submit]', link: 'a[href]', field: 'textarea, select, input:not([type=hidden], [type=submit]), [contenteditable=true]'}[kind])].filter(seen)
	const hit = list.find(e => label(e) === name) || list.find(e => label(e).startsWith(name))
	document.querySelectorAll('[data-found="' + kind + '"]').forEach(e => e.removeAttribute('data-found'))
	hit?.setAttribute('data-found', kind)
	hit?.scrollIntoView({block: 'center'}) // not below the bar of a phone
	return {found: !!hit, names: list.map(label)}
})()`

func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func (p *page) fill(field, text string) *page {
	p.t.Helper()
	at := p.find("field", field)
	p.do(chromedp.SetValue(at, ""), chromedp.SendKeys(at, text))
	return p
}

// goes does something that opens a new page, and waits for that page. When there is none, the test fails and does not wait for its own end.
func (p *page) goes(action chromedp.Action[chromedp.Void]) error {
	ctx, cancel := context.WithTimeout(p.ctx, 30*time.Second)
	defer cancel()
	_, err := chromedp.RunResponse(ctx, action)
	return err
}

// press presses a button that sends a form, and waits for the next page.
func (p *page) press(button string) *page {
	p.t.Helper()
	at := p.find("button", button)
	if err := p.goes(chromedp.Click(at)); err != nil {
		p.t.Fatalf("press %s: %v\n%s", button, err, p.text())
	}
	return p
}

// choose takes a value in a list, and waits for the next page.
func (p *page) choose(field, value string) *page {
	p.t.Helper()
	at := p.find("field", field)
	script := fmt.Sprintf(`(e => { e.value = %s; e.dispatchEvent(new Event('change', {bubbles: true})) })(document.querySelector(%s))`, quote(value), quote(string(at)))
	if err := p.goes(chromedp.Evaluate[chromedp.Void](script)); err != nil {
		p.t.Fatalf("choose %s: %v\n%s", value, err, p.text())
	}
	return p
}

// touch presses a button that changes this page only.
func (p *page) touch(button string) *page {
	p.t.Helper()
	p.do(chromedp.Click(p.find("button", button)))
	return p
}

func (p *page) follow(link string) *page {
	p.t.Helper()
	at := p.find("link", link)
	if err := p.goes(chromedp.Click(at)); err != nil {
		p.t.Fatalf("follow %s: %v\n%s", link, err, p.text())
	}
	return p
}

// link gives the address of the first link or field that has a part of an address in it.
func (p *page) link(part string) string {
	p.t.Helper()
	to := run[string](p, fmt.Sprintf(`(e => e?.href || e?.value || e?.innerText || '')([...document.querySelectorAll('a, input, code')].find(e => (e.href || e.value || e.innerText || '').includes(%s)))`, quote(part)))
	if to == "" {
		p.t.Fatalf("%s has no address with %q", p.address(), part)
	}
	return to
}

// tab goes with the key Tab to an element with a name, and stops the test when the keyboard cannot reach it.
func (p *page) tab(kind, name string) *page {
	p.t.Helper()
	at := p.find(kind, name)
	for range 100 {
		p.do(chromedp.KeyEvent(kb.Tab))
		if run[bool](p, `document.activeElement.matches('`+string(at)+`')`) {
			return p
		}
	}
	p.t.Fatalf("the keyboard does not reach %s", name)
	return p
}

// sees waits until each text is on the page.
func (p *page) sees(texts ...string) *page {
	p.t.Helper()
	for _, want := range texts {
		end := time.Now().Add(10 * time.Second)
		for {
			// A text can be in two boxes of the page, as a number and its name.
			if text := p.text(); strings.Contains(text, want) || strings.Contains(strings.Join(strings.Fields(text), " "), want) {
				break
			}
			if time.Now().After(end) {
				p.t.Fatalf("%s does not show %q:\n%s", p.address(), want, p.text())
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	return p
}

// check looks for faults on the page that is open: with axe in the light and in the dark colours, in the width of a phone, in the console, and in each link.
func (p *page) check() *page {
	p.t.Helper()
	at := strings.TrimPrefix(p.address(), p.s.url)
	source, err := axe()
	if err != nil {
		p.t.Fatal(err)
	}
	if !run[bool](p, `!!window.axe`) {
		run[int](p, source+"\n;0")
	}
	look := func(how, rules string) {
		p.t.Helper()
		for _, f := range run[[]string](p, fmt.Sprintf(auditor, rules)) {
			p.t.Errorf("%s, %s: %s", at, how, f)
		}
	}
	const all = `{type: 'tag', values: ['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa', 'best-practice']}`
	look("light", all)
	p.do(colours("dark"))
	look("dark", `{type: 'rule', values: ['color-contrast', 'link-in-text-block']}`)
	p.do(colours("light"), chromedp.EmulateViewport(360, 740, chromedp.EmulateMobile))
	look("phone", all)
	over := run[int](p, `document.documentElement.scrollWidth - innerWidth`)
	p.do(chromedp.EmulateViewport(1280, 900))
	if over > 0 {
		p.t.Errorf("%s is %d pixels wider than a phone", at, over)
	}

	links := run[[]string](p, `[...new Set([...document.querySelectorAll('a[href], link[href], img[src], script[src]')].map(e => new URL(e.getAttribute('href') ?? e.getAttribute('src'), location).href.split('#')[0]).filter(a => a.startsWith(location.origin)))]`)
	if strings.HasPrefix(at, "/embed/") {
		p.open("/") // a frame cannot ask the server for anything, so another page tries its links
	}
	for _, l := range links {
		p.s.mu.Lock()
		done := p.s.links[l]
		p.s.links[l] = true
		p.s.mu.Unlock()
		if done {
			continue
		}
		status := run[int](p, fmt.Sprintf(`fetch(%s).then(r => { r.body?.cancel(); return r.status })`, quote(l)))
		if status >= 400 {
			p.t.Errorf("%s has a link to %s, which gives %d", at, strings.TrimPrefix(l, p.s.url), status)
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, s := range p.said {
		p.t.Errorf("the console of %s says: %s", at, s)
	}
	p.said = nil
	return p
}

// colours sets the colours that the system of the person asks for.
func colours(name string) chromedp.Action[chromedp.Void] {
	return chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
		_, err := cdp.Call(ctx, t, emulation.SetEmulatedMedia, emulation.SetEmulatedMediaParams{Features: []*emulation.MediaFeature{{Name: "prefers-color-scheme", Value: name}}})
		return err
	})
}

// fast makes the clocks of the next pages run fifty times faster.
func fast() chromedp.Action[chromedp.Void] {
	return chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
		_, err := cdp.Call(ctx, t, cdppage.AddScriptToEvaluateOnNewDocument, cdppage.AddScriptToEvaluateOnNewDocumentParams{Source: `{ const old = setInterval; window.setInterval = (f, ms) => old(f, ms / 50) }`})
		return err
	})
}

const auditor = `new Promise(done => requestAnimationFrame(() => requestAnimationFrame(done))).then(() => axe.run(document, {runOnly: %s, resultTypes: ['violations']})).then(r => r.violations.flatMap(v => v.nodes.slice(0, 3).map(n => v.id + ': ' + n.failureSummary.replace(/\s+/g, ' ') + ' in ' + n.html.slice(0, 200))))`
