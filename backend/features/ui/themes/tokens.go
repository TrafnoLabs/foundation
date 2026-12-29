package themes

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Tokens are what a theme is: colours by what they are for, a corner size,
// a density and two fonts (theme/tokens.ts in the browser, which draws
// them). Data only: nothing in a theme is CSS or runs.
type Tokens struct {
	Mode       string `json:"mode"`
	Background string `json:"background"`
	Surface    string `json:"surface"`
	Text       string `json:"text"`
	Quiet      string `json:"quiet"`
	Accent     string `json:"accent"`
	AccentText string `json:"accentText"`
	Line       string `json:"line"`
	Success    string `json:"success"`
	Warning    string `json:"warning"`
	Danger     string `json:"danger"`
	// The rest of the colours are worked out from the ones above when
	// they are left out (complete).
	Second      string   `json:"second,omitempty"`
	Bar         string   `json:"bar,omitempty"`
	Button      string   `json:"button,omitempty"`
	ButtonText  string   `json:"buttonText,omitempty"`
	Chart       []string `json:"chart,omitempty"`
	Radius      int      `json:"radius"`
	Density     string   `json:"density"`
	BodyFont    string   `json:"bodyFont"`
	HeadingFont string   `json:"headingFont"`
}

// Fonts are the fonts a theme may name (theme/fonts.ts): each is bundled
// with the app or on every computer, so a theme fetches nothing.
var Fonts = []string{"standard", "system", "georgia", "inter", "hanken-grotesk", "nunito", "source-serif", "instrument-serif", "great-vibes"}

// HeadingFonts are handwriting, which only headings may be drawn in.
var HeadingFonts = []string{"great-vibes"}

// TextFonts are the fonts a theme's text may be drawn in.
func TextFonts() []string {
	return slices.DeleteFunc(slices.Clone(Fonts), func(id string) bool { return slices.Contains(HeadingFonts, id) })
}

// Limits of a theme.
const (
	MaxTitle  = 60
	MaxCharts = 6
	MaxRadius = 24
)

var hex6 = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// Problem is a token that is not what it must be.
type Problem struct {
	Path    string // the token
	Message string
}

// decode reads tokens, refusing a name it does not know: a theme from a
// file or a model must not carry what nobody reads.
func decode(raw json.RawMessage) (Tokens, error) {
	var t Tokens
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&t); err != nil {
		var wrong *json.UnmarshalTypeError
		if errors.As(err, &wrong) {
			return t, fmt.Errorf("%s is a %s, not a %s", wrong.Field, wrong.Type, wrong.Value)
		}
		return t, errors.New(strings.TrimPrefix(err.Error(), "json: "))
	}
	return t, nil
}

func (t Tokens) colors() []struct {
	name, value string
	optional    bool
} {
	return []struct {
		name, value string
		optional    bool
	}{
		{"background", t.Background, false}, {"surface", t.Surface, false}, {"bar", t.Bar, true}, {"text", t.Text, false}, {"quiet", t.Quiet, false},
		{"accent", t.Accent, false}, {"accentText", t.AccentText, false}, {"second", t.Second, true}, {"button", t.Button, true}, {"buttonText", t.ButtonText, true},
		{"line", t.Line, false}, {"success", t.Success, false}, {"warning", t.Warning, false}, {"danger", t.Danger, false},
	}
}

// Shape checks that tokens are a theme at all, readable or not.
func Shape(t Tokens) []Problem {
	var out []Problem
	add := func(path, format string, a ...any) { out = append(out, Problem{path, fmt.Sprintf(format, a...)}) }
	if t.Mode != "light" && t.Mode != "dark" {
		add("mode", "is light or dark")
	}
	for _, c := range t.colors() {
		if c.value == "" && c.optional {
			continue
		}
		if !hex6.MatchString(c.value) {
			add(c.name, "is a colour such as #1f6f75")
		}
	}
	if len(t.Chart) > MaxCharts {
		add("chart", "holds at most %d colours", MaxCharts)
	}
	for i, c := range t.Chart {
		if !hex6.MatchString(c) {
			add("chart."+strconv.Itoa(i), "is a colour such as #1f6f75")
		}
	}
	if t.Radius < 0 || t.Radius > MaxRadius {
		add("radius", "is from 0 to %d", MaxRadius)
	}
	if t.Density != "comfortable" && t.Density != "compact" {
		add("density", "is comfortable or compact")
	}
	for _, f := range []struct {
		name, id string
		of       []string
	}{{"bodyFont", t.BodyFont, TextFonts()}, {"headingFont", t.HeadingFont, Fonts}} {
		if !slices.Contains(f.of, f.id) {
			add(f.name, "is one of %s", strings.Join(f.of, ", "))
		}
	}
	return out
}

