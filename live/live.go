// Package live tells open pages that something changed.
//
// A signal says only what changed and where, as "there is a new message in this channel". It has no text of a person. The page then asks for the new things with a normal request, and that request checks the rights. So a lost signal does no harm, and the server does not have to keep old signals: a page that comes back asks for everything after the last thing that it has.
//
//	hub := live.NewHub(d, live.Options{})
//	go hub.Run(ctx)
//	m.Page("GET /stream", hub.Serve, httpx.Member())
//
//	err := live.Send(tx, live.Signal{Person: person, Kind: "notify"})
//
// A browser reads the stream with EventSource. Each message is JSON with the field kind. The first one has the kind "ready", and it means that the page must look once, because it can have missed something.
package live

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"sync"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
)

// channel is the name for db.Tx.Tell.
const channel = "live"

const (
	queue    = 64               // signals that wait for one stream
	quiet    = 25 * time.Second // a proxy can close a connection that is quiet for longer, often after 60 seconds
	patience = 10 * time.Second // for one write to a browser
	life     = time.Hour        // after it the browser comes back and shows again who it is
)

// Signal says that something changed.
type Signal struct {
	Person id.ID  // for the streams of one person
	Space  id.ID  // for the streams of everybody who belongs to a space. The page gets it too
	Kind   string // what changed, as "notify"
	Data   any    // what the page needs to know where to look, as the id of a topic. Do not put a text of a person into it
}

// message is what goes from one process to the others.
type message struct {
	Person  id.ID          `json:"person,omitzero"`
	Space   id.ID          `json:"space,omitzero"`
	Session id.ID          `json:"session,omitzero"`
	Frame   jsontext.Value `json:"frame,omitzero"` // empty for the end of streams

	Here id.ID  `json:"here,omitzero"` // the person is in this space now
	Word string `json:"word,omitzero"` // what the person does there
	Away bool   `json:"away,omitzero"` // the person is not in the space any more, and without a space in none
}

// frame is what the browser gets.
type frame struct {
	Kind  string `json:"kind"`
	Space id.ID  `json:"space,omitzero"`
	Data  any    `json:"data,omitzero"`
}

// message returns the signal for the other processes.
func (s Signal) message() (message, error) {
	f, err := json.Marshal(frame{s.Kind, s.Space, s.Data})
	if err != nil {
		return message{}, fmt.Errorf("live: the signal %q: %w", s.Kind, err)
	}
	return message{Person: s.Person, Space: s.Space, Frame: f}, nil
}

// Send sends a signal when the transaction commits.
func Send(tx *db.Tx, s Signal) error {
	m, err := s.message()
	if err != nil {
		return err
	}
	return tell(tx, m)
}

// End ends the streams of a person when the transaction commits. The browser comes back a moment later, and then it has the rights of that moment. Call it when a person can read less or more than before, as after they leave a group.
func End(tx *db.Tx, person id.ID) error { return tell(tx, message{Person: person}) }

// EndSpace ends the streams of everybody who belongs to a space when the transaction commits. Call it when the space goes away.
func EndSpace(tx *db.Tx, space id.ID) error { return tell(tx, message{Space: space}) }

// EndSession ends the streams of one session when the transaction commits.
func EndSession(tx *db.Tx, session id.ID) error { return tell(tx, message{Session: session}) }

func tell(tx *db.Tx, m message) error {
	text, err := m.text()
	if err != nil {
		return err
	}
	return tx.Tell(channel, text)
}

func (m message) text() (string, error) {
	b, err := json.Marshal(m)
	if err != nil {
		return "", err
	}
	if len(b) > db.MaxTell {
		return "", fmt.Errorf("live: a signal with %d bytes is too long", len(b))
	}
	return string(b), nil
}

// Options has the settings of a hub. The zero value is good.
type Options struct {
	Log *slog.Logger

	// Viewer says who asks, when the stream already hears the signals about the person. So a right that ends in this moment cannot stay in the stream. When it is nil, the viewer in the context is used.
	Viewer func(*http.Request) (access.Viewer, error)

	// PerPerson is how many streams a person can have, 20 when zero. The pages of one browser share one stream.
	PerPerson int

	Now func() time.Time
}

// Hub brings signals to the open streams of this process.
type Hub struct {
	db  *db.DB
	opt Options

	mu       sync.RWMutex
	on       bool
	people   map[id.ID]map[*stream]bool
	spaces   map[id.ID]map[*stream]bool
	sessions map[id.ID]map[*stream]bool

	here  map[id.ID]map[id.ID]visit // by space and person
	swept time.Time
}

// stream is one browser. The hub closes gone and never closes frames, because it can be sending.
type stream struct {
	viewer access.Viewer
	frames chan []byte
	gone   chan struct{}
	slow   bool // set before gone closes
}

// NewHub returns a hub. It takes streams when Run runs.
func NewHub(d *db.DB, opt Options) *Hub {
	if opt.Log == nil {
		opt.Log = slog.Default()
	}
	if opt.PerPerson == 0 {
		opt.PerPerson = 20
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	return &Hub{
		db: d, opt: opt, here: map[id.ID]map[id.ID]visit{},
		people: map[id.ID]map[*stream]bool{}, spaces: map[id.ID]map[*stream]bool{}, sessions: map[id.ID]map[*stream]bool{},
	}
}

// Run hears signals until the context ends, and then it ends all streams. When the database breaks the connection, the streams end too, because signals are lost, and the browsers come back.
func (h *Hub) Run(ctx context.Context) error {
	for {
		err := h.db.Hear(ctx, channel, h.start, h.hear)
		h.stop()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		h.opt.Log.WarnContext(ctx, "live: the database does not send signals, and the hub tries again", "err", err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second + rand.N(2*time.Second)):
		}
	}
}

