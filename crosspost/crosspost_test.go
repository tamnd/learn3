package crosspost

import (
	"archive/zip"
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/outside"
	"github.com/tamnd/learn3/pace"
	"github.com/tamnd/learn3/ref"
)

const (
	password = "abcd-efgh-ijkl-mnop"
	token    = "token-of-kim"
)

var (
	kim   = access.Viewer{User: 1}
	lan   = access.Viewer{User: 2}
	rank  = ref.Ref{Kind: ref.Post, Key: "3"}
	other = ref.Ref{Kind: ref.Post, Key: "4"}
)

// network stands for the servers of Bluesky and Mastodon.
type network struct {
	mu      sync.Mutex
	asked   []string       // each request, as "host /path"
	down    bool           // no server answers
	lose    bool           // the work is done, but the answer does not arrive
	refuse  int            // the status for each new post
	ended   bool           // the keys do not work any more
	proof   string         // the code_challenge of the last address
	posts   map[string]any // what is there now, by its key
	revoked string
	apps    int
}

func (n *network) RoundTrip(r *http.Request) (*http.Response, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.asked = append(n.asked, r.URL.Host+" "+r.URL.Path)
	if n.down || !strings.HasSuffix(r.URL.Host, ".social") {
		return nil, errors.New("no answer")
	}
	if r.Header.Get("User-Agent") != "learn3 test" {
		return nil, errors.New("the request does not say who asks")
	}
	var body []byte
	if r.Body != nil {
		body, _ = io.ReadAll(r.Body)
	}
	status, answer := n.answer(r, body)
	text, err := json.Marshal(answer)
	if err != nil {
		return nil, err
	}
	if n.lose && status == http.StatusOK && len(n.posts) > 0 {
		return nil, errors.New("the answer did not arrive")
	}
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(text)), Request: r}, nil
}

type object = map[string]any

func (n *network) answer(r *http.Request, body []byte) (int, any) {
	var in object
	form, _ := url.ParseQuery(string(body))
	if r.Header.Get("Content-Type") == "application/json" && json.Unmarshal(body, &in) != nil {
		return http.StatusBadRequest, nil
	}
	signed := !n.ended && cmp.Or(r.Header.Get("Authorization"), "none") == map[bool]string{true: "Bearer jwt", false: "Bearer " + token}[strings.HasPrefix(r.URL.Path, "/xrpc/")]
	switch r.URL.Path {
	case "/xrpc/com.atproto.server.createSession":
		if n.ended || in["identifier"] != "kim.bsky.social" || in["password"] != password {
			return http.StatusUnauthorized, nil
		}
		return http.StatusOK, object{"accessJwt": "jwt", "did": "did:plc:kim", "handle": "kim.bsky.social"}
	case "/api/v1/apps":
		n.apps++
		if form.Get("redirect_uris") != "https://learn.example/back" || form.Get("client_name") != "Learn" {
			return http.StatusUnprocessableEntity, nil
		}
		return http.StatusOK, object{"client_id": "client", "client_secret": "secret-of-app"}
	case "/oauth/token":
		sum := sha256.Sum256([]byte(form.Get("code_verifier")))
		if form.Get("code") != "good" || form.Get("client_secret") != "secret-of-app" || base64.RawURLEncoding.EncodeToString(sum[:]) != n.proof {
			return http.StatusBadRequest, nil
		}
		return http.StatusOK, object{"access_token": token}
	case "/oauth/revoke":
		n.revoked = form.Get("token")
		return http.StatusOK, object{}
	}
	if !signed {
		return http.StatusUnauthorized, nil
	}
	if n.refuse != 0 && r.Method == http.MethodPost {
		return n.refuse, nil
	}
	switch r.URL.Path {
	case "/xrpc/com.atproto.repo.uploadBlob":
		if r.Header.Get("Content-Type") != "image/png" || string(body) != "a picture" {
			return http.StatusBadRequest, nil
		}
		return http.StatusOK, object{"blob": object{"$type": "blob", "size": len(body)}}
	case "/xrpc/com.atproto.repo.putRecord":
		n.posts[in["rkey"].(string)] = in["record"]
		return http.StatusOK, object{"uri": "at://did:plc:kim/app.bsky.feed.post/" + in["rkey"].(string)}
	case "/api/v1/accounts/verify_credentials":
		return http.StatusOK, object{"username": "kim"}
	case "/api/v1/statuses":
		n.posts[r.Header.Get("Idempotency-Key")] = form
		return http.StatusOK, object{"url": "https://example.social/@kim/1"}
	}
	return http.StatusNotFound, nil
}

