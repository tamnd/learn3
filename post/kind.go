package post

import (
	"context"
	"encoding/json/v2"
	"unicode/utf8"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/ref"
)

// Kind says what a post is. It is empty for a text about anything.
type Kind string

// The kinds with a place in the books.
const (
	Understood Kind = "understood" // what the author understood of a section, in one or two sentences
	Finished   Kind = "finished"   // a chapter or a book that the author read to its end. The text can be empty
)

// MaxSentence is the largest number of characters in a post of the kind Understood.
const MaxSentence = 500

// Facts are the numbers of a finished chapter or book. They stay as they were on the day of the post.
type Facts struct {
	Tiles     string `json:"tiles"` // one digit from 0 to 3 for each section, as the template function "tiles" shows them
	Sections  int    `json:"sections"`
	Exercises int    `json:"exercises"` // that the author tried
	Concepts  int    `json:"concepts"`
	Days      int    `json:"days,omitzero"` // from the first section to the last one
}

// sort checks the kind of a new post, and returns the numbers of the thing that the author finished.
func (s *Service) sort(ctx context.Context, v access.Viewer, n Draft, text string) (string, error) {
	switch n.Kind {
	case "":
		return "", nil
	case Understood, Finished:
	default:
		return "", errs.Field("kind", "the kind of a post is understood or finished, or it has none")
	}
	if n.ReplyTo != 0 || n.Quote != 0 || n.Poll != nil {
		return "", errs.Field("kind", "a reply, a quote and a post with a poll have no kind")
	}
	if n.Kind == Understood {
		if n.About.Kind != ref.Section {
			return "", errs.Field("about", "choose the section that you write about")
		}
		return "", sentence(text)
	}
	f, err := s.Done(ctx, v, n.About)
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(f)
	return string(b), err
}

// sentence checks the text of a post of the kind Understood.
func sentence(text string) error {
	if text == "" {
		return errs.Field("text", "the post is empty")
	}
	if n := utf8.RuneCountInString(text); n > MaxSentence {
		return errs.Field("text", "write at most %d characters about what you understood, and this has %d", MaxSentence, n)
	}
	return nil
}

func (p row) facts() *Facts {
	if p.Facts == "" {
		return nil
	}
	var f Facts
	_ = json.Unmarshal([]byte(p.Facts), &f) // sort made it
	return &f
}
