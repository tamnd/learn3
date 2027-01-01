package full

import (
	"html/template"
	"net/http"

	"github.com/tamnd/learn3/chat/chatweb"
	"github.com/tamnd/learn3/discuss/discussweb"
	"github.com/tamnd/learn3/group"
	"github.com/tamnd/learn3/group/groupweb"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/meet/meetweb"
	"github.com/tamnd/learn3/post/postweb"
)

// circle joins what is new in the channels of a group and in the learning of its people, for the page of the group. The pages of a feature that the site does not have are nil.
type circle struct {
	talks     *chatweb.Web // made after the pages of the groups, and there when the first page is asked for
	questions *discussweb.Web
	posts     *postweb.Web
	meetings  *meetweb.Web
}

// atMost is how many things of each kind the page has.
const atMost = 3

func (x *circle) news(r *http.Request, people []id.ID, channels []group.Channel) (out groupweb.News, err error) {
	names := map[id.ID]string{}
	kinds := map[string][]id.ID{}
	for _, c := range channels {
		if c.Kind == talks.Name {
			names[c.ID] = c.Name
		}
		kinds[c.Kind] = append(kinds[c.Kind], c.ID)
	}
	add := func(to *template.HTML, part func() (template.HTML, error)) {
		if err != nil {
			return
		}
		var h template.HTML
		h, err = part()
		*to += h
	}
	if x.talks != nil {
		add(&out.Main, func() (template.HTML, error) { return x.talks.Latest(r, atMost, names) })
	}
	if x.questions != nil {
		add(&out.Main, func() (template.HTML, error) { return x.questions.Open(r, atMost, kinds[forums.Name]...) })
	}
	if x.posts != nil && len(people) > 0 {
		add(&out.Main, func() (template.HTML, error) { return x.posts.Understood(r, people, atMost) })
	}
	if x.meetings != nil {
		add(&out.Side, func() (template.HTML, error) { return x.meetings.First(r, kinds[schedules.Name]...) })
	}
	return out, err
}
