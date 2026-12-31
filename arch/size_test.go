package arch

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// maxScripts is the limit for the scripts of one page in bytes, before compression.
const maxScripts = 60 << 10

// TestScriptSizes adds the scripts of the shell and the two largest scripts of the features. No page has more than these.
func TestScriptSizes(t *testing.T) {
	size := func(pattern string) (list []int) {
		files, err := filepath.Glob(pattern)
		if err != nil || len(files) == 0 {
			t.Fatalf("%s: %v, %v", pattern, files, err)
		}
		for _, f := range files {
			info, err := os.Stat(f)
			if err != nil {
				t.Fatal(err)
			}
			list = append(list, int(info.Size()))
		}
		slices.Sort(list)
		return list
	}
	sum := 0
	for _, n := range size("../ui/assets/*.js") {
		sum += n
	}
	own := size("../*/*/assets/*.js")
	if sum += own[len(own)-1] + own[len(own)-2]; sum > maxScripts {
		t.Errorf("a page can have %d bytes of scripts, and the limit is %d", sum, maxScripts)
	}
}
