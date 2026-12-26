// Package imports reads a list a person already keeps somewhere (pasted
// lines, a CSV, Markdown files) as ideas (forge 73b-3). It writes nothing:
// graphs do, once the person looked it over.
package imports

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/SgtFlame/foundation/backend/features/text"
	"github.com/SgtFlame/foundation/backend/features/text/services/parseservice"
)

const (
	titleLength = 80        // characters of a name made from a longer line, as idea.set makes one
	lineLength  = 120       // a line this long is the idea's words, not its name
	maxBody     = 256 << 10 // bytes of words one idea holds
	maxTag      = 40
	maxLinks    = 10
)

// Link is a page an idea points at.
type Link struct {
	URL string `json:"url"`
}

// Idea is one read idea. Its ID is always the same for the same person and
// title, so importing a list again, in two windows even, makes none twice.
type Idea struct {
	ID    string   `json:"id"`
	Title string   `json:"title"`
	Body  string   `json:"body"`
	Kind  string   `json:"kind"`
	Tags  []string `json:"tags"`
	Links []Link   `json:"links"`
}

// Key is a title as it is compared: by its words alone.
func Key(title string) string {
	return strings.ToLower(strings.Join(strings.Fields(title), " "))
}

// ID names a person's idea by its title. salt is a secret only they can
// read: without it, anyone could ask whether they have an idea of a name.
func ID(salt, title string) string {
	h := sha256.Sum256([]byte(salt + "\x00" + Key(title)))
	return strconv.FormatUint(binary.BigEndian.Uint64(h[:8])>>1, 10)
}

// Gather names the ideas and joins those of one title: their words are
// kept one after the other, so nothing of a list is lost.
func Gather(salt string, ideas []Idea) []Idea {
	out, at := make([]Idea, 0, len(ideas)), map[string]int{}
	for _, i := range ideas {
		i.Title, i.Body = strings.Join(strings.Fields(i.Title), " "), strings.TrimSpace(i.Body)
		if i.Title == "" {
			i.Title = named(i.Body)
		}
		if strings.Trim(i.Title, "-*+•. ") == "" { // a bullet with nothing after it
			continue
		}
		if r := []rune(i.Kind); len(r) > maxTag {
			i.Kind = string(r[:maxTag])
		}
		i.Links = append(i.Links, addresses(i.Title)...)
		if t := text.Plain(i.Title, 0); t != "" { // a name is plain text
			i.Title = t
		}
		if r := []rune(i.Title); len(r) > lineLength {
			i.Body = strings.TrimSpace(i.Title + "\n\n" + i.Body)
			i.Title = text.Plain(i.Title, titleLength)
		}
		k := Key(i.Title)
		n, ok := at[k]
		if !ok {
			at[k] = len(out)
			i.ID = ID(salt, i.Title)
			out = append(out, i)
			continue
		}
		had := &out[n]
		if i.Body != "" && !strings.Contains(had.Body, i.Body) {
			had.Body = strings.TrimSpace(had.Body + "\n\n" + i.Body)
		}
		if had.Kind == "" {
			had.Kind = i.Kind
		}
		had.Tags = append(had.Tags, i.Tags...)
		had.Links = append(had.Links, i.Links...)
	}
	for n := range out {
		i := &out[n]
		i.Tags = distinct(i.Tags)
		i.Links = append(i.Links, addresses(i.Body)...)
		seen := map[string]bool{}
		i.Links = slices.DeleteFunc(i.Links, func(l Link) bool {
			had := seen[l.URL]
			seen[l.URL] = true
			return had
		})
		i.Links = i.Links[:min(len(i.Links), maxLinks)]
	}
	return out
}

func distinct(l []string) []string {
	out := []string{}
	for _, t := range l {
		if t = strings.Join(strings.Fields(t), " "); t != "" && !slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, t) }) {
			out = append(out, t)
		}
	}
	return out
}

