package blogweb

import "testing"

func TestOutside(t *testing.T) {
	for in, want := range map[string]string{
		`<a href="/@kim/one">x</a>`:            `<a href="https://a.example/@kim/one">x</a>`,
		`<a href="/">x</a><img src="/blob/1">`: `<a href="https://a.example/">x</a><img src="https://a.example/blob/1">`,
		`<a href="#proof">x</a>`:               `<a href="https://a.example/@kim/two#proof">x</a>`,
		`<a href="https://b.example/">x</a>`:   `<a href="https://b.example/">x</a>`,
		`<a href="//b.example/">x</a>`:         `<a href="//b.example/">x</a>`,
		`<code>href=&#34;/a&#34;</code>`:       `<code>href=&#34;/a&#34;</code>`,
	} {
		if got := outside(in, "https://a.example", "https://a.example/@kim/two"); got != want {
			t.Errorf("%s gives %s", in, got)
		}
	}
}
