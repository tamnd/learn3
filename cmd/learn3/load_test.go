package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tamnd/learn3/account"
	"github.com/tamnd/learn3/chat"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/id"
)

// The load of TestLoad: 10,000 people in groups of 50, each with one open page.
const (
	loadGroups = 200
	loadPeople = 50 // in each group
	loadOpen   = 5  // people of each group who have the topic open, so that their page also gets the text
)

// loadRates are the messages in each second, one after the other.
var loadRates = []int{25, 50, 100}

// member is a person of the load, with a page that is open.
type member struct {
	token string
	group *circle
	open  bool // the page shows the topic

	mu            sync.Mutex
	signals, news map[id.ID]time.Time // when the signal of a message came, and when its text came
	last          id.ID
	wake          chan bool
}

type circle struct {
	channel string
	topic   id.ID
	members []*member
}

// TestLoad opens 10,000 streams to one server and sends up to 100 messages each second. It measures how long a message needs to the pages of the others, and the memory of the server. It takes some minutes, so it runs only when LEARN3_MEASURE has the time for each speed, as 60s. It needs Linux and a limit of more than 10,000 open files.
func TestLoad(t *testing.T) {
	text := os.Getenv("LEARN3_MEASURE")
	if text == "" {
		t.Skip("set LEARN3_MEASURE to the time for each speed, as 60s")
	}
	long, err := time.ParseDuration(text)
	if err != nil {
		t.Fatal(err)
	}
	t.Run("sqlite", func(t *testing.T) { load(t, long, "sqlite:learn3.db") })
	t.Run("postgres", func(t *testing.T) {
		// The tests share one server, so each has few connections. This one has as many as a site that does not set the number.
		load(t, long, strings.Replace(dbtest.Address(t), "pool_max_conns=5", "pool_max_conns=20", 1))
	})
}

func load(t *testing.T, long time.Duration, database string) {
	where := []string{"--data", t.TempDir(), "--database", database}
	groups := crowd(t, where)
	server := launch(t, where...)
	defer server.kill()
	t.Logf("the server without streams: %s", server.use(t))

	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	var wg sync.WaitGroup
	defer wg.Wait()
	defer stop() // before the wait
	var ready, broken, faults atomic.Int64
	// fault shows the first errors only, because a server with too much work has thousands of them.
	fault := func(what string, err error) {
		if ctx.Err() == nil && faults.Add(1) <= 5 {
			t.Errorf("%s: %v", what, err)
		}
	}
	start := time.Now()
	gate := make(chan bool, 200) // people do not all come in the same moment
	for _, g := range groups {
		for _, m := range g.members {
			wg.Go(func() {
				gate <- true
				first := sync.OnceFunc(func() { ready.Add(1); <-gate })
				err := m.listen(ctx, server.base, first)
				first()
				if ctx.Err() == nil {
					broken.Add(1)
				}
				fault("a stream ended", err)
			})
		}
	}
	for ready.Load() < loadGroups*loadPeople {
		time.Sleep(10 * time.Millisecond)
	}
	for line := range strings.Lines(server.log.String()) {
		if strings.Contains(line, "status=404") || strings.Contains(line, "level=ERROR") || strings.Contains(line, "level=WARN") {
			t.Log(line)
		}
	}
	t.Logf("%d streams are open after %.1f s", ready.Load()-broken.Load(), time.Since(start).Seconds())
	time.Sleep(5 * time.Second)
	t.Logf("the server with the streams: %s", server.use(t))

	web := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: 2000}, Timeout: time.Minute}
	var asked atomic.Int64
	for _, g := range groups {
		for _, m := range g.members {
			if !m.open {
				continue
			}
			wg.Go(func() {
				for {
					select {
					case <-ctx.Done():
						return
					case <-m.wake:
					}
					asked.Add(1)
					if err := m.look(ctx, web, server.base); err != nil {
						fault("the new texts", err)
					}
				}
			})
			wg.Go(func() {
				// The page says each 40 seconds that the person is there.
				for wait := rand.N(40 * time.Second); ; wait = 40 * time.Second {
					select {
					case <-ctx.Done():
						return
					case <-time.After(wait):
					}
					if _, err := m.ask(ctx, web, http.MethodPost, server.base+"/chat/"+g.channel+"/here", "application/x-www-form-urlencoded", "topic="+g.topic.String()); err != nil {
						fault("the sign that a person is there", err)
					}
				}
			})
		}
	}

	for _, rate := range loadRates {
		asked.Store(0)
		before, own, clock := cpu(t, server.Process.Pid), cpu(t, os.Getpid()), time.Now()
		sent, answers := talk(ctx, t, web, server.base, groups, rate, long, fault)
		passed := time.Since(clock)
		used, own := cpu(t, server.Process.Pid)-before, cpu(t, os.Getpid())-own
		signals, news, lost := arrived(sent)
		for range 300 { // a server with too much work is late
			if lost == 0 {
				break
			}
			time.Sleep(100 * time.Millisecond)
			signals, news, lost = arrived(sent)
		}
		t.Logf("%d messages each second for %.0f s: %d messages, %d requests for new texts, %d signals", rate, passed.Seconds(), len(sent), asked.Load(), len(signals))
		t.Logf("  the answer to the writer:      %s", spread(answers))
		t.Logf("  the signal at the other pages: %s", spread(signals))
		t.Logf("  the text on the other pages:   %s", spread(news))
		t.Logf("  the server: %s, %.2f processors in use, and %.2f for the load", server.use(t), used.Seconds()/passed.Seconds(), own.Seconds()/passed.Seconds())
		if lost > 0 || faults.Load() > 0 {
			t.Errorf("%d times a page missed a message, and %d requests or streams had an error", lost, faults.Load())
		}
	}
}