// named makes a title from an idea's first words.
func named(body string) string {
	for _, l := range strings.Split(body, "\n") {
		if t := text.Plain(l, titleLength); t != "" {
			return t
		}
	}
	return ""
}

var address = regexp.MustCompile(`(?i)https?://[^\s<>"]+`)

func addresses(s string) []Link {
	out := []Link{}
	for _, u := range address.FindAllString(s, -1) {
		u = strings.TrimRight(u, ".,;:!?*_`]")
		if !strings.Contains(u, "(") { // [name](address)
			u, _, _ = strings.Cut(u, ")")
		}
		out = append(out, Link{strings.TrimRight(u, ".,;:!?*_`]")})
	}
	return out
}

var (
	bullet  = regexp.MustCompile(`^([-*+•◦▪‣–]|\d{1,4}[.)])[ \t]+(.*)$`)
	box     = regexp.MustCompile(`^\[[ xX]\][ \t]+`)
	heading = regexp.MustCompile(`^(#{1,6})[ \t]+(.*?)[ \t]*#*$`)
	rule    = regexp.MustCompile(`^([-*_])([ \t]*[-*_]){2,}[ \t]*$`)
)

// line is a line of a list: how far in it is, and what it says without its
// bullet.
type line struct {
	raw, says string
	in        int
	bullet    bool
	heading   int // its level
}

func readLine(raw string) line {
	raw = strings.TrimRightFunc(raw, unicode.IsSpace)
	l := line{raw: raw}
	rest := raw
	for rest != "" {
		switch {
		case rest[0] == ' ':
			l.in, rest = l.in+1, rest[1:]
		case rest[0] == '\t':
			l.in, rest = l.in+4, rest[1:]
		case strings.HasPrefix(rest, "\u00a0"):
			l.in, rest = l.in+1, rest[2:]
		default:
			l.says = rest
			rest = ""
		}
	}
	if rule.MatchString(l.says) {
		return line{}
	}
	if m := bullet.FindStringSubmatch(l.says); m != nil {
		l.says, l.bullet = m[2], true
	} else if m := heading.FindStringSubmatch(l.says); m != nil && l.in < 4 {
		l.says, l.heading = m[2], len(m[1])
	}
	l.says = strings.TrimSpace(box.ReplaceAllString(l.says, ""))
	return l
}

// List reads a list a person wrote: each line or bullet is an idea, and
// what is set in under it is what it says. A heading over bullets or lines
// is a tag of the ideas under it; one over a text without a list is an idea
// with that text.
func List(s string) []Idea {
	lines := []line{}
	for _, raw := range strings.Split(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(s), "\n") {
		lines = append(lines, readLine(raw))
	}
	any := slices.ContainsFunc(lines, func(l line) bool { return l.heading > 0 })
	if !any {
		return items(lines, nil)
	}
	out := []Idea{}
	type over struct {
		level int
		says  string
	}
	path := []over{}
	for from := 0; from < len(lines); {
		h := lines[from]
		to := from + 1
		for to < len(lines) && lines[to].heading == 0 {
			to++
		}
		if h.heading == 0 { // before the first heading
			out = append(out, items(lines[from:to], nil)...)
			from = to
			continue
		}
		for len(path) > 0 && path[len(path)-1].level >= h.heading {
			path = path[:len(path)-1]
		}
		tags := []string{}
		for _, p := range path {
			tags = append(tags, p.says)
		}
		section := lines[from+1 : to]
		listed := slices.ContainsFunc(section, func(l line) bool { return l.bullet })
		says := slices.ContainsFunc(section, func(l line) bool { return l.says != "" })
		tag := len([]rune(h.says)) <= maxTag && h.says != ""
		switch deeper := to < len(lines) && lines[to].heading > h.heading; {
		case listed && tag:
			out = append(out, items(section, append(tags, h.says))...)
			path = append(path, over{h.heading, h.says})
		case !says && deeper && tag:
			path = append(path, over{h.heading, h.says})
		default:
			out = append(out, Idea{Title: h.says, Body: joined(section), Tags: tags})
			if deeper && tag {
				path = append(path, over{h.heading, h.says})
			}
		}
		from = to
	}
	return out
}

