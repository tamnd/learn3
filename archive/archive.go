// Package archive writes the zip file with the data of one person.
//
// Each feature gets a folder of its own. At the end there is a page with links to all files, so a person can read the export with a browser and nothing else.
package archive

import (
	"archive/zip"
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"path"
	"time"
)

// Archive is an export that is being written.
type Archive struct {
	zip   *zip.Writer
	at    time.Time
	files []string
}

// New starts an archive. Call Close at the end.
func New(w io.Writer) *Archive {
	return &Archive{zip: zip.NewWriter(w), at: time.Now().UTC()}
}

// Folder returns the folder of one feature.
func (a *Archive) Folder(name string) *Folder { return &Folder{a, name} }

func (a *Archive) create(name string) (io.Writer, error) {
	return a.zip.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: a.at})
}

var index = template.Must(template.New("index").Parse(`<!doctype html>
<html lang="en">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width">
<title>Your data from {{.Site}}</title>
<style>body{font:1rem/1.5 system-ui,sans-serif;max-width:40rem;margin:2rem auto;padding:0 1rem}</style>
<h1>Your data from {{.Site}}</h1>
<p>Made at {{.At.Format "2006-01-02 15:04"}} UTC. Each feature has its own folder.</p>
<ul>
{{range .Files}}<li><a href="{{.}}">{{.}}</a></li>
{{else}}<li>There is no data.</li>
{{end}}</ul>
</html>
`))

// Close writes the page with the links and ends the zip file. It does not close the writer below it.
func (a *Archive) Close(site string) error {
	w, err := a.create("index.html")
	if err != nil {
		return err
	}
	err = index.Execute(w, map[string]any{"Site": site, "At": a.at, "Files": a.files})
	return cmp.Or(err, a.zip.Close())
}

// Folder takes the files of one feature.
type Folder struct {
	a   *Archive
	dir string
}

// Create starts a file. Write the whole file before the next call.
func (f *Folder) Create(name string) (io.Writer, error) {
	if name == "." || !fs.ValidPath(name) {
		return nil, fmt.Errorf("archive: %q is not a name for a file", name)
	}
	full := path.Join(f.dir, name)
	w, err := f.a.create(full)
	if err == nil {
		f.a.files = append(f.a.files, full)
	}
	return w, err
}

// JSON writes a value as a JSON file that a person can read.
func (f *Folder) JSON(name string, v any) error {
	w, err := f.Create(name)
	if err != nil {
		return err
	}
	return json.MarshalWrite(w, v, json.Deterministic(true), jsontext.WithIndent("  "))
}

// Text writes a text file.
func (f *Folder) Text(name, text string) error {
	w, err := f.Create(name)
	if err != nil {
		return err
	}
	_, err = io.WriteString(w, text)
	return err
}
