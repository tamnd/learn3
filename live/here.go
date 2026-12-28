package live

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"time"

	"github.com/tamnd/learn3/id"
)

// Stay is how long a person counts as here after Come. An open page calls Come again before this time ends.
const Stay = 90 * time.Second

// visit is a person who is in a space now. The hub of each process knows all of them, because each one hears all calls of Come. The database never has them.
type visit struct{ since, last time.Time }

// Come says that a person looks at a space now. It works only while the hub runs.
func (h *Hub) Come(ctx context.Context, space, person id.ID) error {
	return h.tell(ctx, message{Here: space, Person: person})
}

// Leave says that a person is in no space any more.
func (h *Hub) Leave(ctx context.Context, person id.ID) error {
	return h.tell(ctx, message{Person: person, Away: true})
}

// Here returns the people who are in a space now, with the one who is there for the longest time first. After the start of a process the list needs a moment until it is complete.
func (h *Hub) Here(space id.ID) []id.ID {
	h.mu.RLock()
	defer h.mu.RUnlock()
	all, old := h.here[space], h.opt.Now().Add(-Stay)
	return slices.DeleteFunc(slices.SortedFunc(maps.Keys(all), func(a, b id.ID) int {
		return cmp.Or(all[a].since.Compare(all[b].since), cmp.Compare(a, b))
	}), func(p id.ID) bool { return all[p].last.Before(old) })
}

// Say sends a signal at once, about something that the database does not have, as a person who writes.
func (h *Hub) Say(ctx context.Context, s Signal) error {
	m, err := s.message()
	if err != nil {
		return err
	}
	return h.tell(ctx, m)
}

func (h *Hub) tell(ctx context.Context, m message) error {
	text, err := m.text()
	if err != nil {
		return err
	}
	return h.db.Tell(ctx, channel, text)
}

// come keeps a visit, and sometimes it takes the old ones away. The caller holds the lock.
func (h *Hub) come(space, person id.ID) {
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
	x.last = now
	h.here[space][person] = x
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