// joined are lines as they were written.
func joined(l []line) string {
	raw := make([]string, len(l))
	for i := range l {
		raw[i] = l[i].raw
	}
	return strings.Trim(strings.Join(raw, "\n"), "\n")
}

// items are the ideas of lines without headings.
func items(l []line, tags []string) []Idea {
	least := -1 // how far in the outermost line is
	for _, x := range l {
		if x.says != "" && (least < 0 || x.in < least) {
			least = x.in
		}
	}
	out := []Idea{}
	under := []line{}
	end := func() {
		if len(out) == 0 {
			return
		}
		i := &out[len(out)-1]
		if b := dedent(under); b != "" {
			i.Body = strings.TrimSpace(i.Body + "\n\n" + b)
		}
		under = nil
	}
	for _, x := range l {
		switch {
		case x.says == "":
			under = append(under, x)
		case x.in <= least+1:
			end()
			i := Idea{Title: x.says, Tags: slices.Clone(tags)}
			if len([]rune(x.says)) > lineLength {
				i.Title, i.Body = text.Plain(x.says, titleLength), x.says
			}
			out = append(out, i)
		default:
			under = append(under, x)
		}
	}
	end()
	return out
}

// dedent takes away how far in all of the lines are.
func dedent(l []line) string {
	least := -1
	for _, x := range l {
		if x.says != "" && (least < 0 || x.in < least) {
			least = x.in
		}
	}
	out := []string{}
	for _, x := range l {
		raw, cut := x.raw, least
		for cut > 0 && raw != "" {
			switch {
			case raw[0] == ' ':
				raw, cut = raw[1:], cut-1
			case raw[0] == '\t':
				raw, cut = raw[1:], cut-4
			case strings.HasPrefix(raw, "\u00a0"):
				raw, cut = raw[2:], cut-1
			default:
				cut = 0
			}
		}
		out = append(out, strings.Replace(raw, "• ", "- ", 1))
	}
	return strings.Trim(strings.Join(out, "\n"), "\n")
}

// exported is the id Notion puts after a page's name in its export.
var exported = regexp.MustCompile(` [0-9a-f]{32}$`)

// File reads a Markdown or text file of a folder as one idea: named by its
// front matter, else its first heading, else the file.
func File(name, s string) Idea {
	s = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(s)
	i := Idea{}
	if head, rest, ok := frontMatter(s); ok {
		i.Title, i.Kind = first(head, "title", "name"), first(head, "kind", "type")
		for _, k := range []string{"tags", "tag", "keywords"} {
			i.Tags = append(i.Tags, head[k]...)
		}
		for _, k := range []string{"url", "link", "source"} {
			i.Links = append(i.Links, addresses(strings.Join(head[k], " "))...)
		}
		s = rest
	}
	s = strings.Trim(s, "\n")
	if i.Title == "" {
		line, rest, _ := strings.Cut(s, "\n")
		if h := heading.FindStringSubmatch(strings.TrimSpace(line)); h != nil && len(h[1]) == 1 && h[2] != "" {
			i.Title, s = h[2], strings.Trim(rest, "\n")
		} else {
			i.Title = exported.ReplaceAllString(strings.TrimSuffix(path.Base(name), path.Ext(name)), "")
		}
	}
	i.Body = s
	return i
}