type world struct {
	*Service
	t    *testing.T
	ctx  context.Context
	d    *db.DB
	net  *network
	now  time.Time
	gone bool // a visitor cannot open the posts any more
}

func each(t *testing.T, fn func(w *world)) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		w := &world{t: t, d: d, ctx: t.Context(), now: time.Now().UTC().Truncate(time.Millisecond), net: &network{posts: map[string]any{}}}
		ids, err := id.NewSource(0, time.Now)
		if err != nil {
			t.Fatal(err)
		}
		if w.Service, err = New(d, Options{
			Key: bytes.Repeat([]byte{7}, KeySize), Site: "Learn", URL: "https://learn.example", Back: "/back", IDs: ids, Now: func() time.Time { return w.now },
			Pace:   &pace.Limiter{PerMinute: 10000, Burst: 10000},
			Client: &outside.Client{HTTP: &http.Client{Transport: w.net}, Agent: "learn3 test"},
			Text: func(_ context.Context, thing ref.Ref) (Text, bool, error) {
				return Text{Words: "The rank counts what survives. " + strings.Repeat("word ", 200), URL: "https://learn.example/posts/" + thing.Key, Title: "The rank", About: "Learn", Picture: []byte("a picture"), Lang: "en"}, !w.gone, nil
			},
		}); err != nil {
			t.Fatal(err)
		}
		fn(w)
	}, db.Set{Feature: "crosspost", FS: (*Service)(nil).Migrations()})
}

func (w *world) ok(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) fails(err error, kind errs.Kind) {
	w.t.Helper()
	if err == nil || errs.KindOf(err) != kind {
		w.t.Errorf("the error is %v, want %v", err, kind)
	}
}

func (w *world) bluesky() {
	w.t.Helper()
	w.ok(w.AddBluesky(w.ctx, kim, Login{Name: " @Kim.bsky.social", Password: password}))
}

// begin goes to the server of Mastodon and returns the word that comes back with the person.
func (w *world) begin(v access.Viewer) string {
	w.t.Helper()
	address, name, err := w.Begin(w.ctx, v, "@kim@Example.social")
	w.ok(err)
	u, err := url.Parse(address)
	w.ok(err)
	q := u.Query()
	if name != "example.social" || u.Host != name || u.Path != "/oauth/authorize" || q.Get("redirect_uri") != "https://learn.example/back" || q.Get("code_challenge_method") != "S256" {
		w.t.Errorf("the address is %s", address)
	}
	w.net.proof = q.Get("code_challenge")
	return q.Get("state")
}

func (w *world) mastodon() {
	w.t.Helper()
	w.ok(w.Finish(w.ctx, kim, w.begin(kim), "good"))
}

// state returns what the last post of Kim says.
func (w *world) state() (address string, p Problem) {
	w.t.Helper()
	list, err := w.Sent(w.ctx, kim)
	w.ok(err)
	if len(list) == 0 {
		w.t.Fatal("no post went out")
	}
	return list[0].URL, list[0].Problem
}

func (w *world) deliver() {
	w.t.Helper()
	w.ok(w.Deliver(w.ctx))
}

