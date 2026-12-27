package listing

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// measure is a size as a text gives it: 12 oz, 8 x 10 inches, 45 minutes. It
// may be read more than one way, an ounce weighing or holding something.
type measure struct {
	text  string
	sizes []size
	// bare is a number without its unit, as in 8 by 10
	bare bool
}

type size struct {
	of string // length, weight, volume, time, or the unit itself
	n  float64
}

// same says whether other gives the size, in its own unit or another; as
// people round, 30 cm is 12 inches.
func (m measure) same(other measure) bool {
	for _, a := range m.sizes {
		for _, b := range other.sizes {
			if m.bare || other.bare && a.of == "" {
				if a.n == b.n || m.bare && slices.Contains(raw(other.text), a.n) {
					return true
				}
				continue
			}
			if a.of == b.of && math.Abs(a.n-b.n) <= 0.02*math.Max(a.n, b.n) {
				return true
			}
		}
	}
	return false
}

func raw(s string) []float64 {
	var out []float64
	for _, m := range anyNumber.FindAllString(strings.ToLower(s), -1) {
		if f, err := strconv.ParseFloat(value(m), 64); err == nil {
			out = append(out, f)
		}
	}
	return out
}

var units = map[string][]size{}

func init() {
	for names, s := range map[string][]size{
		"mm|millimeter|millimeters|millimetre|millimetres": {{"length", 1}},
		"cm|centimeter|centimeters|centimetre|centimetres": {{"length", 10}},
		"m|meter|meters|metre|metres":                      {{"length", 1000}},
		`in|inch|inches|"`:                                 {{"length", 25.4}},
		"ft|foot|feet":                                     {{"length", 304.8}},
		"yd|yard|yards":                                    {{"length", 914.4}},
		"g|gram|grams":                                     {{"weight", 1}},
		"kg|kilo|kilos|kilogram|kilograms":                 {{"weight", 1000}},
		"lb|lbs|pound|pounds":                              {{"weight", 453.592}},
		"oz|ounce|ounces":                                  {{"weight", 28.3495}, {"volume", 29.5735}},
		"fl oz|fluid ounce|fluid ounces":                   {{"volume", 29.5735}},
		"ml|milliliter|milliliters|millilitre|millilitres": {{"volume", 1}},
		"l|liter|liters|litre|litres":                      {{"volume", 1000}},
		"cup|cups":                                         {{"volume", 236.588}},
		"minute|minutes|min|mins":                          {{"time", 1}},
		"hour|hours|hr|hrs":                                {{"time", 60}},
		"day|days":                                         {{"time", 1440}},
		"week|weeks":                                       {{"time", 10080}},
		"gsm":                                              {{"gsm", 1}},
		"dpi":                                              {{"dpi", 1}},
		"%|percent":                                        {{"percent", 1}},
		"page|pages":                                       {{"pages", 1}},
		"sheet|sheets":                                     {{"sheets", 1}},
		"piece|pieces|pcs|pc":                              {{"pieces", 1}},
		"stitch|stitches":                                  {{"stitches", 1}},
		"thread count":                                     {{"threads", 1}},
	} {
		for _, n := range strings.Split(names, "|") {
			units[n] = s
		}
	}
}

const (
	digits  = `\d+(?:[.,]\d+)?(?: \d+/\d+|/\d+)?|½|¼|¾`
	spelled = `an?|one|two|three|four|five|six|seven|eight|nine|ten|eleven|twelve|fifteen|twenty|thirty|forty|sixty|half an?`
	unit    = `fluid ounces?|fl oz|thread count|millimet(?:er|re)s?|centimet(?:er|re)s?|met(?:er|re)s?|inch(?:es)?|foot|feet|yards?|kilograms?|kilos?|grams?|pounds?|lbs?|ounces?|oz|millilit(?:er|re)s?|lit(?:er|re)s?|cups?|minutes?|mins?|hours?|hrs?|days?|weeks?|percent|pages?|sheets?|pieces?|pcs?|stitch(?:es)?|gsm|dpi|mm|cm|kg|ml|in|ft|yd|m|g|l`
)

