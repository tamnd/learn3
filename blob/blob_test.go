package blob

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"io/fs"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
)

func TestFolder(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	f, err := NewFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	put := func(s string) string {
		t.Helper()
		i, err := f.Put(ctx, strings.NewReader(s))
		if err != nil || i.Size != int64(len(s)) {
			t.Fatal(i, err)
		}
		return i.Name
	}
	one, two := put("one"), put("two")
	if put("one") != one {
		t.Error("the same content has two names")
	}
	read := func(name string) (string, error) {
		r, err := f.Open(ctx, name)
		if err != nil {
			return "", err
		}
		defer r.Close()
		b, err := io.ReadAll(r)
		return string(b), err
	}
	if s, err := read(one); s != "one" || err != nil {
		t.Errorf("%q, %v", s, err)
	}
	for _, name := range []string{"", "../x", strings.Repeat("0", 64), "new", strings.ToUpper(one)} {
		if _, err := read(name); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%q: %v", name, err)
		}
	}
	if _, err := f.Put(ctx, io.MultiReader(strings.NewReader("x"), broken{})); err == nil {
		t.Error("a broken upload is there")
	}
	if left, err := os.ReadDir(dir + "/new"); err != nil || len(left) != 0 {
		t.Errorf("an upload left %v, %v", left, err)
	}

	used := func(names []string) (map[string]bool, error) { return map[string]bool{one: true}, nil }
	if n, err := f.Clean(ctx, time.Now().Add(-time.Hour), used); n != 0 || err != nil {
		t.Errorf("Clean took %d new files, %v", n, err)
	}
	if n, err := f.Clean(ctx, time.Now().Add(time.Hour), used); n != 1 || err != nil {
		t.Errorf("Clean took %d files, %v", n, err)
	}
	if _, err := read(one); err != nil {
		t.Error("a file that is in use went away")
	}
	if _, err := read(two); !errors.Is(err, fs.ErrNotExist) {
		t.Error("a file that nobody uses is still there")
	}
}

type broken struct{}

func (broken) Read([]byte) (int, error) { return 0, errors.New("the client left") }

// quarters is a picture with a colour in each corner: red, green, blue and white, from the top left as one reads.
func quarters(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetNRGBA(x, y, corners[y*2/h*2+x*2/w])
		}
	}
	return img
}

var corners = []color.NRGBA{{255, 0, 0, 255}, {0, 255, 0, 255}, {0, 0, 255, 255}, {255, 255, 255, 255}}

// corner returns the letters of the colours in the corners of a picture.
func corner(img image.Image) string {
	b := img.Bounds()
	var s []byte
	for i := range 4 {
		r, g, bl, _ := img.At(b.Min.X+b.Dx()/4+i%2*b.Dx()/2, b.Min.Y+b.Dy()/4+i/2*b.Dy()/2).RGBA()
		switch {
		case r > 0xC000 && g > 0xC000:
			s = append(s, 'w')
		case r > 0xC000:
			s = append(s, 'r')
		case g > 0xC000:
			s = append(s, 'g')
		case bl > 0xC000:
			s = append(s, 'b')
		}
	}
	return string(s)
}

func pngOf(t testing.TB, img image.Image) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// photo returns a JPEG file with the data of a camera that held the picture in one of eight ways.
func photo(t testing.TB, img image.Image, turn int, order binary.AppendByteOrder) []byte {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	exif := []byte("Exif\x00\x00MM\x00*")
	if order == binary.LittleEndian {
		exif = []byte("Exif\x00\x00II*\x00")
	}
	exif = order.AppendUint32(exif, 8)
	exif = order.AppendUint16(exif, 2)
	exif = append(order.AppendUint32(order.AppendUint16(order.AppendUint16(exif, 0x010F), 2), 4), "Cam\x00"...)
	exif = order.AppendUint16(order.AppendUint32(order.AppendUint16(order.AppendUint16(exif, 0x0112), 3), 1), uint16(turn))
	exif = append(exif, 0, 0)
	exif = append(exif, "21.0285 N 105.8542 E"...)
	out := append([]byte{0xFF, 0xD8, 0xFF, 0xE1}, binary.BigEndian.AppendUint16(nil, uint16(len(exif)+2))...)
	return append(append(out, exif...), b.Bytes()[2:]...)
}

func decode(t testing.TB, e encoded) image.Image {
	t.Helper()
	img, kind, err := image.Decode(bytes.NewReader(e.data))
	if err != nil || "image/"+kind != e.kind {
		t.Fatalf("%s is %s, %v", e.kind, kind, err)
	}
	if s := img.Bounds().Size(); s.X != e.width || s.Y != e.height {
		t.Errorf("the picture has %v, and it says %d by %d", s, e.width, e.height)
	}
	return img
}