func TestBluesky(t *testing.T) {
	each(t, func(w *world) {
		for _, in := range []Login{{"kim", password, ""}, {"kim.bsky.social", "my real password", ""}, {"kim.bsky.social", password, "127.0.0.1"}, {"kim.bsky.social", password, "example.social:8443"}} {
			w.fails(w.AddBluesky(w.ctx, kim, in), errs.Invalid)
		}
		if len(w.net.asked) > 0 {
			t.Errorf("a wrong form asked %q", w.net.asked)
		}
		w.fails(w.AddBluesky(w.ctx, kim, Login{Name: "lan.bsky.social", Password: password}), errs.Invalid)
		w.fails(w.AddBluesky(w.ctx, access.Viewer{}, Login{Name: "kim.bsky.social", Password: password}), errs.SignIn)
		w.fails(w.Send(w.ctx, kim, rank, []Network{Bluesky}), errs.NotFound)
		w.bluesky()
		list, err := w.Accounts(w.ctx, kim)
		if w.ok(err); len(list) != 1 || list[0].Name != "@kim.bsky.social" || list[0].Host != "bsky.social" || list[0].URL() != "https://bsky.app/profile/kim.bsky.social" {
			t.Errorf("the accounts are %+v", list)
		}
		if list, _ := w.Accounts(w.ctx, lan); len(list) != 0 {
			t.Error("Lan sees the account of Kim")
		}

		w.ok(w.Send(w.ctx, kim, rank, []Network{Bluesky, Bluesky}))
		w.deliver()
		address, p := w.state()
		if p != "" || !strings.HasPrefix(address, "https://bsky.app/profile/did:plc:kim/post/") || len(w.net.posts) != 1 {
			t.Fatalf("the post is at %q with the problem %q, and there are %d", address, p, len(w.net.posts))
		}
		for key, x := range w.net.posts {
			post := x.(object)
			words := []rune(post["text"].(string))
			card := post["embed"].(object)["external"].(object)
			if !regexp.MustCompile(`^[2-7a-j][2-7a-z]{12}$`).MatchString(key) || len(words) > 300 || words[len(words)-1] != '…' || card["uri"] != "https://learn.example/posts/3" || card["title"] != "The rank" || card["thumb"] == nil {
				t.Errorf("the post %s is %v", key, post)
			}
		}
		n := len(w.net.asked)
		if w.deliver(); len(w.net.asked) != n {
			t.Error("a post that went out goes out again")
		}
	})
}

// A second try writes the same post, also when the network did the work before and only its answer was lost.
func TestAgain(t *testing.T) {
	each(t, func(w *world) {
		w.bluesky()
		w.mastodon()
		w.ok(w.Send(w.ctx, kim, rank, Networks()))
		w.net.lose = true
		w.deliver()
		w.net.lose = false
		if address, p := w.state(); address != "" || p != "" {
			t.Errorf("the post has the address %q and the problem %q", address, p)
		}
		n := len(w.net.asked)
		if w.deliver(); len(w.net.asked) != n {
			t.Error("the next try comes at once")
		}
		for range 3 {
			w.now = w.now.Add(10 * time.Minute)
			w.deliver()
		}
		if address, _ := w.state(); address == "" || len(w.net.posts) != 2 {
			t.Errorf("there are %d posts on two networks, and the address is %q", len(w.net.posts), address)
		}

		w.ok(w.Send(w.ctx, kim, other, []Network{Bluesky}))
		w.net.down = true
		for range tries - 1 {
			n := len(w.net.asked)
			if w.deliver(); len(w.net.asked) == n {
				t.Fatal("a try comes later than in one hour, and then Mastodon makes a second post after a lost answer")
			}
			w.now = w.now.Add(55 * time.Minute)
		}
		if _, p := w.state(); p != "" {
			t.Errorf("the problem is %q before the last try", p)
		}
		w.deliver()
		if _, p := w.state(); p != Down {
			t.Errorf("the problem is %q after the last try", p)
		}
		w.now = w.now.Add(keep)
		w.ok(w.clean(w.ctx))
		if list, _ := w.Sent(w.ctx, kim); len(list) != 0 {
			t.Errorf("the list still has %d old posts", len(list))
		}
	})
}