var (
	anyNumber = regexp.MustCompile(`(?i)(?:` + digits + `)|\b(?:` + spelled + `)\b`)
	sized     = regexp.MustCompile(`(?i)(?:\b(?:` + digits + `)|[½¼¾]|\b(?:` + spelled + `))(?:[- ]?(?:(?:` + unit + `)\b|["%]))`)
	// 8 x 10, 8" by 10", 8 x 10 x 2 cm
	sides = regexp.MustCompile(`(?i)\b(\d+(?:\.\d+)?) ?(mm|cm|inch(?:es)?|in\b|ft|")? ?(?:x|×|by) ?(\d+(?:\.\d+)?)(?: ?(mm|cm|inch(?:es)?|in\b|ft|"))?(?: ?(?:x|×|by) ?(\d+(?:\.\d+)?)(?: ?(mm|cm|inch(?:es)?|in\b|ft|"))?)?`)
	paper = regexp.MustCompile(`\bA[2-7]\b|\b(?:US |us )?[Ll]etter[- ]size[d]?\b`)
	split = regexp.MustCompile(`(?i)^(` + digits + `|(?:` + spelled + `)\b)[- ]?(.+)$`)
)

func measures(text string) []measure {
	var out []measure
	for _, at := range sides.FindAllStringSubmatchIndex(text, -1) {
		part := func(i int) string {
			if at[2*i] < 0 {
				return ""
			}
			return strings.ToLower(text[at[2*i]:at[2*i+1]])
		}
		u := part(6)
		for _, i := range []int{4, 2} {
			if u == "" {
				u = part(i)
			}
		}
		whole := text[at[0]:at[1]]
		for _, i := range []int{1, 3, 5} {
			n, err := strconv.ParseFloat(part(i), 64)
			if err != nil {
				continue
			}
			m := measure{text: whole, sizes: []size{{"", n}}, bare: true}
			if s := units[u]; len(s) > 0 {
				m = measure{text: whole, sizes: []size{{"length", n * s[0].n}}}
			}
			out = append(out, m)
		}
		text = text[:at[0]] + strings.Repeat("\x00", at[1]-at[0]) + text[at[1]:]
	}
	for _, f := range sized.FindAllString(text, -1) {
		p := split.FindStringSubmatch(f)
		if p == nil {
			continue
		}
		n, err := strconv.ParseFloat(value(p[1]), 64)
		kinds := units[strings.ToLower(p[2])]
		if err != nil || len(kinds) == 0 || skip(p[1], p[2]) {
			continue
		}
		m := measure{text: f}
		for _, k := range kinds {
			m.sizes = append(m.sizes, size{k.of, k.n * n})
		}
		out = append(out, m)
	}
	for _, p := range paper.FindAllString(text, -1) {
		out = append(out, measure{text: p, sizes: []size{{strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(p, "US "), "d")), 1}}})
	}
	return out
}

// skip says whether a and a unit are only words: a day by the sea, one in.
func skip(n, unit string) bool {
	switch strings.ToLower(n) {
	case "a", "an", "one":
		switch strings.ToLower(unit) {
		case "hour", "inch", "foot", "pound", "liter", "litre", "yard":
			return false
		}
		return true
	}
	return strings.EqualFold(unit, "in") && regexp.MustCompile(`(?i)[a-z]`).MatchString(n)
}

var spelledOut = map[string]string{"a": "1", "an": "1", "one": "1", "two": "2", "three": "3", "four": "4", "five": "5", "six": "6", "seven": "7", "eight": "8", "nine": "9", "ten": "10",
	"eleven": "11", "twelve": "12", "fifteen": "15", "twenty": "20", "thirty": "30", "forty": "40", "sixty": "60", "half a": "0.5", "half an": "0.5", "½": "0.5", "¼": "0.25", "¾": "0.75"}

// value is a number as people write it, in digits.
func value(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if v, ok := spelledOut[s]; ok {
		return v
	}
	whole, frac, has := strings.Cut(s, " ")
	if !has && strings.Contains(s, "/") {
		whole, frac = "0", s
	}
	if top, under, ok := strings.Cut(frac, "/"); ok {
		a, _ := strconv.ParseFloat(whole, 64)
		b, _ := strconv.ParseFloat(top, 64)
		c, _ := strconv.ParseFloat(under, 64)
		if c > 0 {
			return strconv.FormatFloat(a+b/c, 'f', -1, 64)
		}
	}
	// 1,200 is twelve hundred; 24,50 is how some write 24.50
	if i := strings.Index(s, ","); i >= 0 {
		if len(s)-i == 4 {
			s = strings.Replace(s, ",", "", 1)
		} else {
			s = strings.Replace(s, ",", ".", 1)
		}
	}
	return s
}

// number is a number in one way of writing it, so 24 is 24.00.
func number(s string) (string, bool) {
	f, err := strconv.ParseFloat(value(strings.TrimLeft(s, "$€£ ")), 64)
	if err != nil {
		return "", false
	}
	return strconv.FormatFloat(f, 'f', 2, 64), true
}
