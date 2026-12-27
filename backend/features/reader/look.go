package reader

import (
	"fmt"
	"html/template"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Look is how a person has books drawn: theirs, for every book and device,
// and never Axiom's theme.
type Look struct {
	Font    string `json:"font"`
	Size    int    `json:"size"`
	Bold    bool   `json:"bold,omitempty"`
	Line    int    `json:"line"`
	Margin  int    `json:"margin"`
	Justify bool   `json:"justify,omitempty"`
	Colors  string `json:"colors"`
	Back    string `json:"back,omitempty"` // colours of one's own
	Text    string `json:"text,omitempty"`
	Scroll  bool   `json:"scroll,omitempty"`
}

// Choice is one of a setting's choices, with what it does to the page: a
// CSS variable's value, which the script sets as it is touched.
type Choice struct {
	ID, Title, Value string
	On               bool
	Extra            string // the colour of the text
}

var (
	fontsOffered = []Choice{
		{ID: "literata", Title: "Literata", Value: `Literata, Georgia, serif`},
		{ID: "atkinson", Title: "Atkinson Hyperlegible", Value: `"Atkinson Hyperlegible", Helvetica, sans-serif`},
		{ID: "opendyslexic", Title: "OpenDyslexic", Value: `OpenDyslexic, Verdana, sans-serif`},
		{ID: "serif", Title: "This device's serif", Value: `ui-serif, Georgia, "Times New Roman", serif`},
		{ID: "sans", Title: "This device's sans", Value: `-apple-system, "Segoe UI", Roboto, Helvetica, Arial, sans-serif`},
	}
	sizes   = []int{14, 16, 18, 20, 23, 26, 30, 35, 41}
	lines   = []string{"1.25", "1.45", "1.65", "1.9", "2.2"}
	margins = []string{"4%", "8%", "14%"}
	pairs   = []Choice{
		{ID: "white", Title: "White", Value: "#ffffff", Extra: "#1c1c1e"},
		{ID: "cream", Title: "Cream", Value: "#f8f0df", Extra: "#3a2d1c"},
		{ID: "grey", Title: "Gray", Value: "#48484a", Extra: "#f0f0f0"},
		{ID: "green", Title: "Green", Value: "#dcead3", Extra: "#22301d"},
		{ID: "black", Title: "Black", Value: "#000000", Extra: "#c7c7cc"},
	}
	colorRE = regexp.MustCompile(`^#[0-9a-f]{6}$`)
)

// firstLook is how a book looks before anything is chosen.
func firstLook() Look { return Look{Font: "literata", Size: 3, Line: 2, Margin: 1, Colors: "white"} }

func find(all []Choice, id string) (Choice, bool) {
	for _, c := range all {
		if c.ID == id {
			return c, true
		}
	}
	return Choice{}, false
}

// clean is a look made only of what is offered.
func (l Look) clean() Look {
	f := firstLook()
	if _, ok := find(fontsOffered, l.Font); !ok {
		l.Font = f.Font
	}
	within := func(v *int, n, def int) {
		if *v < 0 || *v >= n {
			*v = def
		}
	}
	within(&l.Size, len(sizes), f.Size)
	within(&l.Line, len(lines), f.Line)
	within(&l.Margin, len(margins), f.Margin)
	l.Back, l.Text = strings.ToLower(strings.TrimSpace(l.Back)), strings.ToLower(strings.TrimSpace(l.Text))
	if !colorRE.MatchString(l.Back) || !colorRE.MatchString(l.Text) {
		l.Back, l.Text = "", ""
	}
	if _, ok := find(pairs, l.Colors); !ok && (l.Colors != "own" || l.Back == "") {
		l.Colors = f.Colors
	}
	return l
}

// lookFrom reads the settings' form.
func lookFrom(f url.Values) Look {
	n := func(k string) int {
		v, err := strconv.Atoi(f.Get(k))
		if err != nil {
			return -1
		}
		return v
	}
	return Look{Font: f.Get("font"), Size: n("size"), Bold: f.Get("bold") == "1", Line: n("line"), Margin: n("margin"),
		Justify: f.Get("align") == "justify", Colors: f.Get("colors"), Back: f.Get("back"), Text: f.Get("text"), Scroll: f.Get("turn") == "scroll"}.clean()
}

func (l Look) colors() (back, text string) {
	if l.Colors == "own" {
		return l.Back, l.Text
	}
	p, _ := find(pairs, l.Colors)
	return p.Value, p.Extra
}

// Style is the look as the page's variables.
func (l Look) Style() template.CSS {
	back, text := l.colors()
	font, _ := find(fontsOffered, l.Font)
	weight, align := "400", "left"
	if l.Bold {
		weight = "700"
	}
	if l.Justify {
		align = "justify"
	}
	// the bars can be read whatever two colours are chosen, or the way back
	// from a bad choice could not be seen
	bar := "#f2f2f7"
	if light(back) > 0.18 {
		bar = "#1c1c1e"
	}
	return template.CSS(fmt.Sprintf("--bar:%s;--back:%s;--text:%s;--font:%s;--size:%dpx;--line:%s;--side:%s;--weight:%s;--align:%s",
		bar, back, text, font.Value, sizes[l.Size], lines[l.Line], margins[l.Margin], weight, align))
}

// Faint tells that the two colours are too close to read easily: under the
// 4.5 to 1 that WCAG 2 asks of text.
func (l Look) Faint() bool { return contrast(l.colors()) < 4.5 }

func contrast(a, b string) float64 {
	x, y := light(a), light(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

func light(c string) float64 {
	n, _ := strconv.ParseUint(strings.TrimPrefix(c, "#"), 16, 32)
	part := func(v uint64) float64 {
		s := float64(v&255) / 255
		if s <= 0.04045 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*part(n>>16) + 0.7152*part(n>>8) + 0.0722*part(n)
}

// Setting is a row of the sheet.
type Setting struct {
	Name, Title, Var string
	Choices          []Choice
}

// Settings are the sheet's rows as they are set.
func (l Look) Settings() []Setting {
	on := func(all []Choice, id string) []Choice {
		out := make([]Choice, len(all))
		for i, c := range all {
			c.On = c.ID == id
			out[i] = c
		}
		return out
	}
	steps := func(n int, title func(int) string, value func(int) string) []Choice {
		var out []Choice
		for i := range n {
			out = append(out, Choice{ID: strconv.Itoa(i), Title: title(i), Value: value(i)})
		}
		return out
	}
	yes := func(b bool, a, c string) string {
		if b {
			return a
		}
		return c
	}
	return []Setting{
		{"size", "Size", "--size", on(steps(len(sizes), func(i int) string { return "Size " + strconv.Itoa(i+1) }, func(i int) string { return strconv.Itoa(sizes[i]) + "px" }), strconv.Itoa(l.Size))},
		{"font", "Font", "--font", on(fontsOffered, l.Font)},
		{"bold", "Weight", "--weight", on([]Choice{{ID: "0", Title: "Regular", Value: "400"}, {ID: "1", Title: "Bold", Value: "700"}}, yes(l.Bold, "1", "0"))},
		{"colors", "Colors", "", on(append(append([]Choice{}, pairs...), Choice{ID: "own", Title: "My own"}), l.Colors)},
		{"line", "Space between lines", "--line", on(steps(len(lines), func(i int) string { return []string{"Tight", "Close", "Normal", "Open", "Wide"}[i] }, func(i int) string { return lines[i] }), strconv.Itoa(l.Line))},
		{"margin", "Margins", "--side", on(steps(len(margins), func(i int) string { return []string{"Narrow", "Normal", "Wide"}[i] }, func(i int) string { return margins[i] }), strconv.Itoa(l.Margin))},
		{"align", "Lines", "--align", on([]Choice{{ID: "left", Title: "Even on the left", Value: "left"}, {ID: "justify", Title: "Even on both sides", Value: "justify"}}, yes(l.Justify, "justify", "left"))},
		{"turn", "Turning", "", on([]Choice{{ID: "pages", Title: "Pages"}, {ID: "scroll", Title: "Scrolling"}}, yes(l.Scroll, "scroll", "pages"))},
	}
}

// Own are the colours of one's own as the fields show them.
func (l Look) Own() (c struct{ Back, Text string }) {
	c.Back, c.Text = l.Back, l.Text
	if c.Back == "" {
		c.Back, c.Text = l.colors()
	}
	return c
}
