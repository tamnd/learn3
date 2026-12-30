package progress

import (
	"context"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/ref"
)

// Tile says in one step how far a person is with a section. A page shows it as a small square, and a higher one is darker.
type Tile int

// The steps.
const (
	TileNone      Tile = iota // the person did not read it
	TileRead                  // the person read it
	TilePractised             // the person worked with at least half of its concepts
	TileKnown                 // the person can use at least four fifths of its concepts
)

// Tiles returns how far a person is with some sections. The caller gives each section with its concepts, because it has the book already. A section without a step is absent, and for a visitor the result is empty.
//
// What the person knows counts more than what they opened, so a section can be known before the person read it.
func (s *Service) Tiles(ctx context.Context, v access.Viewer, sections ...Section) (map[ref.Ref]Tile, error) {
	out := map[ref.Ref]Tile{}
	if !v.SignedIn() || len(sections) == 0 {
		return out, nil
	}
	refs := make([]ref.Ref, len(sections))
	var concepts []ref.Ref
	for i, x := range sections {
		refs[i] = x.Ref
		concepts = append(concepts, x.Concepts...)
	}
	read, err := s.WhenRead(ctx, v, refs...)
	if err != nil {
		return nil, err
	}
	states, err := s.States(ctx, v, concepts...)
	if err != nil {
		return nil, err
	}
	for _, x := range sections {
		_, done := read[x.Ref]
		if t := tile(done, x.Concepts, states); t != TileNone {
			out[x.Ref] = t
		}
	}
	return out, nil
}

func tile(read bool, concepts []ref.Ref, states map[ref.Ref]State) Tile {
	all, practised, known := len(concepts), 0, 0
	for _, c := range concepts {
		if states[c] >= Practised {
			practised++
		}
		if states[c] >= Known {
			known++
		}
	}
	switch {
	case all > 0 && known*5 >= all*4:
		return TileKnown
	case all > 0 && practised*2 >= all:
		return TilePractised
	case read:
		return TileRead
	}
	return TileNone
}
