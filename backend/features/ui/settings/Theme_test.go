package uisettings

import (
	"strings"
	"testing"
)

func TestCheckTheme(t *testing.T) {
	for _, c := range []struct {
		id string
		ok bool
	}{
		{"system", true}, {"match", true}, {"morgan", true}, {"custom:0123456789", true},
		{"", false}, {"Morgan", false}, {"url(x)", false}, {strings.Repeat("a", 65), false},
	} {
		errs := checkTheme(map[string]any{"app": "dark", "layout": "match", "flow": c.id})
		if (len(errs) == 0) != c.ok {
			t.Errorf("%q: %v", c.id, errs)
		}
		if !c.ok && errs[0].Path != "flow" {
			t.Errorf("%q: path %q", c.id, errs[0].Path)
		}
	}
}
