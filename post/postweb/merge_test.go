package postweb

import (
	"fmt"
	"strings"
	"testing"

	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/post"
)

// A page of a feed has the things of all lists down to the place that each of them knows, and the next page starts there.
func TestMerge(t *testing.T) {
	posts := func(ids ...id.ID) (list []item) {
		for _, x := range ids {
			list = append(list, item{Post: post.Post{ID: x}})
		}
		return list
	}
	others := func(ids ...id.ID) (list []Thing) {
		for _, x := range ids {
			list = append(list, Thing{Order: x, Other: "other"})
		}
		return list
	}
	many := make([]id.ID, mostThings)
	for i := range many {
		many[i] = id.ID(100 - i)
	}
	for _, c := range []struct {
		name  string
		posts []item
		next  id.ID
		more  []Thing
		last  id.ID
		want  string
	}{
		{"nothing", nil, 0, nil, 0, ", then 0"},
		{"both end", posts(9, 4), 0, others(7, 2), 0, "9 7o 4 2o, then 0"},
		{"more posts", posts(9, 6), 6, others(7, 2), 0, "9 7o 6, then 6"},
		{"more of the others", posts(9, 1), 0, others(7, 3), 3, "9 7o 3o, then 3"},
		{"more of both", posts(9, 6), 6, others(8, 7), 7, "9 8o 7o, then 7"},
		{"only others", nil, 0, others(7, 3), 0, "7o 3o, then 0"},
	} {
		list, next := merge(c.posts, c.next, c.more, c.last)
		var out []string
		for _, p := range list {
			one := fmt.Sprint(int64(p.ID))
			if p.Other != "" {
				one += "o"
			}
			out = append(out, one)
		}
		if got := fmt.Sprintf("%s, then %d", strings.Join(out, " "), int64(next)); got != c.want {
			t.Errorf("%s: %s, not %s", c.name, got, c.want)
		}
	}
	list, next := merge(posts(many...), 0, others(200), 0)
	if len(list) != mostThings || next != list[mostThings-1].ID || next != many[mostThings-2] {
		t.Errorf("a long page has %d things and ends at %d", len(list), int64(next))
	}
}
