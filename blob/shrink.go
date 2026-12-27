package blob

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif" // for image.Decode
	"image/jpeg"
	"image/png"

	_ "golang.org/x/image/webp" // for image.Decode

	"github.com/tamnd/learn3/errs"
)

// The two sizes of a picture. A page shows the small one, and a click opens the large one. A tall picture, as a photo of a page of notes, keeps its width so that a person can read it.
const (
	smallWidth = 1200
	largeWidth = 2400
	tall       = 4 // the largest height for each unit of width

	squareSize = 320 // of the picture of a person, enough for 80 points on a screen with four pixels for each point
	maxLong    = 20  // the long side of a picture for a square, for each unit of the short side
)

// maxMemory is how much a decoded picture may need. It is enough for a photo with 50 million pixels.
const maxMemory = 200 << 20

// encoded is a picture that we wrote.
type encoded struct {
	data          []byte
	kind          string // image/jpeg or image/png
	width, height int
}

// decoded is a picture that somebody sent.
type decoded struct {
	image.Image
	kind          string // the format
	turn          int    // how the camera was held
	width, height int    // after the turn
}

// load reads a picture, when its size and its format are good.
func load(data []byte) (d decoded, err error) {
	c, kind, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return d, errs.Wrap(errs.Invalid, err, "this file is not a picture in the format JPEG, PNG, WebP or GIF")
	}
	turn, progressive := 1, false
	if kind == "jpeg" {
		turn, progressive = scan(data)
	}
	if c.Width < 1 || c.Height < 1 || int64(c.Width)*int64(c.Height) > maxMemory/perPixel(c, progressive) {
		return d, errs.New(errs.TooLarge, "the picture has %d by %d pixels, and this is too many", c.Width, c.Height)
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return d, errs.Wrap(errs.Invalid, err, "the picture is broken")
	}
	full := img.Bounds().Size()
	if turn >= 5 {
		full.X, full.Y = full.Y, full.X // the picture lies on its side
	}
	return decoded{img, kind, turn, full.X, full.Y}, nil
}

// renew decodes a picture and writes it again, in one or two sizes. The large one is empty when the small one has everything. What is not a pixel is lost: the place, the camera, a second file after the picture.
func renew(data []byte) (small, large encoded, err error) {
	d, err := load(data)
	if err != nil {
		return small, large, err
	}
	w, h := fit(d.width, d.height, largeWidth)
	big := upright(d, w, h, d.turn)
	sw, sh := fit(w, h, smallWidth)
	if small, err = write(upright(big, sw, sh, 1), d.kind); err != nil {
		return small, large, err
	}
	if sw*10 < w*9 { // a little more is not worth a second file
		large, err = write(big, d.kind)
	}
	return small, large, err
}

// square is renew for the picture of a person. It takes the middle of the picture, in one small size.
func square(data []byte) (small, large encoded, err error) {
	d, err := load(data)
	if err != nil {
		return small, large, err
	}
	// First the short side gets its size, and then the ends of the long side go away.
	side := min(d.width, d.height)
	to := min(side, squareSize)
	w, h := max(d.width*to/side, to), max(d.height*to/side, to)
	if w > to*maxLong || h > to*maxLong {
		return small, large, errs.New(errs.Invalid, "the picture is too long for a square")
	}
	img := upright(d, w, h, d.turn)
	out := image.NewRGBA(image.Rect(0, 0, to, to))
	draw.Draw(out, out.Bounds(), img, image.Pt((w-to)/2, (h-to)/2), draw.Src)
	small, err = write(out, d.kind)
	return small, large, err
}

// perPixel returns the bytes that a decoder needs for one pixel.
func perPixel(c image.Config, progressive bool) int64 {
	if progressive {
		return 12 // the decoder keeps a number of 4 bytes for each value until the end
	}
	switch c.ColorModel {
	case color.RGBA64Model, color.NRGBA64Model, color.Gray16Model:
		return 8
	}
	return 4
}

// fit returns the size for a largest width. It never makes a picture larger.
func fit(w, h, width int) (int, int) {
	if w > width {
		w, h = width, (h*width+w/2)/w
	}
	if high := width * tall; h > high {
		w, h = (w*high+h/2)/h, high
	}
	return max(w, 1), max(h, 1)
}

// upright returns a picture with a new size, turned as the camera says.
func upright(img image.Image, w, h, turn int) *image.RGBA {
	if turn < 5 {
		return rotate(shrink(img, w, h), turn)
	}
	return rotate(shrink(img, h, w), turn)
}

