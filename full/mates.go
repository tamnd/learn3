package full

import (
	"cmp"
	"context"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/account"
	"github.com/tamnd/learn3/group"
	"github.com/tamnd/learn3/id"
)

// mates says who are friends: two people who follow each other, and the members of one group.
type mates struct {
	accounts *account.Service
	groups   *group.Service // nil when the site does not have it
}

const (
	familiar = 50 // the members of a group in which people know each other
	listed   = 50 // friends on one page
)

// friends reports whether one person can send something to the other.
func (m mates) friends(ctx context.Context, from, to id.ID) (bool, error) {
	if blocked, err := m.accounts.Blocks(ctx, from, to); err != nil || blocked {
		return false, err
	}
	if m.groups != nil {
		if yes, err := m.groups.Together(ctx, from, to); err != nil || yes {
			return yes, err
		}
	}
	both, err := m.accounts.Mutual(ctx, from)
	return slices.Contains(both, to), err
}

// list returns the friends of the viewer in the order of their names. A person in a large group is not in it, and the viewer can write their user name.
func (m mates) list(r *http.Request) ([]access.Person, error) {
	ctx, me := r.Context(), access.From(r.Context()).User
	ids, err := m.accounts.Mutual(ctx, me)
	if err != nil {
		return nil, err
	}
	if m.groups != nil {
		more, err := m.groups.Mates(ctx, me, familiar)
		if err != nil {
			return nil, err
		}
		ids = append(ids, more...)
	}
	hidden, err := m.accounts.Hidden(ctx, me)
	if err != nil {
		return nil, err
	}
	ids = slices.DeleteFunc(ids, func(x id.ID) bool { return slices.Contains(hidden, x) })
	all, err := m.accounts.People(ctx, ids)
	people := slices.SortedFunc(maps.Values(all), func(a, b access.Person) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.Handle, b.Handle))
	})
	people = slices.DeleteFunc(people, func(p access.Person) bool { return p.Gone || p.Bot })
	return people[:min(listed, len(people))], err
}
