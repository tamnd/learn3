package accountweb_test

import (
	"testing"

	"github.com/tamnd/learn3/ui/uitest"
)

func TestWords(t *testing.T) {
	uitest.Words(t, "pages", "..", "../accountapi", "../../blob", "../../mail")
}