// shrink returns a picture that is smaller or has the same size. A new pixel is the average of the area that it covers.
func shrink(img image.Image, dw, dh int) *image.RGBA {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	out := image.NewRGBA(image.Rect(0, 0, dw, dh))
	if dw == w && dh == h {
		draw.Draw(out, out.Bounds(), img, b.Min, draw.Src)
		return out
	}
	// In units of 1/dw of a pixel, an old pixel is dw wide and a new one is w wide. So an old one is in one new pixel or in two.
	line := image.NewRGBA(image.Rect(0, 0, w, 1))
	row, sum := make([]uint64, dw*4), make([]uint64, dw*4)
	area := uint64(w) * uint64(h)
	add := func(part int) {
		for i, v := range row {
			sum[i] += v * uint64(part)
		}
	}
	for y := range h {
		draw.Draw(line, line.Bounds(), img, image.Pt(b.Min.X, b.Min.Y+y), draw.Src)
		clear(row)
		for x := range w {
			p := line.Pix[x*4 : x*4+4 : x*4+4]
			d, first := x*dw/w, dw
			if end := (d + 1) * w; (x+1)*dw > end {
				first = end - x*dw
				q := row[d*4+4 : d*4+8 : d*4+8]
				for i := range q {
					q[i] += uint64(p[i]) * uint64(dw-first)
				}
			}
			q := row[d*4 : d*4+4 : d*4+4]
			for i := range q {
				q[i] += uint64(p[i]) * uint64(first)
			}
		}
		d, first := y*dh/h, dh
		end := (d + 1) * h
		if (y+1)*dh > end {
			first = end - y*dh
		}
		add(first)
		if (y+1)*dh >= end {
			for i, v := range sum {
				out.Pix[d*out.Stride+i] = uint8((v + area/2) / area)
			}
			clear(sum)
			add(dh - first)
		}
	}
	return out
}

// rotate turns a picture as the value of Orientation in a JPEG file says.
func rotate(img *image.RGBA, turn int) *image.RGBA {
	if turn < 2 || turn > 8 {
		return img
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	if turn >= 5 {
		out = image.NewRGBA(image.Rect(0, 0, h, w))
	}
	for y := range h {
		for x := range w {
			var to int
			switch turn {
			case 2:
				to = out.PixOffset(w-1-x, y)
			case 3:
				to = out.PixOffset(w-1-x, h-1-y)
			case 4:
				to = out.PixOffset(x, h-1-y)
			case 5:
				to = out.PixOffset(y, x)
			case 6:
				to = out.PixOffset(h-1-y, x)
			case 7:
				to = out.PixOffset(h-1-y, w-1-x)
			case 8:
				to = out.PixOffset(y, w-1-x)
			}
			from := img.PixOffset(x, y)
			copy(out.Pix[to:to+4], img.Pix[from:from+4])
		}
	}
	return out
}

// write encodes a picture. A photo becomes a JPEG file. A drawing or a picture of a screen stays a PNG file, because JPEG makes small letters dirty.
func write(img *image.RGBA, from string) (encoded, error) {
	e := encoded{kind: "image/png", width: img.Rect.Dx(), height: img.Rect.Dy()}
	var b bytes.Buffer
	if from != "jpeg" {
		if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&b, img); err != nil {
			return e, err
		}
		e.data = b.Bytes()
		if b.Len() < 100<<10 || !img.Opaque() {
			return e, nil
		}
		b = bytes.Buffer{}
	}
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 85}); err != nil {
		return e, err
	}
	if from == "jpeg" || b.Len() < len(e.data)/4 {
		e.data, e.kind = b.Bytes(), "image/jpeg"
	}
	return e, nil
}

// scan reads the parts of a JPEG file before the pixels. It returns how the camera was held, as a number from 1 to 8, and whether the file is progressive.
func scan(data []byte) (turn int, progressive bool) {
	turn = 1
	for i := 2; i+4 <= len(data) && data[i] == 0xFF; {
		mark := data[i+1]
		if mark == 0xFF { // a byte that only fills
			i++
			continue
		}
		size := int(binary.BigEndian.Uint16(data[i+2:]))
		if mark == 0xDA || size < 2 || i+2+size > len(data) {
			break
		}
		part := data[i+4 : i+2+size]
		switch {
		case mark == 0xC2:
			progressive = true
		case mark == 0xE1 && bytes.HasPrefix(part, []byte("Exif\x00\x00")):
			turn = orientation(part[6:])
		}
		i += 2 + size
	}
	return turn, progressive
}

// orientation finds the tag Orientation in the data of the camera.
func orientation(b []byte) int {
	var order binary.ByteOrder = binary.BigEndian
	if bytes.HasPrefix(b, []byte("II")) {
		order = binary.LittleEndian
	}
	if len(b) < 8 {
		return 1
	}
	at := int64(order.Uint32(b[4:]))
	if at+2 > int64(len(b)) {
		return 1
	}
	b = b[at:]
	n := int(order.Uint16(b))
	for b = b[2:]; n > 0 && len(b) >= 12; n, b = n-1, b[12:] {
		if order.Uint16(b) == 0x0112 {
			if v := int(order.Uint16(b[8:])); v >= 1 && v <= 8 {
				return v
			}
			return 1
		}
	}
	return 1
}
