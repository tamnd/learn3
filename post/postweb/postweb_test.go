package postweb_test

import (
	"testing"

	"github.com/tamnd/learn3/ui/uitest"
)

func TestWords(t *testing.T) {
	uitest.Words(t, "pages", "..", "../postapi", "../../blob", "../../blob/blobapi")
}
