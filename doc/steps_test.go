package doc_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/tamnd/learn3/doc"
)

func TestSteps(t *testing.T) {
	for _, c := range []struct {
		name, text string
		want       []string
	}{
		{"nothing", "", nil},
		{"paragraphs", "One.\n\nTwo.", []string{"<p>One.</p>\n", "<p>Two.</p>\n"}},
		{"a formula", "We have\n\n$$\nx = 1\n$$\n\nso $x > 0$.", []string{
			"<p>We have</p>\n<div class=\"display\"><code class=\"tex\">x = 1</code></div>\n",
			"<p>so <code class=\"tex\">x &gt; 0</code>.</p>\n",
		}},
		{"a formula first", "$$\nx = 1\n$$\n\nSo.", []string{"<div class=\"display\"><code class=\"tex\">x = 1</code></div>\n", "<p>So.</p>\n"}},
		{"numbers", "3. Three.\n4. Four.\n\nEnd.", []string{
			"<ol start=\"3\">\n<li>Three.</li>\n</ol>\n",
			"<ol start=\"4\">\n<li>Four.</li>\n</ol>\n",
			"<p>End.</p>\n",
		}},
		{"points", "- One.\n- Two.", []string{"<ul>\n<li>One.</li>\n<li>Two.</li>\n</ul>\n"}},
		{"a line", "One.\n\n---\n\nTwo.", []string{"<p>One.</p>\n<hr>\n", "<p>Two.</p>\n"}},
		{"a mark in the text", "One <!--step--> two.", []string{"<p>One &lt;!--step--&gt; two.</p>\n"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, _ := doc.Parse(c.text, doc.Page)
			html, _ := new(doc.Renderer).RenderSteps(d)
			if got := doc.Steps(html); !slices.Equal(got, c.want) {
				t.Errorf("the steps are\n%q\nand not\n%q", got, c.want)
			}
		})
	}
}

func TestStepsHeadings(t *testing.T) {
	d, _ := doc.Parse("## First\n\nOne.\n\n## Second\n\n1. Two.\n2. Three.\n\n## Last", doc.Page)
	html, _ := new(doc.Renderer).RenderSteps(d)
	steps := doc.Steps(html)
	if len(steps) != 4 {
		t.Fatalf("there are %d steps: %q", len(steps), steps)
	}
	for i, want := range []string{"One.", "Two.", "Three.", "Last"} {
		if !strings.Contains(steps[i], want) {
			t.Errorf("step %d is %q", i+1, steps[i])
		}
	}
	if !strings.Contains(steps[0], ">First</h") || !strings.Contains(steps[1], ">Second</h") {
		t.Errorf("a heading is not with the step after it: %q", steps)
	}
	whole, _ := new(doc.Renderer).Render(d)
	if got := strings.Join(steps, ""); len(got) < len(whole) {
		t.Errorf("a part is missing: %q", got)
	}
}