// frontMatter reads the simple lines of a file's YAML front matter: a name
// with a value, a list in brackets or one item a line. What is anything
// else is left out.
func frontMatter(s string) (map[string][]string, string, bool) {
	rest, ok := strings.CutPrefix(s, "---\n")
	if !ok {
		return nil, s, false
	}
	head, body, ok := strings.Cut(rest, "\n---")
	if !ok || body != "" && body[0] != '\n' {
		return nil, s, false
	}
	out, key := map[string][]string{}, ""
	for _, l := range strings.Split(head, "\n") {
		t := strings.TrimSpace(l)
		if item, ok := strings.CutPrefix(t, "- "); ok && key != "" {
			out[key] = append(out[key], unquote(item))
			continue
		}
		k, v, ok := strings.Cut(t, ":")
		if !ok || l != strings.TrimLeft(l, " \t") {
			continue
		}
		key, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if strings.HasPrefix(v, "[") && strings.HasSuffix(v, "]") {
			for _, x := range strings.Split(v[1:len(v)-1], ",") {
				out[key] = append(out[key], unquote(x))
			}
		} else if key == "tags" || key == "keywords" {
			out[key] = append(out[key], labels(v)...)
		} else {
			out[key] = append(out[key], unquote(v))
		}
	}
	return out, body, true
}

func unquote(s string) string { return strings.Trim(strings.TrimSpace(s), `"'`) }

func first(m map[string][]string, keys ...string) string {
	for _, k := range keys {
		if len(m[k]) > 0 && m[k][0] != "" {
			return m[k][0]
		}
	}
	return ""
}

// labels splits what is written in a field of tags.
func labels(s string) []string {
	out := []string{}
	for _, t := range strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune(",;|\n", r) }) {
		out = append(out, strings.TrimPrefix(unquote(t), "#"))
	}
	return out
}

// What a column of a sheet is, by its name.
var columns = map[string][]string{
	"title": {"title", "name", "idea", "ideas", "subject", "summary"},
	"body":  {"notes", "note", "description", "body", "text", "details", "content"},
	"kind":  {"kind", "type", "category"},
	"tags":  {"tags", "tag", "labels", "label", "keywords"},
	"links": {"url", "link", "links", "address", "website", "source"},
}

// Sheet reads the rows of a CSV: columns are known by their names, the
// first is the title when none says so, and every other one is kept in the
// idea's words under its name.
func Sheet(cols []parseservice.Column, rows []map[string]any, header bool) []Idea {
	is := map[string]string{}
	used := map[string]bool{}
	if header {
		for _, what := range []string{"title", "body", "kind", "tags", "links"} {
		find:
			for _, name := range columns[what] {
				for _, c := range cols {
					if !used[c.Name] && strings.EqualFold(strings.TrimSpace(c.Name), name) {
						is[c.Name], used[c.Name] = what, true
						break find
					}
				}
			}
		}
	}
	titled := slices.ContainsFunc(cols, func(c parseservice.Column) bool { return is[c.Name] == "title" })
	if !titled {
		for _, c := range cols {
			if is[c.Name] == "" {
				is[c.Name] = "title"
				break
			}
		}
	}
	out := []Idea{}
	for _, r := range rows {
		i, more := Idea{}, []string{}
		for _, c := range cols {
			v := cell(r[c.Name])
			if v == "" {
				continue
			}
			switch is[c.Name] {
			case "title":
				i.Title = v
			case "body":
				i.Body = v
			case "kind":
				i.Kind = v
			case "tags":
				i.Tags = labels(v)
			case "links":
				if l := addresses(v); len(l) > 0 {
					i.Links = l
				} else {
					more = append(more, c.Name+": "+v)
				}
			default:
				if header {
					v = c.Name + ": " + v
				}
				more = append(more, v)
			}
		}
		if i.Body == "" && i.Title == "" && len(i.Links) > 0 {
			i.Title = i.Links[0].URL
		}
		i.Body = strings.TrimSpace(i.Body + "\n\n" + strings.Join(more, "\n\n"))
		if i.Title == "" && i.Body == "" {
			continue
		}
		out = append(out, i)
	}
	return out
}

func cell(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		if v {
			return "yes"
		}
		return "no"
	}
	return strings.TrimSpace(fmt.Sprint(v))
}
