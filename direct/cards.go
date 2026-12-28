package direct

import (
	"context"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// URL returns the address of a conversation. It leads to the messages, or to the request.
func URL(space id.ID) string { return "/direct/" + space.String() }

// Kinds returns the kind of a conversation.
func (s *Service) Kinds() []ref.Kind { return []ref.Kind{ref.Conversation} }

// Resolve makes cards for the conversations and the requests of the viewer. Nobody else gets one.
func (s *Service) Resolve(ctx context.Context, v access.Viewer, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
	var ids []id.ID
	for _, r := range refs {
		if i, ok := r.ID(); ok {
			ids = append(ids, i)
		}
	}
	if len(ids) == 0 || !v.SignedIn() {
		return nil, nil
	}
	var rows []mine
	if err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		rows, err = tx.All[mine]("SELECT "+columns+from+"WHERE s.id {{in ids}} AND m.state <> ?", v.User, db.List(ids), Refused)
		return err
	}); err != nil {
		return nil, err
	}
	list, err := s.show(ctx, v, rows, 0)
	out := make(map[ref.Ref]ref.Card, len(list))
	for _, c := range list {
		if name := c.Name(); name != "" {
			x := ref.Of(ref.Conversation, c.ID)
			out[x] = ref.Card{Ref: x, Title: name, URL: URL(c.ID)}
		}
	}
	return out, err
}
