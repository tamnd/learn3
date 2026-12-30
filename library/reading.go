package library

import (
	"context"
	"slices"

	"github.com/tamnd/learn3/ref"
)

// Reading says how far a person is in a volume.
type Reading struct {
	Volume ref.Ref
	Read   int // the numbered sections that they read
	All    int // the numbered sections of the volume

	// Next is the numbered section to go on with: the first one after the last page that they read, or an earlier one that they left out. It is zero when they read all.
	Next ref.Ref
}

// Reading returns the volumes that a person reads. The sections are those that they read, the last one first, and the volumes have the same order. Old names count, and a section that is gone does not.
func (s *Service) Reading(ctx context.Context, sections []ref.Ref) ([]Reading, error) {
	found, err := s.Find(ctx, sections, "")
	if err != nil {
		return nil, err
	}
	editions, places := map[string]*Edition{}, map[ref.Ref][]Place{}
	read, last := map[ref.Ref]bool{}, map[ref.Ref]string{}
	var out []Reading
	for _, x := range sections {
		f, ok := found[x]
		if !ok || f.Gone != "" {
			continue
		}
		subject := f.Ref.Subject()
		e := editions[subject]
		if e == nil {
			if e, err = s.Current(ctx, subject); err != nil {
				return nil, err
			}
			editions[subject] = e
		}
		p, ok := e.Section(f.Name)
		if !ok {
			continue
		}
		read[ref.Ref{Kind: ref.Section, Key: subject + "/" + p.Section.Path}] = true
		v := ref.Ref{Kind: ref.Volume, Key: subject + "/" + p.Volume.Code}
		if places[v] != nil {
			continue
		}
		all := 0
		for i := range p.Volume.Chapters {
			c := &p.Volume.Chapters[i]
			for j := range c.Sections {
				places[v] = append(places[v], Place{Volume: p.Volume, Chapter: c, Section: &c.Sections[j]})
			}
			all += len(Steps(c))
		}
		last[v] = p.Section.Path
		out = append(out, Reading{Volume: v, All: all})
	}
	for i := range out {
		r := &out[i]
		all := places[r.Volume]
		start := slices.IndexFunc(all, func(p Place) bool { return p.Section.Path == last[r.Volume] })
		for k := range all {
			p := all[(start+1+k)%len(all)]
			if !numbered(p.Section) {
				continue
			}
			here := ref.Ref{Kind: ref.Section, Key: r.Volume.Subject() + "/" + p.Section.Path}
			switch {
			case read[here]:
				r.Read++
			case r.Next.IsZero():
				r.Next = here
			}
		}
	}
	return out, nil
}
