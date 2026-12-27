// Package mathfont has the font and the style that a page needs to show the formulas of doc/mathml.
//
// A browser reads the size of roots, brackets and large signs from a table in the font with the name MATH. Without this table it still shows a formula, but the signs do not grow and some relations are upside down. Many copies of math fonts on the web have lost the table, so this package has its own copy with the table.
package mathfont

import (
	_ "embed"
	"fmt"
)

// Name is the name of the font in the style.
const Name = "Libertinus Math"

// WOFF2 is Libertinus Math as a web font. OFL.txt has its license.
//
//go:embed libertinus-math.woff2
var WOFF2 []byte

// License is the text of the license of the font. A site that serves the font must make it available.
//
//go:embed OFL.txt
var License string

// CSS returns the style for formulas. The url is the place where the site serves WOFF2.
//
// The rule with ssty asks for the forms of the letters that are made for small sizes. Firefox does this without a rule. Other browsers do not, and there the prime in f' would be as small as a dot.
func CSS(url string) string {
	return fmt.Sprintf(`@font-face{font-family:%q;src:url(%q) format("woff2");font-display:swap}
math{font-family:%[1]q,math}
msup>:nth-child(2),msub>:nth-child(2),msubsup>:nth-child(n+2),mmultiscripts>:nth-child(n+2),munder>:nth-child(2),mover:not([accent=true])>:nth-child(2),munderover>:nth-child(n+2){font-feature-settings:"ssty" 1}
`, Name, url)
}