func TestRefused(t *testing.T) {
	each(t, func(w *world) {
		w.bluesky()
		w.net.refuse = http.StatusBadRequest
		w.ok(w.Send(w.ctx, kim, rank, []Network{Bluesky}))
		w.deliver()
		if _, p := w.state(); p != Refused {
			t.Errorf("the problem is %q", p)
		}
		w.net.refuse, w.net.ended = 0, true
		w.ok(w.Send(w.ctx, kim, rank, []Network{Bluesky}))
		w.deliver()
		if _, p := w.state(); p != Key {
			t.Errorf("the problem is %q", p)
		}
		list, err := w.Accounts(w.ctx, kim)
		if w.ok(err); len(list) != 1 || list[0].Problem != Key {
			t.Errorf("the accounts are %+v", list)
		}
		w.now, w.net.ended = w.now.Add(time.Hour), false
		w.bluesky()
		if list, _ = w.Accounts(w.ctx, kim); len(list) != 1 || list[0].Problem != "" {
			t.Errorf("the accounts are %+v", list)
		}

		w.ok(w.Send(w.ctx, kim, rank, []Network{Bluesky}))
		w.gone = true
		n := len(w.net.asked)
		w.deliver()
		if list, _ := w.Sent(w.ctx, kim); len(list) != 2 || len(w.net.asked) != n {
			t.Error("a post that is not public any more went out")
		}
	})
}

func TestMastodon(t *testing.T) {
	each(t, func(w *world) {
		for _, name := range []string{"", "localhost", "10.0.0.1", "example.social:3000", "kim@"} {
			_, _, err := w.Begin(w.ctx, kim, name)
			w.fails(err, errs.Invalid)
		}
		if len(w.net.asked) > 0 {
			t.Errorf("a wrong name asked %q", w.net.asked)
		}
		_, _, err := w.Begin(w.ctx, kim, "example.org")
		w.fails(err, errs.Invalid)

		state := w.begin(kim)
		w.fails(w.Finish(w.ctx, lan, state, "good"), errs.Invalid) // of another person
		w.fails(w.Finish(w.ctx, kim, "wrong", "good"), errs.Invalid)
		w.ok(w.Finish(w.ctx, kim, state, "good"))
		w.fails(w.Finish(w.ctx, kim, state, "good"), errs.Invalid) // a second time
		w.fails(w.Finish(w.ctx, kim, w.begin(kim), "bad"), errs.Invalid)
		state = w.begin(kim)
		w.now = w.now.Add(waits + time.Second)
		w.fails(w.Finish(w.ctx, kim, state, "good"), errs.Invalid) // too late
		if w.net.apps != 1 {
			t.Errorf("the site is there %d times as a program", w.net.apps)
		}
		list, err := w.Accounts(w.ctx, kim)
		if w.ok(err); len(list) != 1 || list[0].Name != "@kim@example.social" || list[0].URL() != "https://example.social/@kim" {
			t.Errorf("the accounts are %+v", list)
		}

		w.ok(w.Send(w.ctx, kim, rank, []Network{Mastodon}))
		w.deliver()
		if address, p := w.state(); address != "https://example.social/@kim/1" || p != "" {
			t.Errorf("the post is at %q with the problem %q", address, p)
		}
		for _, x := range w.net.posts {
			post := x.(url.Values)
			words, link, _ := strings.Cut(post.Get("status"), "\n\n")
			if len([]rune(words)) > maxStatus || link != "https://learn.example/posts/3" || post.Get("language") != "en" {
				t.Errorf("the post is %v", post)
			}
		}

		// One button removes the key, here and there, and what waits does not go out.
		w.ok(w.Send(w.ctx, kim, other, []Network{Mastodon}))
		w.fails(w.Remove(w.ctx, lan, Mastodon), errs.NotFound)
		w.ok(w.Remove(w.ctx, kim, Mastodon))
		w.deliver()
		if list, _ := w.Sent(w.ctx, kim); len(list) != 1 || w.net.revoked != token || len(w.net.posts) != 1 {
			t.Errorf("the list has %d posts, the network has %d, and %q ended", len(list), len(w.net.posts), w.net.revoked)
		}
		if list, _ := w.Accounts(w.ctx, kim); len(list) != 0 {
			t.Errorf("the accounts are %+v", list)
		}
		w.mastodon()
		w.net.down = true
		w.ok(w.Remove(w.ctx, kim, Mastodon)) // also when the other server is down
	})
}

