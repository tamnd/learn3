package full

import "testing"

// A network that cannot hide a part of a text does not get this part.
func TestClosed(t *testing.T) {
	for in, want := range map[string]string{
		"<p>Two lines meet.</p>": "<p>Two lines meet.</p>",
		"<p>One.</p><details class=\"spoiler\"><summary>Solution</summary><div><p>Three.</p></div></details><p>Two.</p>": "<p>One.</p> […] <p>Two.</p>",
		"<ul><li>a<details><summary>Hidden</summary>b<details><summary>Hidden</summary>c</details></details></li></ul>":  "<ul><li>a […] </li></ul>",
		"": "",
	} {
		if got := closed(in); got != want {
			t.Errorf("%s\ngives %s\nwant  %s", in, got, want)
		}
	}
}
