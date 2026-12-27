package libraryweb

import "testing"

func TestTextWidth(t *testing.T) {
	if a, b := textWidth("căn"), textWidth("ca\u0306n"); a != b {
		t.Errorf("a letter with a sign of its own is %v and not %v", a, b)
	}
	if w := textWidth("Reduced row echelon form"); w < 150 || w > 190 {
		t.Errorf("the name is %v wide", w)
	}
}
