package ui

import "github.com/tamnd/learn3/access"

// Faces is some people in a small place. A page shows it with {{template "faces" .}}.
type Faces struct {
	People []access.Person
	More   int // how many of them have no face on the page
}

// maxFaces is how many people have a face.
const maxFaces = 6

// Add puts a person after the others.
func (f *Faces) Add(p access.Person) {
	if len(f.People) < maxFaces {
		f.People = append(f.People, p)
	} else {
		f.More++
	}
}