func TestTurn(t *testing.T) {
	for turn, want := range []string{1: "rgbw", 2: "grwb", 3: "wbgr", 4: "bwrg", 5: "rbgw", 6: "brwg", 7: "wgbr", 8: "gwrb"} {
		if turn == 0 {
			continue
		}
		for _, order := range []binary.AppendByteOrder{binary.BigEndian, binary.LittleEndian} {
			data := photo(t, quarters(80, 40), turn, order)
			small, large, err := renew(data)
			if err != nil || large.data != nil {
				t.Fatal(err, "or a large picture of a small one")
			}
			if got := corner(decode(t, small)); got != want {
				t.Errorf("turn %d: the corners are %s, want %s", turn, got, want)
			}
			if wide := small.width > small.height; wide != (turn < 5) {
				t.Errorf("turn %d: the picture has %d by %d", turn, small.width, small.height)
			}
			if !bytes.Contains(data, []byte("105.8542")) || bytes.Contains(small.data, []byte("105.8542")) {
				t.Error("the place is still in the file")
			}
		}
	}
}

func TestSizes(t *testing.T) {
	for _, x := range []struct{ w, h, sw, sh, lw, lh int }{
		{640, 480, 640, 480, 0, 0},
		{1300, 100, 1200, 92, 0, 0},
		{3000, 1500, 1200, 600, 2400, 1200},
		{1000, 6000, 800, 4800, 1000, 6000}, // a page of notes stays wide enough to read
		{1, 1, 1, 1, 0, 0},
		{5000, 1, 1200, 1, 2400, 1},
	} {
		small, large, err := renew(pngOf(t, quarters(x.w, x.h)))
		if err != nil {
			t.Fatal(err)
		}
		if small.width != x.sw || small.height != x.sh || large.width != x.lw || large.height != x.lh {
			t.Errorf("%d by %d: %d by %d and %d by %d", x.w, x.h, small.width, small.height, large.width, large.height)
		}
		if img := decode(t, small); x.h > 1 {
			if got := corner(img); got != "rgbw" {
				t.Errorf("%d by %d: the corners are %s", x.w, x.h, got)
			}
		}
	}
}

func TestSquare(t *testing.T) {
	for _, c := range []struct{ w, h, want int }{{900, 400, 320}, {400, 900, 320}, {640, 640, 320}, {200, 90, 90}, {1, 1, 1}} {
		small, large, err := square(pngOf(t, quarters(c.w, c.h)))
		if err != nil {
			t.Errorf("%d by %d: %v", c.w, c.h, err)
			continue
		}
		if small.width != c.want || small.height != c.want || large.data != nil {
			t.Errorf("%d by %d gives %d by %d", c.w, c.h, small.width, small.height)
		}
	}
	// The middle of the picture is the middle of the square, also when the camera was turned.
	small, _, err := square(photo(t, quarters(900, 400), 6, binary.BigEndian))
	if err != nil {
		t.Fatal(err)
	}
	turned, _, err := renew(photo(t, quarters(900, 400), 6, binary.BigEndian))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := corner(decode(t, small)), corner(decode(t, turned)); got != want {
		t.Errorf("the corners are %s, want %s", got, want)
	}
	if _, _, err := square(pngOf(t, image.NewGray(image.Rect(0, 0, 8000, 10)))); errs.KindOf(err) != errs.Invalid {
		t.Errorf("a line gives %v", err)
	}
}

func TestShrink(t *testing.T) {
	img := image.NewNRGBA(image.Rect(3, 5, 3+7, 5+3)) // the corner of a picture is not always zero
	for i := range img.Pix {
		img.Pix[i] = 200
		if i%4 == 3 {
			img.Pix[i] = 255
		}
	}
	for w := 1; w <= 7; w++ {
		for h := 1; h <= 3; h++ {
			for i, v := range shrink(img, w, h).Pix {
				if want := byte(200); i%4 != 3 && v != want || i%4 == 3 && v != 255 {
					t.Fatalf("%d by %d: byte %d is %d", w, h, i, v)
				}
			}
		}
	}
	// Two black pixels and one white one.
	line := image.NewGray(image.Rect(0, 0, 3, 1))
	line.Pix[2] = 255
	if p := shrink(line, 2, 1).Pix; p[0] != 0 || p[4] != 170 {
		t.Errorf("the new pixels are %v, want 0 and 170", p)
	}
}