// loaded is a message of the load.
type loaded struct {
	id    id.ID
	at    time.Time // before it left the writer
	group *circle
}

// talk sends messages for a time, and returns them with the times that the writers waited for the answer.
func talk(ctx context.Context, t *testing.T, web *http.Client, base string, groups []*circle, rate int, long time.Duration, fault func(string, error)) (sent []loaded, answers []time.Duration) {
	var mu sync.Mutex
	var writing sync.WaitGroup
	tick := time.NewTicker(time.Second / time.Duration(rate))
	defer tick.Stop()
	for start := time.Now(); time.Since(start) < long; {
		<-tick.C
		g := groups[rand.IntN(len(groups))]
		m := g.members[rand.IntN(len(g.members))]
		writing.Go(func() {
			at := time.Now()
			b, err := m.ask(ctx, web, http.MethodPost, base+"/api/v1/chat/"+g.channel+"/messages", "application/json", `{"topic":"`+g.topic.String()+`","text":"Is the rank of this matrix 2 or 3?"}`)
			took := time.Since(at)
			var made struct {
				ID id.ID `json:"id"`
			}
			if err == nil {
				err = json.Unmarshal(b, &made)
			}
			if err != nil {
				fault("a message", err)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			sent = append(sent, loaded{made.ID, at, g})
			answers = append(answers, took)
		})
	}
	writing.Wait()
	return sent, answers
}

// arrived returns how long the messages needed to the pages, and how many times a page does not have one.
func arrived(sent []loaded) (signals, news []time.Duration, lost int) {
	for _, s := range sent {
		for _, m := range s.group.members {
			m.mu.Lock()
			at, ok := m.signals[s.id]
			seen, has := m.news[s.id]
			m.mu.Unlock()
			if ok {
				signals = append(signals, at.Sub(s.at))
			}
			if has {
				news = append(news, seen.Sub(s.at))
			}
			if !ok || m.open && !has {
				lost++
			}
		}
	}
	return signals, news, lost
}

// crowd makes the people and their groups. The owners come in as real people do. The others are copies of them, because the hash of a password is slow on purpose.
func crowd(t *testing.T, where []string) []*circle {
	ctx := t.Context()
	var out bytes.Buffer
	if err := run(ctx, append([]string{"migrate"}, where...), none, nil, &out, &out); err != nil {
		t.Fatalf("learn3 migrate: %v\n%s", err, &out)
	}
	server := launch(t, where...)
	defer server.kill()
	w := new(writers)
	w.base.Store(&server.base)
	groups := make([]*circle, loadGroups)
	ids, err := id.NewSource(900, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	inside(t, where, func(s *site) {
		var owner id.ID
		var token string
		for i := range groups {
			if i%20 == 0 { // a person owns at most 20 groups
				p, err := s.Accounts.Add(ctx, fmt.Sprint("owner", i), "Owner", "a long secret of nobody", account.Member)
				if err != nil {
					t.Fatal(err)
				}
				if _, token, err = s.Accounts.NewToken(ctx, p.ID, "load", s.App.Scopes(), 1); err != nil {
					t.Fatal(err)
				}
				owner = p.ID
			}
			var made struct{ ID id.ID }
			w.must(t, token, "/groups", "", map[string]any{"name": fmt.Sprint("Circle ", i), "template": "circle"}, &made)
			var channel struct{ ID id.ID }
			w.must(t, token, "/groups/"+made.ID.String()+"/channels", "", map[string]any{"name": "Load", "kind": "chat"}, &channel)
			var first struct{ Topic id.ID }
			w.must(t, token, "/chat/"+channel.ID.String()+"/messages", "", map[string]any{"name": "Exercises", "text": "Hello"}, &first)
			g := &circle{channel: channel.ID.String(), topic: first.Topic}
			groups[i] = g
			err := s.db.Write(ctx, func(tx *db.Tx) error {
				g.members = nil // the function can run again
				for n := range loadPeople {
					m := &member{token: secret(), group: g, open: n < loadOpen, signals: map[id.ID]time.Time{}, news: map[id.ID]time.Time{}, wake: make(chan bool, 1)}
					g.members = append(g.members, m)
					person := owner
					if n > 0 {
						person = ids.Next()
						if _, err := tx.Exec("INSERT INTO account_user (id, handle, name, bio, html, picture, lang, role, approves, password, made, leaves, closed) SELECT CAST(? AS BIGINT), CAST(? AS TEXT), 'Member', bio, html, picture, lang, role, approves, password, made, leaves, closed FROM account_user WHERE id = ?", person, fmt.Sprintf("m%dx%d", i, n), owner); err != nil {
							return err
						}
						if _, err := tx.Exec("INSERT INTO group_member (id, grp, person, co) VALUES (?, ?, ?, 0)", ids.Next(), made.ID, person); err != nil {
							return err
						}
					}
					sum := sha256.Sum256([]byte(m.token))
					if _, err := tx.Exec("INSERT INTO account_session (id, hash, person, device, made, seen) VALUES (?, ?, ?, 'load', ?, ?)", ids.Next(), hex.EncodeToString(sum[:]), person, time.Now(), time.Now()); err != nil {
						return err
					}
				}
				_, err := tx.Exec("UPDATE group_group SET members = ? WHERE id = ?", loadPeople, made.ID)
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
		}
	})
	return groups
}

func secret() string { return fmt.Sprintf("%016x%016x", rand.Uint64(), rand.Uint64()) }

// listen reads the stream of the person until it ends. It calls ready after the first line of the server.
func (m *member) listen(ctx context.Context, base string, ready func()) error {
	c, err := new(net.Dialer).DialContext(ctx, "tcp", strings.TrimPrefix(base, "http://"))
	if err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer func() { stop(); _ = c.Close() }()
	if _, err := fmt.Fprintf(c, "GET /api/v1/stream HTTP/1.1\r\nHost: learn3\r\nAuthorization: Bearer %s\r\n\r\n", m.token); err != nil {
		return err
	}
	r := bufio.NewReaderSize(c, 1024)
	for {
		line, err := r.ReadSlice('\n')
		if err != nil {
			return err
		}
		if bytes.HasPrefix(line, []byte("HTTP/1.1 ")) && !bytes.HasPrefix(line[9:], []byte("200")) {
			head := string(line)
			_ = c.SetReadDeadline(time.Now().Add(time.Second))
			rest, _ := io.ReadAll(r)
			return fmt.Errorf("the server says %s%s", head, rest)
		}
		line, ok := bytes.CutPrefix(line, []byte("data: "))
		if !ok {
			continue
		}
		now := time.Now()
		var frame struct {
			Kind string      `json:"kind"`
			Data chat.Signal `json:"data"`
		}
		if err := json.Unmarshal(line, &frame); err != nil {
			return err
		}
		switch frame.Kind {
		case "ready":
			ready()
		case chat.SignalKind:
			m.mu.Lock()
			m.signals[frame.Data.Message] = now
			m.mu.Unlock()
			if m.open && frame.Data.Topic == m.group.topic {
				select {
				case m.wake <- true:
				default: // the page asks already
				}
			}
		}
	}
}

var shown = regexp.MustCompile(`id="m([0-9a-z]{13})"`)

// look asks for the new messages, as the script of the page does after a signal.
func (m *member) look(ctx context.Context, web *http.Client, base string) error {
	b, err := m.ask(ctx, web, http.MethodGet, fmt.Sprintf("%s/topics/%v/since?after=%v&answer=1&seen=1", base, m.group.topic, max(m.last, m.group.topic)), "", "")
	if err != nil {
		return err
	}
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, x := range shown.FindAllSubmatch(b, -1) {
		n, err := id.Parse(string(x[1]))
		if err != nil {
			return err
		}
		if _, ok := m.news[n]; !ok {
			m.news[n] = now
		}
		m.last = max(m.last, n)
	}
	return nil
}

func (m *member) ask(ctx context.Context, web *http.Client, method, address, kind, body string) ([]byte, error) {
	r, err := http.NewRequestWithContext(ctx, method, address, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	r.Header.Set("Authorization", "Bearer "+m.token)
	if kind != "" {
		r.Header.Set("Content-Type", kind)
	}
	resp, err := web.Do(r)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err == nil && resp.StatusCode/100 != 2 {
		err = fmt.Errorf("%s %s: %d %.200s", method, address, resp.StatusCode, b)
	}
	return b, err
}

// use returns the memory of the server.
func (c *child) use(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", c.Process.Pid))
	if err != nil {
		t.Fatal(err)
	}
	var now, most int
	for line := range strings.Lines(string(b)) {
		_, _ = fmt.Sscanf(line, "VmRSS: %d kB", &now)
		_, _ = fmt.Sscanf(line, "VmHWM: %d kB", &most)
	}
	return fmt.Sprintf("%d MB of memory, %d MB at most", now>>10, most>>10)
}

// cpu returns the processor time of a program until now.
func cpu(t *testing.T, pid int) time.Duration {
	t.Helper()
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		t.Fatal(err)
	}
	_, rest, _ := strings.Cut(string(b), ") ") // the name of the program can have spaces
	f := strings.Fields(rest)
	var user, system int
	if _, err := fmt.Sscan(f[11]+" "+f[12], &user, &system); err != nil {
		t.Fatal(err)
	}
	return time.Duration(user+system) * time.Second / 100
}

func spread(list []time.Duration) string {
	if len(list) == 0 {
		return "nothing"
	}
	slices.Sort(list)
	at := func(part float64) int64 { return list[int(part*float64(len(list)-1))].Milliseconds() }
	return fmt.Sprintf("median %d ms, p95 %d ms, p99 %d ms, at most %d ms", at(0.5), at(0.95), at(0.99), at(1))
}
