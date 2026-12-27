// Package blob keeps files that people upload.
//
// A Store keeps bytes under the hash of the content. Pictures is on top of it: it checks a picture, writes it again without the place and the camera, and knows who uploaded it. A feature stores the id of a picture in its own table and decides who may see it.
package blob

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"sync"
	"time"
)

// Info is what a store knows about a file.
type Info struct {
	Name string // the SHA-256 of the content
	Size int64
}

// File is an open file.
type File interface {
	io.ReadSeekCloser
}

// Store keeps files by the hash of their content. The same content is there only once.
type Store interface {
	// Put stores a file. When the file is there already, it counts as new for Clean.
	Put(ctx context.Context, r io.Reader) (Info, error)

	// Open returns a file, or fs.ErrNotExist.
	Open(ctx context.Context, name string) (File, error)

	// Clean deletes the files that nobody uses and that were stored before a time. It asks used for some names at a time. The result is the number of files that it deleted.
	Clean(ctx context.Context, before time.Time, used func(names []string) (map[string]bool, error)) (int, error)
}

// Folder is a store in a folder of the disk.
type Folder struct {
	root *os.Root
	mu   sync.Mutex // between the last look of Clean at a file and its end, no Put may find the file
}

// NewFolder opens a folder, and makes it when it does not exist.
func NewFolder(dir string) (*Folder, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	return &Folder{root: root}, nil
}

// Close closes the folder.
func (f *Folder) Close() error { return f.root.Close() }

const incoming = "new" // the folder for files that are not complete

func file(name string) string { return path.Join(name[:2], name) }

var isName = regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString

// Put stores a file.
func (f *Folder) Put(ctx context.Context, r io.Reader) (info Info, err error) {
	if err := f.root.MkdirAll(incoming, 0o700); err != nil {
		return info, err
	}
	temp := path.Join(incoming, rand.Text())
	w, err := f.root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return info, err
	}
	defer func() {
		if err != nil {
			_ = f.root.Remove(temp) // Clean finds it later when this fails
		}
	}()
	hash := sha256.New()
	info.Size, err = io.Copy(io.MultiWriter(w, hash), r)
	if err = cmp.Or(err, w.Sync(), w.Close(), ctx.Err()); err != nil {
		return info, err
	}
	info.Name = hex.EncodeToString(hash.Sum(nil))
	if err = f.root.MkdirAll(info.Name[:2], 0o700); err != nil {
		return info, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	// A file with this name has the same content, and the new one has a new time.
	return info, f.root.Rename(temp, file(info.Name))
}

// Open returns a file.
func (f *Folder) Open(_ context.Context, name string) (File, error) {
	if !isName(name) {
		return nil, fs.ErrNotExist
	}
	r, err := f.root.Open(file(name))
	if err != nil {
		return nil, err
	}
	return r, nil
}

// Names returns the names of all files, for a backup.
func (f *Folder) Names(ctx context.Context) (list []string, err error) {
	dirs, err := fs.ReadDir(f.root.FS(), ".")
	if err != nil {
		return nil, err
	}
	for _, dir := range dirs {
		if !dir.IsDir() || len(dir.Name()) != 2 {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		files, err := fs.ReadDir(f.root.FS(), dir.Name())
		if err != nil {
			return nil, err
		}
		for _, e := range files {
			if isName(e.Name()) {
				list = append(list, e.Name())
			}
		}
	}
	return list, nil
}

// Clean deletes the files that nobody uses, and what an upload that stopped has left.
func (f *Folder) Clean(ctx context.Context, before time.Time, used func(names []string) (map[string]bool, error)) (n int, err error) {
	dirs, err := fs.ReadDir(f.root.FS(), ".")
	if err != nil {
		return 0, err
	}
	for _, dir := range dirs {
		if !dir.IsDir() || dir.Name() != incoming && len(dir.Name()) != 2 {
			continue // not from this package
		}
		if err := ctx.Err(); err != nil {
			return n, err
		}
		files, err := fs.ReadDir(f.root.FS(), dir.Name())
		if err != nil {
			return n, err
		}
		var old []string
		for _, e := range files {
			if i, err := e.Info(); err == nil && i.Mode().IsRegular() && i.ModTime().Before(before) && (dir.Name() == incoming || isName(e.Name())) {
				old = append(old, e.Name())
			}
		}
		if len(old) == 0 {
			continue
		}
		keep := map[string]bool{}
		if dir.Name() != incoming {
			if keep, err = used(old); err != nil {
				return n, err
			}
		}
		for _, name := range old {
			if keep[name] {
				continue
			}
			gone, err := f.remove(path.Join(dir.Name(), name), before)
			if err != nil {
				return n, err
			}
			if gone {
				n++
			}
		}
	}
	return n, nil
}

func (f *Folder) remove(name string, before time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	i, err := f.root.Stat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil || !i.ModTime().Before(before) {
		return false, err // somebody stored it again
	}
	return true, f.root.Remove(name)
}
