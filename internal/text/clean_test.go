package text

import (
	"strings"
	"testing"

	api "github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

func TestClean(t *testing.T) {
	for _, c := range []struct {
		in           string
		breaks       bool
		want         string
		wantNoBreaks string
	}{
		{"Tomato\u00adsoup", true, "Tomatosoup", "Tomatosoup"},
		{"2\tonions\u200b\ufeff", true, "2 onions", "2 onions"},
		{"line one\r\nline two\rthree", true, "line one\nline two\nthree", "line one line two three"},
		{"a\u2028b", true, "a\nb", "a b"},
		{"\u202eevil", true, "evil", "evil"},
		{"\U0001f468\u200d\U0001f469", true, "\U0001f468\u200d\U0001f469", "\U0001f468\u200d\U0001f469"}, // a joiner between two seen characters stays
		{"x\u200d", true, "x", "x"},
		{"e" + strings.Repeat("\u0301", 7), true, "e" + strings.Repeat("\u0301", api.MaxMarks), "e" + strings.Repeat("\u0301", api.MaxMarks)},
		{"plain words", true, "plain words", "plain words"},
	} {
		if got := Clean(c.in, true); got != c.want {
			t.Errorf("Clean(%q, true) = %q, want %q", c.in, got, c.want)
		}
		if got := Clean(c.in, false); got != c.wantNoBreaks {
			t.Errorf("Clean(%q, false) = %q, want %q", c.in, got, c.wantNoBreaks)
		}
		if api.HasHidden(strings.ReplaceAll(Clean(c.in, true), "\n", " ")) || api.HasHidden(Clean(c.in, false)) {
			t.Errorf("Clean(%q) still has a hidden character", c.in)
		}
	}
}
