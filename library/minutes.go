package library

import (
	"context"
	"math"
	"strings"
	"time"

	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/library/pack"
)

// How fast a person reads mathematics. A page says a time so that a person can plan a day, and nobody measures it.
const (
	aWord    = time.Minute / 180
	aFormula = 20 * time.Second // for a formula on its own line
)

// Minutes returns how many minutes each section of a volume takes, by its path. A section with a text has at least one. The times come from the text in the language of the source, so they are the same in each language. The service counts a volume one time for each edition.
func (s *Service) Minutes(ctx context.Context, e *Edition, volume string) (map[string]int, error) {
	v := e.volumes[volume]
	if v == nil {
		return nil, errs.New(errs.NotFound, "there is no such volume")
	}
	e.mu.Lock()
	out := e.minutes[volume]
	e.mu.Unlock()
	if out != nil {
		return out, nil
	}
	out = map[string]int{}
	err := s.db.Read(ctx, func(tx *db.Tx) error {
		clear(out)
		for i := range v.Chapters {
			for j := range v.Chapters[i].Sections {
				path := v.Chapters[i].Sections[j].Path
				b, err := file(tx, e.ID, pack.SectionFile(e.source(), path))
				if errs.KindOf(err) == errs.NotFound {
					continue
				}
				if err != nil {
					return err
				}
				if t := readingTime(string(b)); t > 0 {
					out[path] = max(1, int(math.Round(t.Minutes())))
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.minutes == nil {
		e.minutes = map[string]map[string]int{}
	}
	e.minutes[volume] = out
	return out, nil
}

// readingTime says how long a text takes. A formula in a line counts as one word.
func readingTime(text string) (sum time.Duration) {
	for text != "" {
		words, rest, tagged := strings.Cut(text, "<")
		sum += time.Duration(len(strings.Fields(words))) * aWord
		if !tagged {
			break
		}
		tag, after, _ := strings.Cut(rest, ">")
		text = after
		switch name, _, _ := strings.Cut(tag, " "); {
		case name == "math":
			sum += aWord
			_, text, _ = strings.Cut(text, "</math>")
		case strings.Contains(tag, `class="display"`):
			sum += aFormula
		}
	}
	return sum
}
