package ui

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/tamnd/learn3/errs"
)

type asset struct {
	url  string
	kind string
	data []byte
	zip  []byte // data with gzip, nil when it does not get smaller
}

// The types are here and not from the system, because each system has another list.
var kinds = map[string]string{
	".css": "text/css; charset=utf-8", ".js": "text/javascript; charset=utf-8", ".svg": "image/svg+xml", ".txt": "text/plain; charset=utf-8",
	".woff2": "font/woff2", ".png": "image/png", ".json": "application/json", ".webmanifest": "application/manifest+json",
}

func (u *UI) addAsset(name string, data []byte) error {
	kind := kinds[path.Ext(name)]
	if kind == "" {
		return fmt.Errorf("ui: the file %s has no known type", name)
	}
	if u.assets[name] != nil {
		return fmt.Errorf("ui: two packages have a file %s", name)
	}
	sum := sha256.Sum256(data)
	ext := path.Ext(name)
	a := &asset{url: "/assets/" + strings.TrimSuffix(name, ext) + "." + hex.EncodeToString(sum[:6]) + ext, kind: kind, data: data}
	if ext != ".woff2" && ext != ".png" {
		var b bytes.Buffer
		z, _ := gzip.NewWriterLevel(&b, gzip.BestCompression) // the level is a valid one
		if _, err := z.Write(data); err != nil {
			return err
		}
		if err := z.Close(); err != nil {
			return err
		}
		if b.Len() < len(data) {
			a.zip = b.Bytes()
		}
	}
	u.assets[name], u.files[a.url] = a, a
	return nil
}

var cssURL = regexp.MustCompile(`url\("?([^":)]+)"?\)`)

// addAssets adds the files of a folder. A style can name another file, as url(font.woff2), so the styles come last and get the addresses with the hash.
func (u *UI) addAssets(files fs.FS) error {
	list, err := fs.ReadDir(files, ".")
	if err != nil {
		return err
	}
	slices.SortStableFunc(list, func(a, b fs.DirEntry) int { return order(a.Name()) - order(b.Name()) })
	for _, f := range list {
		if path.Ext(f.Name()) == ".sh" {
			continue
		}
		data, err := fs.ReadFile(files, f.Name())
		if err != nil {
			return err
		}
		if order(f.Name()) == 1 {
			var missing error
			data = cssURL.ReplaceAllFunc(data, func(m []byte) []byte {
				name := string(cssURL.FindSubmatch(m)[1])
				a := u.assets[name]
				if a == nil {
					missing = fmt.Errorf("ui: %s names the file %s, which does not exist", f.Name(), name)
					return m
				}
				return []byte(`url("` + a.url + `")`)
			})
			if missing != nil {
				return missing
			}
		}
		if err := u.addAsset(f.Name(), data); err != nil {
			return err
		}
	}
	return nil
}

func order(name string) int {
	if path.Ext(name) == ".css" {
		return 1
	}
	return 0
}

func (u *UI) serveAsset(w http.ResponseWriter, r *http.Request) error {
	a := u.files[r.URL.Path]
	if a == nil {
		return errs.New(errs.NotFound, "this file does not exist")
	}
	h := w.Header()
	h.Set("Content-Type", a.kind)
	h.Set("Cache-Control", "public, max-age=31536000, immutable")
	h.Set("Vary", "Accept-Encoding")
	data := a.data
	if a.zip != nil && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		h.Set("Content-Encoding", "gzip")
		data = a.zip
	}
	h.Set("Content-Length", fmt.Sprint(len(data)))
	_, _ = w.Write(data) // an error here means that the client left
	return nil
}
