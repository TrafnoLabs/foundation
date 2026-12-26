package text_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/text"
)

func TestFill(t *testing.T) {
	values := map[string]string{"firstName": "Ana", "company": " ", "name": "", "email": "ana_b@x.test"}
	got := text.Fill("Hi {{ firstName }}, how is {{company}}? {{name}} {{nmae}} {{email}} {{firstName}}", values, map[string]string{"company": "your team"}, false)
	want := text.Filled{Text: "Hi Ana, how is your team? {{name}} {{nmae}} ana_b@x.test Ana",
		Fields: []string{"firstName", "company", "name", "nmae", "email"}, Missing: []string{"name"}, Unknown: []string{"nmae"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
}

// What a stranger types into a public form is never markup in a letter.
func TestFillValuesAreData(t *testing.T) {
	for in, want := range map[string]string{
		"[Click](https://bad.example)": `\[Click\](https\://bad.example)`,
		"{{email}}":                    `\{\{email\}\}`,
		"<b>x</b>":                     `\<b\>x\</b\>`,
		"www.bad.example":              `www\.bad.example`,
		"Ana\r\n\r\n# Big":             `Ana # Big`,
		"1. Ana":                       `1\. Ana`,
		"- Ana":                        `\- Ana`,
		"O'Brien-Smith, Inc.":          "O'Brien-Smith, Inc.",
		"# Ana":                        `\# Ana`,
		"R&D (Berlin)":                 "R&D (Berlin)",
		"_Ana_":                        `\_Ana\_`,
		"&lt;":                         `\&lt;`,
		"An\u202ea":                    "Ana",
	} {
		if got := text.Fill("{{name}}", map[string]string{"name": in, "email": "secret@x.test"}, nil, false).Text; got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	if got := text.Fill("{{name}}", map[string]string{"name": "R&D [x]\nBcc: a@b.c"}, nil, true).Text; got != "R&D [x] Bcc: a@b.c" {
		t.Errorf("plain: %q", got)
	}
	if got := text.Fill("{{name}}", map[string]string{"name": strings.Repeat("é", 900)}, nil, true).Text; len([]rune(got)) != 200 {
		t.Errorf("%d characters", len([]rune(got)))
	}
}
