package rhythmweb_test

import (
	"testing"

	"github.com/tamnd/learn3/ui/uitest"
)

func TestWords(t *testing.T) { uitest.Words(t, "pages", "..", "../rhythmapi", "../../day") }
