package themes

import (
	"encoding/json"
	"testing"
)

const said = `{"title":"Old library","why":"Leather and lamplight.","mode":"dark","background":"#1b1410","surface":"#261c16","text":"#f2e6d8","quiet":"#c2ae99","accent":"#e0a458","accentText":"#1b1410","line":"#3a2c23","success":"#7fc08a","warning":"#e8b84a","danger":"#ef8272","radius":4,"bodyFont":"georgia","headingFont":"source-serif"}`

// A proposal is read over the theme it changes, and only when it is whole.
func TestProposed(t *testing.T) {
	from := Tokens{Mode: "light", Density: "compact", Button: "#d8a5ae", BodyFont: "inter", HeadingFont: "inter"}
	p, ok := proposed(json.RawMessage(said), from)
	if !ok || p.Title != "Old library" || p.Tokens.Mode != "dark" || p.Tokens.Density != "compact" || p.Tokens.Button != "" || p.Tokens.Radius != 4 {
		t.Errorf("%v %+v", ok, p)
	}
	if f := Check(p.Tokens); len(f) > 0 {
		t.Errorf("%v", f)
	}
	for name, bad := range map[string]string{
		"nothing":       `null`,
		"words":         `"a warm theme"`,
		"no colours":    `{"title":"X","why":"Y"}`,
		"a colour name": `{"title":"X","why":"Y","background":"brown","accent":"#ffffff"}`,
	} {
		if _, ok := proposed(json.RawMessage(bad), from); ok {
			t.Errorf("%s was taken for a theme", name)
		}
	}
}