// The database has no key that a person can read, and a key works only in its own row.
func TestSealed(t *testing.T) {
	each(t, func(w *world) {
		w.bluesky()
		w.mastodon()
		w.begin(lan)
		var all []string
		w.ok(w.d.Read(w.ctx, func(tx *db.Tx) error {
			for _, q := range []string{"SELECT secret FROM crosspost_account ORDER BY network", "SELECT secret FROM crosspost_app", "SELECT proof FROM crosspost_ask"} {
				list, err := tx.All[string](q)
				if err != nil {
					return err
				}
				all = append(all, list...)
			}
			return nil
		}))
		if len(all) != 4 {
			t.Fatalf("there are %d keys, want 4", len(all))
		}
		for _, x := range all {
			for _, secret := range []string{password, token, "secret-of-app"} {
				if strings.Contains(x, secret) || strings.Contains(x, base64.RawStdEncoding.EncodeToString([]byte(secret))) {
					t.Errorf("the database has %q", secret)
				}
			}
		}
		if text, err := w.seal.open(all[0], box(kim.User, Bluesky, "bsky.social")); err != nil || text != password {
			t.Errorf("the key is %q: %v", text, err)
		}
		if _, err := w.seal.open(all[0], box(lan.User, Bluesky, "bsky.social")); err == nil {
			t.Error("Lan can use the key of Kim")
		}
		if _, err := New(w.d, Options{Key: []byte("short"), Site: "a", URL: "a", Back: "a", Client: w.opt.Client, Text: w.opt.Text, IDs: w.opt.IDs}); err == nil {
			t.Error("a short key is no error")
		}
	})
}

func TestLeave(t *testing.T) {
	each(t, func(w *world) {
		w.bluesky()
		w.ok(w.Send(w.ctx, kim, rank, []Network{Bluesky}))
		w.begin(kim)
		var b bytes.Buffer
		a := archive.New(&b)
		w.ok(w.Export(w.ctx, kim.User, a.Folder("crosspost")))
		w.ok(a.Close("test"))
		z, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
		w.ok(err)
		f, err := z.Open("crosspost/networks.json")
		w.ok(err)
		text, err := io.ReadAll(f)
		w.ok(err)
		if s := string(text); !strings.Contains(s, "@kim.bsky.social") || !strings.Contains(s, rank.String()) || strings.Contains(s, "secret") || strings.Contains(s, password) {
			t.Errorf("the export is %s", s)
		}
		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Erase(tx, kim.User) }))
		for _, table := range []string{"account", "ask", "post"} {
			w.ok(w.d.Read(w.ctx, func(tx *db.Tx) error {
				n, err := tx.One[int]("SELECT COUNT(*) FROM crosspost_" + table)
				if n != 0 {
					t.Errorf("crosspost_%s has %d rows", table, n)
				}
				return err
			}))
		}
	})
}

// A site without an address sends nothing, but it still exports and deletes what the service has about a person.
func TestOff(t *testing.T) {
	each(t, func(w *world) {
		w.bluesky()
		w.ok(w.Send(w.ctx, kim, rank, []Network{Bluesky}))
		off, err := New(w.d, Options{Key: w.opt.Key, IDs: w.opt.IDs})
		w.ok(err)
		if off.On() || !w.On() {
			t.Error("the address and the client do not switch the service on")
		}
		for _, j := range off.Jobs() {
			if j.Name == "crosspost.send" {
				t.Error("the service is off and sends posts")
			}
		}
		_, _, begin := off.Begin(w.ctx, kim, "example.social")
		for _, err := range []error{begin, off.AddBluesky(w.ctx, kim, Login{Name: "kim.bsky.social", Password: password}), off.Finish(w.ctx, kim, "a", "b"), off.Send(w.ctx, kim, rank, []Network{Bluesky})} {
			if errs.KindOf(err) != errs.Off {
				t.Errorf("the error is %v", err)
			}
		}
		if list, err := off.Accounts(w.ctx, kim); err != nil || len(list) != 1 {
			t.Errorf("the accounts are %v, %v", list, err)
		}
		w.ok(off.Remove(w.ctx, kim, Bluesky))
		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return off.Erase(tx, kim.User) }))
		if _, err := New(w.d, Options{}); err == nil {
			t.Error("the service needs no source of ids")
		}
	})
}