func TestFormats(t *testing.T) {
	alpha := quarters(40, 40)
	alpha.SetNRGBA(0, 0, color.NRGBA{})
	noise := image.NewNRGBA(image.Rect(0, 0, 900, 600))
	x := uint32(1)
	for i := range noise.Pix {
		x = x*1664525 + 1013904223
		noise.Pix[i] = byte(100 + i/4%900/12 + int(x>>28))
		if i%4 == 3 {
			noise.Pix[i] = 255
		}
	}
	deep := image.NewNRGBA64(image.Rect(0, 0, 8, 8))
	var moving bytes.Buffer
	frame := func(c color.Color) *image.Paletted {
		return image.NewPaletted(image.Rect(0, 0, 9, 9), color.Palette{c, color.Black})
	}
	if err := gif.EncodeAll(&moving, &gif.GIF{Image: []*image.Paletted{frame(corners[0]), frame(corners[2])}, Delay: []int{5, 5}}); err != nil {
		t.Fatal(err)
	}
	webp := []byte("RIFF\x1a\x00\x00\x00WEBPVP8L\x0d\x00\x00\x00\x2f\x00\x00\x00\x10\x07\x10\x11\x11\x88\x88\xfe\x07\x00")
	for _, c := range []struct {
		name, kind string
		data       []byte
	}{
		{"with holes", "image/png", pngOf(t, alpha)},
		{"a photo as PNG", "image/jpeg", pngOf(t, noise)},
		{"16 bits", "image/png", pngOf(t, deep)},
		{"GIF", "image/png", moving.Bytes()},
		{"WebP", "image/png", webp},
		{"with a file after it", "image/png", append(pngOf(t, alpha), "<script>alert(1)</script>"...)},
	} {
		small, _, err := renew(c.data)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		decode(t, small)
		if small.kind != c.kind {
			t.Errorf("%s: the new type is %s, want %s", c.name, small.kind, c.kind)
		}
		if bytes.Contains(small.data, []byte("script")) {
			t.Errorf("%s: the second file is still there", c.name)
		}
	}
	if small, _, _ := renew(pngOf(t, alpha)); small.data != nil {
		if _, _, _, a := decode(t, small).At(0, 0).RGBA(); a != 0 {
			t.Error("the hole is closed")
		}
	}
}

