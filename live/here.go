package live

import (
	"cmp"
	"maps"
	"slices"
	"time"

	"github.com/tamnd/learn3/id"
)

// Stay is how long a person counts as here after Come. An open page calls Come again before this time ends.
const Stay = 90 * time.Second

// visit is a person who is in a space now. The hub of each process knows all of them, because each one hears all calls of Come. The database never has them.
type visit struct {
	since, last time.Time
	word        string
}

// Visit is a person who is in a space now, with the word that came with them.
type Visit struct {
	Person id.ID
	Word   string
}

// Come says that a person looks at a space now. It works only while the hub runs.
func (h *Hub) Come(space, person id.ID) error {
	return h.Enter(space, person, "")
}

// Enter is Come with a word for what the person does there, as "read".
func (h *Hub) Enter(space, person id.ID, word string) error {
	return h.tell(message{Here: space, Person: person, Word: word})
}

// Quit says that a person is not in one space any more.
func (h *Hub) Quit(space, person id.ID) error {
	return h.tell(message{Here: space, Person: person, Away: true})
}

// Leave says that a person is in no space any more.
func (h *Hub) Leave(person id.ID) error {
	return h.tell(message{Person: person, Away: true})
}

// Here returns the people who are in a space now, with the one who is there for the longest time first. After the start of a process the list needs a moment until it is complete.
func (h *Hub) Here(space id.ID) (out []id.ID) {
	for _, x := range h.Visits(space) {
		out = append(out, x.Person)
	}
	return out
}

// Visits returns the same people as Here, in the same order, with their words.
func (h *Hub) Visits(space id.ID) (out []Visit) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	all, old := h.here[space], h.opt.Now().Add(-Stay)
	for _, p := range slices.SortedFunc(maps.Keys(all), func(a, b id.ID) int {
		return cmp.Or(all[a].since.Compare(all[b].since), cmp.Compare(a, b))
	}) {
		if x := all[p]; !x.last.Before(old) {
			out = append(out, Visit{p, x.word})
		}
	}
	return out
}

// Say sends a signal at once, about something that the database does not have, as a person who writes.
func (h *Hub) Say(s Signal) error {
	m, err := s.message()
	if err != nil {
		return err
	}
	return h.tell(m)
}

func (h *Hub) tell(m message) error {
	text, err := m.text()
	if err != nil {
		return err
	}
	return h.db.Tell(channel, text)
}

// come keeps a visit, and sometimes it takes the old ones away. The caller holds the lock.
func (h *Hub) come(space, person id.ID, word string) {
	now := h.opt.Now()
	old := now.Add(-Stay)
	if h.swept.Before(old) {
		h.swept = now
		h.sweep(func(_ id.ID, x visit) bool { return x.last.Before(old) })
	}
	if h.here[space] == nil {
		h.here[space] = map[id.ID]visit{}
	}
	x := h.here[space][person]
	if x.last.Before(old) {
		x.since = now
	}
	x.last, x.word = now, word
	h.here[space][person] = x
}

// quit forgets one visit. The caller holds the lock.
func (h *Hub) quit(space, person id.ID) {
	delete(h.here[space], person)
	if len(h.here[space]) == 0 {
		delete(h.here, space)
	}
}

// leave forgets where a person is. The caller holds the lock.
func (h *Hub) leave(person id.ID) {
	h.sweep(func(p id.ID, _ visit) bool { return p == person })
}

func (h *Hub) sweep(gone func(id.ID, visit) bool) {
	for space, all := range h.here {
		maps.DeleteFunc(all, gone)
		if len(all) == 0 {
			delete(h.here, space)
		}
	}
}