// Failure is two colours that meet on a page and cannot be told apart
// well enough: WCAG AA, 4.5:1 for text and 3:1 for what is large.
type Failure struct {
	Pair  string  `json:"pair"` // quiet on surface
	Token string  `json:"token,omitempty"`
	On    string  `json:"on,omitempty"`
	Ratio float64 `json:"ratio"`
	Needs float64 `json:"needs"`
}

// pairs are the tokens that meet on a page: theme/contrast.ts has the
// same, and testdata/contrast.json holds both to the same answers.
var pairs = []struct {
	token, on string
	needs     float64
}{
	{"text", "background", 4.5}, {"text", "surface", 4.5}, {"text", "bar", 4.5},
	{"quiet", "background", 4.5}, {"quiet", "surface", 4.5}, {"quiet", "bar", 4.5},
	{"accent", "background", 4.5}, {"accent", "surface", 4.5},
	{"accentText", "accent", 4.5}, {"buttonText", "button", 4.5},
	{"success", "surface", 3}, {"warning", "surface", 3}, {"danger", "surface", 3},
}

// Check finds what cannot be read in a theme whose Shape is right.
func Check(t Tokens) []Failure {
	t = complete(t)
	by := map[string]string{}
	for _, c := range t.colors() {
		by[c.name] = c.value
	}
	var out []Failure
	for _, p := range pairs {
		if r := contrast(by[p.token], by[p.on]); r < p.needs {
			out = append(out, Failure{Pair: p.token + " on " + p.on, Token: p.token, On: p.on, Ratio: round2(r), Needs: p.needs})
		}
	}
	for i, c := range t.Chart {
		if r := contrast(c, t.Surface); r < 3 {
			out = append(out, Failure{Pair: fmt.Sprintf("chart %d on surface", i+1), Ratio: round2(r), Needs: 3})
		}
	}
	return out
}

func round2(r float64) float64 { return math.Floor(r*100) / 100 }

// complete fills in the colours left out, as theme/derive.ts does.
func complete(t Tokens) Tokens {
	if t.Second == "" {
		t.Second = mix(t.Accent, t.Text, 0.3)
	}
	if t.Bar == "" {
		t.Bar = mix(t.Background, t.Text, 0.05)
	}
	if t.ButtonText == "" {
		t.ButtonText = t.AccentText
		if t.Button != "" {
			t.ButtonText = t.Text
		}
	}
	if t.Button == "" {
		t.Button = t.Accent
	}
	return t
}

func rgb(hex string) (out [3]float64) {
	for i := range out {
		v, _ := strconv.ParseUint(hex[1+2*i:3+2*i], 16, 8)
		out[i] = float64(v)
	}
	return out
}

func mix(a, b string, share float64) string {
	x, y := rgb(a), rgb(b)
	s := "#"
	for i := range x {
		s += fmt.Sprintf("%02x", int(math.Floor(x[i]+(y[i]-x[i])*share+0.5)))
	}
	return s
}

func luminance(hex string) float64 {
	c := rgb(hex)
	for i, v := range c {
		v /= 255
		if v <= 0.04045 {
			c[i] = v / 12.92
		} else {
			c[i] = math.Pow((v+0.055)/1.055, 2.4)
		}
	}
	return 0.2126*c[0] + 0.7152*c[1] + 0.0722*c[2]
}

func contrast(a, b string) float64 {
	x, y := luminance(a), luminance(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

// titleOf is a theme's name as it is kept.
func titleOf(s string) (string, error) {
	s = strings.TrimSpace(s)
	switch {
	case s == "":
		return "", errors.New("a theme has a name")
	case utf8.RuneCountInString(s) > MaxTitle:
		return "", fmt.Errorf("a theme's name is at most %d characters", MaxTitle)
	case strings.ContainsAny(s, "<>") || strings.ContainsFunc(s, unicode.IsControl):
		return "", errors.New("a theme's name is plain text")
	}
	return s, nil
}