func TestBadFiles(t *testing.T) {
	// The head of a PNG file that says how large it is. There are no pixels behind it.
	huge := pngOf(t, image.NewGray(image.Rect(0, 0, 1, 1)))
	binary.BigEndian.PutUint32(huge[16:], 60_000)
	binary.BigEndian.PutUint32(huge[20:], 60_000)
	binary.BigEndian.PutUint32(huge[29:], crc32.ChecksumIEEE(huge[12:29]))
	good := photo(t, quarters(80, 40), 6, binary.BigEndian)
	for _, c := range []struct {
		name string
		data []byte
		want errs.Kind
	}{
		{"nothing", nil, errs.Invalid},
		{"text", []byte("hello"), errs.Invalid},
		{"SVG", []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`), errs.Invalid},
		{"half a photo", good[:len(good)/2], errs.Invalid},
		{"too many pixels", huge, errs.TooLarge},
	} {
		if _, _, err := renew(c.data); errs.KindOf(err) != c.want {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	// The parts before the pixels can say anything.
	for cut := range min(len(good), 400) {
		scan(good[:cut])
		for _, v := range []byte{0, 0x7F, 0xFF} {
			bad := bytes.Clone(good)
			bad[cut] = v
			scan(bad)
		}
	}
}

func FuzzRenew(f *testing.F) {
	f.Add(photo(f, quarters(20, 10), 6, binary.BigEndian))
	f.Add(pngOf(f, quarters(9, 9)))
	f.Fuzz(func(t *testing.T, data []byte) {
		if c, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil && c.Width*c.Height > 1<<20 {
			t.Skip("too slow for many runs")
		}
		if small, _, err := renew(data); err == nil {
			decode(t, small)
		}
	})
}

func BenchmarkPhoto(b *testing.B) {
	data := photo(b, quarters(4000, 3000), 6, binary.BigEndian)
	for b.Loop() {
		if _, _, err := renew(data); err != nil {
			b.Fatal(err)
		}
	}
}

func TestPictures(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		ctx, now := t.Context(), time.Now()
		ids, err := id.NewSource(1, func() time.Time { return now })
		if err != nil {
			t.Fatal(err)
		}
		store, err := NewFolder(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()
		p, err := NewPictures(d, Options{Store: store, IDs: ids, Now: func() time.Time { return now }})
		if err != nil {
			t.Fatal(err)
		}
		kim, lan := access.Viewer{User: 1}, access.Viewer{User: 2}
		add := func(v access.Viewer, w int) Picture {
			t.Helper()
			x, err := p.Add(ctx, v, bytes.NewReader(pngOf(t, quarters(w, w/2))))
			if err != nil {
				t.Fatal(err)
			}
			return x
		}
		write := func(fn func(tx *db.Tx) error) error { return d.Write(ctx, fn) }
		kind := func(what string, err error, want errs.Kind) {
			t.Helper()
			if errs.KindOf(err) != want || err == nil {
				t.Errorf("%s: %v, want %v", what, err, want)
			}
		}

		_, err = p.Add(ctx, access.Viewer{}, bytes.NewReader(nil))
		kind("a visitor adds a picture", err, errs.SignIn)
		_, err = p.Add(ctx, kim, io.LimitReader(zeros{}, MaxPicture+1))
		kind("a large file", err, errs.TooLarge)

		one, big := add(kim, 100), add(kim, 2000)
		if one.Width != 100 || one.Height != 50 || one.Large || big.Width != 1200 || !big.Large {
			t.Errorf("%+v, %+v", one, big)
		}
		if _, err := p.Waiting(ctx, kim, one.ID); err != nil {
			t.Error(err)
		}
		_, err = p.Waiting(ctx, lan, one.ID)
		kind("a picture of another person", err, errs.NotFound)

		kind("Lan takes a picture of Kim", write(func(tx *db.Tx) error { return p.Take(tx, lan.User, []id.ID{one.ID}) }), errs.Invalid)
		if err := write(func(tx *db.Tx) error { return p.Take(tx, kim.User, []id.ID{one.ID, big.ID}) }); err != nil {
			t.Fatal(err)
		}
		kind("the same picture in two texts", write(func(tx *db.Tx) error { return p.Take(tx, kim.User, []id.ID{one.ID}) }), errs.Invalid)
		_, err = p.Waiting(ctx, kim, one.ID)
		kind("a picture in a text does not wait", err, errs.NotFound)

		size := func(x id.ID, large bool) int {
			t.Helper()
			c, err := p.Open(ctx, x, large)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			img, err := png.Decode(c)
			if err != nil || c.Kind != "image/png" {
				t.Fatal(c.Kind, err)
			}
			return img.Bounds().Dx()
		}
		if a, b, c := size(big.ID, false), size(big.ID, true), size(one.ID, true); a != 1200 || b != 2000 || c != 100 {
			t.Errorf("the widths are %d, %d and %d", a, b, c)
		}

		// The same file from two people is there once, and stays as long as one of them has it.
		lost, same := add(lan, 60), add(lan, 100)
		if err := write(func(tx *db.Tx) error { return p.Take(tx, lan.User, []id.ID{same.ID}) }); err != nil {
			t.Fatal(err)
		}
		clean := func(want int) {
			t.Helper()
			if n, err := p.Clean(ctx); n != want || err != nil {
				t.Errorf("Clean took %d files and not %d, %v", n, want, err)
			}
		}
		clean(0)
		now = now.Add(25 * time.Hour)
		clean(1) // the picture that Lan never used
		list, err := p.Get(ctx, []id.ID{one.ID, big.ID, lost.ID, same.ID})
		if err != nil || len(list) != 3 || list[one.ID] != one {
			t.Errorf("%v, %v", list, err)
		}

		var out bytes.Buffer
		a := archive.New(&out)
		if err := p.Export(ctx, kim.User, a.Folder("blob")); err != nil {
			t.Fatal(err)
		}
		if err := a.Close("test"); err != nil {
			t.Fatal(err)
		}
		z, err := zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len()))
		if err != nil || len(z.File) != 3 || z.File[1].Name != "blob/"+big.ID.String()+".png" {
			t.Errorf("the export has %d files, %v", len(z.File), err)
		}

		if err := write(func(tx *db.Tx) error { return p.Erase(tx, kim.User) }); err != nil {
			t.Fatal(err)
		}
		clean(2) // the two sizes of the large one
		size(same.ID, false)
		if err := write(func(tx *db.Tx) error { return p.Drop(tx, []id.ID{same.ID}) }); err != nil {
			t.Fatal(err)
		}
		clean(1)
		_, err = p.Open(ctx, same.ID, false)
		kind("a picture that was dropped", err, errs.NotFound)

		first, second := add(lan, 8), add(lan, 8)
		for range maxWaiting - 1 {
			add(lan, 8)
		}
		_, err = p.Waiting(ctx, lan, first.ID)
		kind("the oldest of too many pictures", err, errs.NotFound)
		if _, err := p.Waiting(ctx, lan, second.ID); err != nil {
			t.Errorf("the next one is gone too: %v", err)
		}
	}, db.Set{Feature: "blob", FS: files})
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }
