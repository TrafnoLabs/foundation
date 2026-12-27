// Package etsy reads the files Etsy gives its sellers (forge 74e-1): the CSV
// of their active listings, which becomes drafts in the shop, and the CSV of
// their orders, which becomes one amount of income a month. Nothing here
// talks to Etsy. A file's columns are found by their names, whatever their
// order or case, and the ones a file does not have are left empty, since
// Etsy says what its files hold only in general words.
package etsy

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html"
	"math/big"
	"regexp"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/decimal"
)

// Most of what a product may have.
const (
	maxTitle    = 200
	maxTags     = 30
	maxImages   = 20
	maxVariants = 100
)

// Listing is one row of the listings file, as a product may be made of it.
type Listing struct {
	// Row is its place in the file, from 1
	Row   int    `json:"row"`
	Title string `json:"title"`
	// Description is Markdown
	Description string   `json:"description"`
	Price       string   `json:"price"`
	Currency    string   `json:"currency"`
	Stock       *int     `json:"stock"`
	Tags        []string `json:"tags"`
	Images      []string `json:"images"`
	SKU         string   `json:"sku"`
	// Kind is digital or physical, guessed from its words
	Kind     string    `json:"kind"`
	Options  []string  `json:"options"`
	Variants []Variant `json:"variants"`
	// Key is what the listing is known by when the file is brought again: its
	// SKU where it has one of its own, else its title
	Key string `json:"key"`
	// ID is the id its product gets, made from the key
	ID string `json:"id"`
	// Problem is why it cannot be brought, or empty
	Problem string `json:"problem"`
	// Note is something to look at once it is there
	Note string `json:"note"`
}

// Variant is one combination of a listing's choices.
type Variant struct {
	Option1 string `json:"option1"`
	Option2 string `json:"option2,omitempty"`
}

// Rows are a file's rows as Parse CSV gives them.
type Rows []map[string]any

// column finds a row's value by any of a column's names.
type columns map[string]string

func name(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			return r
		case r >= 'A' && r <= 'Z':
			return r + 'a' - 'A'
		}
		return -1
	}, s)
}

func columnsOf(names []string) columns {
	c := columns{}
	for _, n := range names {
		if k := name(n); c[k] == "" {
			c[k] = n
		}
	}
	return c
}

func (c columns) has(names ...string) bool {
	for _, n := range names {
		if _, ok := c[n]; ok {
			return true
		}
	}
	return false
}

func (c columns) get(row map[string]any, names ...string) string {
	for _, n := range names {
		if k, ok := c[n]; ok {
			if s, _ := row[k].(string); strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	return ""
}

// Listings reads the listings file: its columns' names in order and its
// rows. missing names what the file has no column for and cannot be read
// without.
func Listings(names []string, rows Rows) (out []Listing, missing []string) {
	c := columnsOf(names)
	if !c.has("title") {
		missing = append(missing, "title")
	}
	if !c.has("price") {
		missing = append(missing, "price")
	}
	if len(missing) > 0 {
		return nil, missing
	}
	skus, titles := map[string]int{}, map[string]int{}
	for i, r := range rows {
		l := listing(c, r)
		l.Row = i + 1
		out = append(out, l)
		skus[strings.ToLower(l.SKU)]++
	}
	for i := range out {
		l := &out[i]
		// a seller may give several listings one SKU: then it names none of them
		if l.SKU != "" && skus[strings.ToLower(l.SKU)] == 1 {
			l.Key = "sku:" + strings.ToLower(l.SKU)
			continue
		}
		l.Key = "title:" + strings.ToLower(l.Title)
		if titles[l.Key]++; titles[l.Key] > 1 && l.Problem == "" {
			l.Problem = "another listing in the file has the same title, and neither has a SKU of its own: change one title in the file"
		}
	}
	for i := range out {
		sum := sha256.Sum256([]byte(out[i].Key))
		out[i].ID = "etsy-" + hex.EncodeToString(sum[:10])
	}
	return out, nil
}

// most is the highest price a product may have.
var most = big.NewRat(99999999, 1)

func listing(c columns, r map[string]any) Listing {
	l := Listing{Tags: []string{}, Images: []string{}, Options: []string{}, Variants: []Variant{}}
	l.Title = cut(strings.Join(strings.Fields(html.UnescapeString(c.get(r, "title"))), " "), maxTitle)
	l.Description = markdown(html.UnescapeString(c.get(r, "description")))
	l.Currency = strings.ToLower(c.get(r, "currencycode", "currency"))
	l.SKU = html.UnescapeString(c.get(r, "sku"))
	l.Tags = words(c.get(r, "tags"), maxTags)
	if m := words(c.get(r, "materials"), maxTags); len(m) > 0 {
		l.Description = strings.TrimSpace(l.Description + "\n\n**Made of**: " + escape(strings.Join(m, ", ")))
	}
	seen := map[string]bool{}
	for i := 1; i <= maxImages; i++ {
		if u := c.get(r, "image"+strconv.Itoa(i), "photo"+strconv.Itoa(i)); u != "" && !seen[u] {
			seen[u] = true
			l.Images = append(l.Images, u)
		}
	}
	l.Kind = kind(l)
	l.options(c, r)
	if q := c.get(r, "quantity"); q != "" && l.Kind == "physical" && len(l.Options) == 0 {
		if n, err := strconv.Atoi(q); err == nil && n >= 0 {
			l.Stock = &n
		}
	}
	price, ok := amount(c.get(r, "price"))
	switch {
	case l.Title == "":
		l.Problem = "it has no title"
	case !ok || price.Sign() < 0 || price.Cmp(most) > 0:
		l.Problem = "its price, " + strconv.Quote(cut(c.get(r, "price"), 30)) + ", cannot be read"
	default:
		l.Price = moneyOf(price)
	}
	return l
}

// options are a listing's variations, where the file has them. Etsy gives
// no price or count of each, so each gets the listing's price.
func (l *Listing) options(c columns, r map[string]any) {
	var values [][]string
	for _, n := range []string{"1", "2"} {
		vs := words(c.get(r, "variation"+n+"values"), maxVariants)
		if len(vs) == 0 {
			continue
		}
		label := html.UnescapeString(c.get(r, "variation"+n+"name", "variation"+n+"type"))
		if label == "" {
			label = "Option"
		}
		if len(l.Options) == 1 && strings.EqualFold(l.Options[0], label) {
			label += " 2"
		}
		l.Options, values = append(l.Options, label), append(values, vs)
	}
	switch len(values) {
	case 0:
		return
	case 1:
		for _, a := range values[0] {
			l.Variants = append(l.Variants, Variant{Option1: a})
		}
	case 2:
		for _, a := range values[0] {
			for _, b := range values[1] {
				l.Variants = append(l.Variants, Variant{Option1: a, Option2: b})
			}
		}
	}
	if len(l.Variants) > maxVariants {
		l.Options, l.Variants = []string{}, []Variant{}
		l.Note = fmt.Sprintf("It has more than %d combinations of options: add the ones you sell by hand", maxVariants)
		return
	}
	l.Note = "Look at the price of each option and how many you have: Etsy's file does not say"
}

// digital are words a listing of something to download says of itself.
var digital = regexp.MustCompile(`(?i)\b(digital (download|file|print|pattern|paper|planner|art)s?|instant download|printables?|svg|png files?|pdf (pattern|download|file)s?|downloadable|e-?book|lightroom presets?|canva templates?|no physical (item|product))\b`)

func kind(l Listing) string {
	if digital.MatchString(l.Title) || digital.MatchString(strings.ReplaceAll(strings.Join(l.Tags, ", "), "-", " ")) || digital.MatchString(l.Description) {
		return "digital"
	}
	return "physical"
}

// words are a cell's comma-separated words: Etsy writes the spaces of a tag
// as underscores.
func words(s string, most int) []string {
	out, seen := []string{}, map[string]bool{}
	for _, w := range strings.Split(html.UnescapeString(s), ",") {
		w = strings.TrimSpace(strings.ReplaceAll(w, "_", " "))
		if k := strings.ToLower(w); w != "" && !seen[k] && len(out) < most {
			seen[k] = true
			out = append(out, w)
		}
	}
	return out
}

func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return strings.TrimSpace(string(r[:n]))
	}
	return s
}

// amount reads a price as people and files write it: 24, 24.00, $1,240.50,
// 24,00 or 1.240,50.
func amount(s string) (*big.Rat, bool) {
	s = strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' || r == '.' || r == ',' || r == '-' {
			return r
		}
		return -1
	}, s)
	dot, comma := strings.LastIndex(s, "."), strings.LastIndex(s, ",")
	switch {
	case comma > dot && len(s)-comma <= 3: // a comma before the cents
		s = strings.ReplaceAll(strings.ReplaceAll(s[:comma], ".", ""), ",", "") + "." + s[comma+1:]
	default:
		s = strings.ReplaceAll(s, ",", "")
	}
	if s == "" {
		return new(big.Rat), false
	}
	d, err := decimal.Parse(s)
	return d, err == nil
}

func moneyOf(r *big.Rat) string { return decimal.String(decimal.Round(r, 2, decimal.HalfUp), 2) }

var bullet = regexp.MustCompile(`^\s*[-*•●▪►✓✔➤★♥·]\s+`)

// markdown is a listing's plain text as Markdown that reads the same: its
// line breaks kept, its bullets a list, and nothing in it taken for markup.
func markdown(s string) string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	var b strings.Builder
	was := "" // what the line before was: "", text or item
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		is := "text"
		switch loc := bullet.FindStringIndex(line); {
		case line == "" || strings.Trim(line, "-=_*~•. ") == "": // empty, or a line drawn
			is, line = "", ""
		case loc != nil:
			is, line = "item", "- "+escape(line[loc[1]:])
		default:
			line = escape(line)
		}
		switch {
		case is == "" && was != "":
			b.WriteString("\n\n")
		case is == "text" && was == "text":
			b.WriteString("  \n")
		case is == "item" && was == "item":
			b.WriteString("\n")
		case is != "" && was != "":
			b.WriteString("\n\n")
		}
		b.WriteString(line)
		was = is
	}
	return strings.TrimSpace(b.String())
}

var (
	marks  = strings.NewReplacer(`\`, `\\`, "`", "\\`", "*", `\*`, "_", `\_`, "[", `\[`, "]", `\]`, "<", `\<`, ">", `\>`, "~", `\~`, "|", `\|`)
	starts = regexp.MustCompile(`^(#+|[-+]|\d+[.)])(\s|$)`)
)

func escape(s string) string {
	s = marks.Replace(s)
	if m := starts.FindStringSubmatchIndex(s); m != nil && (s[0] == '#' || s[0] == '-' || s[0] == '+') {
		return `\` + s
	}
	return s
}
