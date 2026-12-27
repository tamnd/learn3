package mathfont

import (
	"encoding/binary"
	"strings"
	"testing"
)

// tables returns the numbers of the known tables in a WOFF2 file. The numbers are from section 4.1 of the WOFF2 standard.
func tables(t *testing.T, b []byte) map[byte]bool {
	t.Helper()
	if string(b[:4]) != "wOF2" {
		t.Fatalf("the file starts with %q", b[:4])
	}
	n, at := int(binary.BigEndian.Uint16(b[12:])), 48
	number := func() {
		for b[at]&0x80 != 0 {
			at++
		}
		at++
	}
	found := map[byte]bool{}
	for range n {
		flags := b[at]
		at++
		tag, version := flags&0x3f, flags>>6
		if tag == 63 {
			at += 4
		} else {
			found[tag] = true
		}
		number()
		// The tables glyf (10) and loca (11) have a second length for version 0, and all others for any other version.
		if (tag == 10 || tag == 11) == (version == 0) {
			number()
		}
	}
	return found
}

func TestTheFontCanShowFormulas(t *testing.T) {
	got := tables(t, WOFF2)
	for tag, name := range map[byte]string{31: "MATH", 28: "GSUB", 13: "CFF"} {
		if !got[tag] {
			t.Errorf("the font has no table %s", name)
		}
	}
}

func TestCSS(t *testing.T) {
	css := CSS("/assets/math.woff2")
	for _, want := range []string{`url("/assets/math.woff2")`, `math{font-family:"Libertinus Math",math}`, `"ssty" 1`} {
		if !strings.Contains(css, want) {
			t.Errorf("the style has no %s:\n%s", want, css)
		}
	}
}