func (h *Hub) start() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.on = true
}

func (h *Hub) stop() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.on = false
	for _, set := range h.people {
		for s := range set {
			h.end(s)
		}
	}
}

// Running reports whether the hub takes streams.
func (h *Hub) Running() bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.on
}

// Count returns the number of open streams in this process.
func (h *Hub) Count() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	n := 0
	for _, set := range h.people {
		n += len(set)
	}
	return n
}

func (h *Hub) hear(text string) {
	var m message
	if err := json.Unmarshal([]byte(text), &m); err != nil {
		h.opt.Log.Error("live: a signal that nobody can read", "err", err)
		return
	}
	if m.Here != 0 {
		h.mu.Lock()
		defer h.mu.Unlock()
		if m.Away {
			h.quit(m.Here, m.Person)
		} else {
			h.come(m.Here, m.Person, m.Word)
		}
		return
	}
	if m.Frame == nil {
		h.mu.Lock()
		defer h.mu.Unlock()
		if m.Person != 0 {
			h.leave(m.Person)
		}
		if m.Away {
			return
		}
		for _, set := range []map[*stream]bool{h.people[m.Person], h.spaces[m.Space], h.sessions[m.Session]} {
			for s := range set {
				h.end(s)
			}
		}
		return
	}
	var slow []*stream
	h.mu.RLock()
	b := line(m.Frame)
	for s := range h.people[m.Person] {
		if !s.put(b) {
			slow = append(slow, s)
		}
	}
	for s := range h.spaces[m.Space] {
		// A stream of the person already has it.
		if s.viewer.User != m.Person && !s.put(b) {
			slow = append(slow, s)
		}
	}
	h.mu.RUnlock()
	if len(slow) == 0 {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, s := range slow {
		s.slow = true
		h.end(s)
	}
}

func line(b []byte) []byte {
	return append(append([]byte("data: "), b...), "\n\n"...)
}

// put reports whether the queue of the stream had a place.
func (s *stream) put(b []byte) bool {
	select {
	case s.frames <- b:
		return true
	default:
		return false
	}
}

func add(m map[id.ID]map[*stream]bool, key id.ID, s *stream) {
	if key == 0 {
		return
	}
	if m[key] == nil {
		m[key] = map[*stream]bool{}
	}
	m[key][s] = true
}

func drop(m map[id.ID]map[*stream]bool, key id.ID, s *stream) {
	delete(m[key], s)
	if len(m[key]) == 0 {
		delete(m, key)
	}
}

// end takes a stream out of the hub. The caller holds the lock.
func (h *Hub) end(s *stream) {
	if !h.people[s.viewer.User][s] {
		return
	}
	drop(h.people, s.viewer.User, s)
	drop(h.sessions, s.viewer.Session, s)
	for _, x := range s.viewer.Spaces {
		drop(h.spaces, x, s)
	}
	close(s.gone)
}

// join puts a new stream into the hub. It hears only what is for the person, and enter adds the spaces.
func (h *Hub) join(v access.Viewer) (*stream, error) {
	v.Spaces = nil
	s := &stream{viewer: v, frames: make(chan []byte, queue), gone: make(chan struct{})}
	h.mu.Lock()
	defer h.mu.Unlock()
	switch {
	case !h.on:
		return nil, errs.New(errs.Off, "this process sends no signals now")
	case len(h.people[v.User]) >= h.opt.PerPerson:
		return nil, errs.Later(time.Minute, "you have too many open pages")
	}
	add(h.people, v.User, s)
	add(h.sessions, v.Session, s)
	return s, nil
}

func (h *Hub) enter(s *stream, spaces []id.ID) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.people[s.viewer.User][s] {
		return // it ended in the meantime
	}
	s.viewer.Spaces = spaces
	for _, x := range spaces {
		add(h.spaces, x, s)
	}
}

// Serve answers with the stream of the viewer in the context. It returns an error only before it writes something.
func (h *Hub) Serve(w http.ResponseWriter, r *http.Request) error {
	v := access.From(r.Context())
	if !v.SignedIn() {
		return errs.New(errs.SignIn, "sign in first")
	}
	s, err := h.join(v)
	if err != nil {
		return err
	}
	defer func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.end(s)
	}()
	if h.opt.Viewer != nil {
		again, err := h.opt.Viewer(r)
		if err != nil {
			return err
		}
		if again.User != v.User || again.Session != v.Session {
			return errs.New(errs.SignIn, "sign in first")
		}
		v = again
	}
	h.enter(s, v.Spaces)

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no") // nginx sends each signal at once
	c := http.NewResponseController(w)
	write := func(b []byte) bool {
		// A server that does not know deadlines, as one in a test, works without them.
		_ = c.SetWriteDeadline(time.Now().Add(patience))
		_, err := w.Write(b)
		return err == nil && c.Flush() == nil
	}
	// The browsers come back at different times after a restart.
	hello := fmt.Appendf(nil, "retry: %d\ndata: {\"kind\":\"ready\"}\n\n", 1000+rand.IntN(5000))
	if !write(hello) {
		return nil
	}
	keep := time.NewTicker(quiet)
	defer keep.Stop()
	old := time.NewTimer(life - rand.N(life/6))
	defer old.Stop()
	for {
		b := []byte(": keep\n\n")
		select {
		case b = <-s.frames:
		case <-keep.C:
		case <-r.Context().Done():
			return nil
		case <-s.gone:
			if !s.slow {
				_ = c.SetWriteDeadline(time.Time{}) // the connection can have other requests
			}
			return nil
		case <-old.C:
			_ = c.SetWriteDeadline(time.Time{})
			return nil
		}
		if !write(b) {
			return nil
		}
	}
}
